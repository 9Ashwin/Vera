package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/config"
	internaldb "github.com/9Ashwin/vera/internal/db"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fakePromptExperimentStore struct {
	mu        sync.Mutex
	rows      map[string]Experiment
	upsertErr error
	listErr   error
	upserts   int
}

func newFakePromptExperimentStore() *fakePromptExperimentStore {
	return &fakePromptExperimentStore{rows: make(map[string]Experiment)}
}

func (f *fakePromptExperimentStore) UpsertPromptExperiment(_ context.Context, exp Experiment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upserts++
	if f.upsertErr != nil {
		return f.upsertErr
	}
	// Round-trip through JSON to mimic durable storage and detach pointers.
	raw, err := json.Marshal(exp)
	if err != nil {
		return err
	}
	var persisted Experiment
	if err := json.Unmarshal(raw, &persisted); err != nil {
		return err
	}
	f.rows[exp.ID] = persisted
	return nil
}

func (f *fakePromptExperimentStore) ListPromptExperiments(_ context.Context, workspaceID string) ([]Experiment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]Experiment, 0, len(f.rows))
	for _, exp := range f.rows {
		if workspaceID != "" && exp.WorkspaceID != workspaceID {
			continue
		}
		out = append(out, exp)
	}
	return out, nil
}

func (f *fakePromptExperimentStore) setUpsertErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upsertErr = err
}

func (f *fakePromptExperimentStore) setListErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listErr = err
}

func (f *fakePromptExperimentStore) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rows)
}

func mustExperimentJSON(t *testing.T, exp Experiment) string {
	t.Helper()
	raw, err := json.Marshal(exp)
	if err != nil {
		t.Fatalf("marshal experiment: %v", err)
	}
	return string(raw)
}

func TestExperimentManagerPersistsLifecycleAcrossRestart(t *testing.T) {
	t.Parallel()

	store := newFakePromptExperimentStore()
	wsID := uuid.NewString()
	base := NewPromptRevision("support_system", "v1", "baseline prompt")
	cand := NewPromptRevision("support_system", "v2", "improved prompt")

	mgr := NewExperimentManagerWithStore(5, store)
	exp, err := mgr.Create(wsID, "Reduce policy abstention errors", base, cand)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	exp, err = mgr.RecordValidation(exp.ID,
		VariantMetrics{Variant: "baseline", Version: "v1", SampleCount: 10, PassCount: 8, AvgScore: 82.5, AvgLatencyMS: 120.5, TotalTokens: 1000},
		VariantMetrics{Variant: "candidate", Version: "v2", SampleCount: 10, PassCount: 9, AvgScore: 88.25, AvgLatencyMS: 110.25, TotalTokens: 950},
	)
	if err != nil || exp.Status != ExperimentValidated || exp.Verdict != VerdictPromote {
		t.Fatalf("RecordValidation = %+v err=%v", exp, err)
	}
	wantValidatedJSON := mustExperimentJSON(t, exp)

	// Restart with a fresh manager sharing only the durable store.
	restarted := NewExperimentManagerWithStore(5, store)
	listed := restarted.List(wsID)
	if len(listed) != 1 || listed[0].ID != exp.ID {
		t.Fatalf("List after restart = %+v, want experiment %s", listed, exp.ID)
	}
	if got := mustExperimentJSON(t, listed[0]); got != wantValidatedJSON {
		t.Fatalf("validated JSON drifted after restart:\nwant %s\ngot  %s", wantValidatedJSON, got)
	}
	if other := restarted.List(uuid.NewString()); len(other) != 0 {
		t.Fatalf("List for unrelated workspace = %+v, want empty", other)
	}

	reviewed, err := restarted.Review(exp.ID, "alice", true, "LGTM")
	if err != nil || reviewed.Status != ExperimentApproved || reviewed.Approval == nil || reviewed.Approval.Decision != "approved" {
		t.Fatalf("Review after restart = %+v err=%v", reviewed, err)
	}
	wantReviewedJSON := mustExperimentJSON(t, reviewed)

	restarted = NewExperimentManagerWithStore(5, store)
	listed = restarted.List(wsID)
	if len(listed) != 1 || mustExperimentJSON(t, listed[0]) != wantReviewedJSON {
		t.Fatalf("approved state not persisted: %+v", listed)
	}

	promotedExp, promotedRev, err := restarted.Promote(exp.ID)
	if err != nil || promotedExp.Status != ExperimentPromoted || promotedRev.Version != "v2" {
		t.Fatalf("Promote after restart = %+v rev=%+v err=%v", promotedExp, promotedRev, err)
	}
	wantPromotedJSON := mustExperimentJSON(t, promotedExp)

	restarted = NewExperimentManagerWithStore(5, store)
	listed = restarted.List(wsID)
	if len(listed) != 1 || mustExperimentJSON(t, listed[0]) != wantPromotedJSON {
		t.Fatalf("promoted state not persisted: %+v", listed)
	}

	rolledBack, restored, err := restarted.Rollback(exp.ID, "bob", "latency regression")
	if err != nil || rolledBack.Status != ExperimentRolledBack || restored.Version != "v1" {
		t.Fatalf("Rollback after restart = %+v rev=%+v err=%v", rolledBack, restored, err)
	}
	if rolledBack.Approval == nil || rolledBack.Approval.Decision != "rolled_back" || rolledBack.Approval.Reviewer != "bob" {
		t.Fatalf("rollback approval = %+v", rolledBack.Approval)
	}
	wantRolledBackJSON := mustExperimentJSON(t, rolledBack)

	restarted = NewExperimentManagerWithStore(5, store)
	listed = restarted.List(wsID)
	if len(listed) != 1 || mustExperimentJSON(t, listed[0]) != wantRolledBackJSON {
		t.Fatalf("rolled_back state not persisted: %+v", listed)
	}
}

func TestExperimentManagerStoreFailureKeepsStateClean(t *testing.T) {
	t.Parallel()

	store := newFakePromptExperimentStore()
	wsID := uuid.NewString()
	base := NewPromptRevision("support_system", "v1", "baseline prompt")
	cand := NewPromptRevision("support_system", "v2", "improved prompt")
	mgr := NewExperimentManagerWithStore(5, store)

	store.setUpsertErr(errors.New("db down"))
	if _, err := mgr.Create(wsID, "objective", base, cand); err == nil || !strings.Contains(err.Error(), "db down") {
		t.Fatalf("Create store failure = %v, want wrapped db error", err)
	}
	if store.count() != 0 || len(mgr.List(wsID)) != 0 {
		t.Fatalf("failed Create dirtied state: store=%d mem=%d", store.count(), len(mgr.List(wsID)))
	}
	store.setUpsertErr(nil)

	exp, err := mgr.Create(wsID, "objective", base, cand)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	wantDraftJSON := mustExperimentJSON(t, exp)

	store.setUpsertErr(errors.New("validation write failed"))
	if _, err := mgr.RecordValidation(exp.ID,
		VariantMetrics{SampleCount: 10, PassCount: 8, AvgScore: 82},
		VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: 88},
	); err == nil {
		t.Fatal("RecordValidation swallowed store failure")
	}
	store.setUpsertErr(nil)
	if got := mustExperimentJSON(t, newManagerFromStore(t, store).List(wsID)[0]); got != wantDraftJSON {
		t.Fatalf("failed RecordValidation dirtied state:\nwant %s\ngot  %s", wantDraftJSON, got)
	}

	validated, err := newManagerFromStore(t, store).RecordValidation(exp.ID,
		VariantMetrics{SampleCount: 10, PassCount: 8, AvgScore: 82},
		VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: 88},
	)
	if err != nil {
		t.Fatalf("RecordValidation failed: %v", err)
	}
	wantValidatedJSON := mustExperimentJSON(t, validated)

	store.setUpsertErr(errors.New("review write failed"))
	if _, err := newManagerFromStore(t, store).Review(exp.ID, "alice", true, "LGTM"); err == nil {
		t.Fatal("Review swallowed store failure")
	}
	store.setUpsertErr(nil)
	if got := mustExperimentJSON(t, newManagerFromStore(t, store).List(wsID)[0]); got != wantValidatedJSON {
		t.Fatalf("failed Review dirtied state:\nwant %s\ngot  %s", wantValidatedJSON, got)
	}

	approved, err := newManagerFromStore(t, store).Review(exp.ID, "alice", true, "LGTM")
	if err != nil {
		t.Fatalf("Review failed: %v", err)
	}
	wantApprovedJSON := mustExperimentJSON(t, approved)

	store.setUpsertErr(errors.New("promote write failed"))
	if _, _, err := newManagerFromStore(t, store).Promote(exp.ID); err == nil {
		t.Fatal("Promote swallowed store failure")
	}
	store.setUpsertErr(nil)
	if got := mustExperimentJSON(t, newManagerFromStore(t, store).List(wsID)[0]); got != wantApprovedJSON {
		t.Fatalf("failed Promote dirtied state:\nwant %s\ngot  %s", wantApprovedJSON, got)
	}

	promotedExp, _, err := newManagerFromStore(t, store).Promote(exp.ID)
	if err != nil {
		t.Fatalf("Promote failed: %v", err)
	}
	wantPromotedJSON := mustExperimentJSON(t, promotedExp)

	store.setUpsertErr(errors.New("rollback write failed"))
	if _, _, err := newManagerFromStore(t, store).Rollback(exp.ID, "alice", "note"); err == nil {
		t.Fatal("Rollback swallowed store failure")
	}
	store.setUpsertErr(nil)
	if got := mustExperimentJSON(t, newManagerFromStore(t, store).List(wsID)[0]); got != wantPromotedJSON {
		t.Fatalf("failed Rollback dirtied state:\nwant %s\ngot  %s", wantPromotedJSON, got)
	}

	// A store read failure during historical lookup must surface instead of
	// masquerading as ErrExperimentNotFound.
	store.setListErr(errors.New("load failed"))
	if _, err := newManagerFromStore(t, store).Review(exp.ID, "alice", true, "LGTM"); err == nil || errors.Is(err, ErrExperimentNotFound) {
		t.Fatalf("lookup store failure = %v, want non-not-found error", err)
	}
}

func newManagerFromStore(t *testing.T, store *fakePromptExperimentStore) *ExperimentManager {
	t.Helper()
	return NewExperimentManagerWithStore(5, store)
}

func TestPromptOverrideRecoveredFromPersistedRevision(t *testing.T) {
	t.Parallel()

	if got := promptOverrideFromPersistedRevision(PromptRevision{Content: assistant.SupportPromptText("")}); got != "" {
		t.Fatalf("default prompt override = %q, want empty", got)
	}
	override := "Always cite the return policy and escalate high-value refunds."
	rev := PromptRevision{Content: assistant.SupportPromptText(override)}
	if got := promptOverrideFromPersistedRevision(rev); got != override {
		t.Fatalf("recovered override = %q, want %q", got, override)
	}
	raw := PromptRevision{Content: "raw custom instructions"}
	if got := promptOverrideFromPersistedRevision(raw); got != raw.Content {
		t.Fatalf("raw content override = %q, want %q", got, raw.Content)
	}
}

func openPromptExperimentTestQueries(t *testing.T) (*pgxpool.Pool, *sqlc.Queries) {
	t.Helper()

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load failed: %v", err)
	}
	pgAddr := net.JoinHostPort(cfg.DBHost, strconv.Itoa(cfg.DBPort))
	if conn, err := net.DialTimeout("tcp", pgAddr, 500*time.Millisecond); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("CI requires PostgreSQL at %s: %v", pgAddr, err)
		}
		t.Skipf("PostgreSQL unavailable at %s (start local stack with 'make up'): %v", pgAddr, err)
	} else {
		_ = conn.Close()
	}

	ctx := t.Context()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL())
	if err != nil {
		t.Fatalf("pgxpool.New failed: %v", err)
	}
	t.Cleanup(pool.Close)

	var tableName pgtype.Text
	if err := pool.QueryRow(ctx, "SELECT to_regclass('public.prompt_experiments')::text").Scan(&tableName); err != nil {
		t.Fatalf("check prompt_experiments table: %v", err)
	}
	if !tableName.Valid || tableName.String == "" {
		if err := internaldb.Migrate(cfg.DatabaseURL()); err != nil {
			t.Fatalf("migrate failed: %v", err)
		}
	}
	return pool, sqlc.New(pool)
}

func TestPromptExperimentPostgresPersistenceAndServiceRestart(t *testing.T) {
	pool, q := openPromptExperimentTestQueries(t)
	ctx := t.Context()

	ws, err := q.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
		Slug: "exp-test-" + uuid.NewString()[:8],
		Name: "Prompt Experiment Test Workspace",
	})
	if err != nil {
		t.Fatalf("UpsertWorkspace failed: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM workspaces WHERE id = $1", ws.ID)
	})
	wsID := uuid.UUID(ws.ID.Bytes)

	baseOverride := "Base workspace instructions: stay concise."
	candidateOverride := baseOverride + "\n\n[RSI Behavioral Refinement]\nAlways cite policy excerpts."
	baseRev := NewPromptRevision("support_prompt", "baseline", assistant.SupportPromptText(baseOverride))
	candRev := NewPromptRevision("support_prompt", "candidate", assistant.SupportPromptText(candidateOverride))

	svc1 := NewService(q, nil, nil)
	exp, err := svc1.resolveExperimentManager().Create(wsID.String(), "Improve policy grounding", baseRev, candRev)
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	var approvalNull, baselineMetricsNull bool
	if err := pool.QueryRow(ctx,
		"SELECT approval IS NULL, baseline_metrics IS NULL FROM prompt_experiments WHERE id = $1", exp.ID,
	).Scan(&approvalNull, &baselineMetricsNull); err != nil {
		t.Fatalf("query nullable columns: %v", err)
	}
	if !approvalNull || !baselineMetricsNull {
		t.Fatalf("draft experiment nullable columns: approval_null=%v baseline_metrics_null=%v, want both NULL", approvalNull, baselineMetricsNull)
	}

	validated, err := svc1.resolveExperimentManager().RecordValidation(exp.ID,
		VariantMetrics{Variant: "baseline", Version: "baseline", SampleCount: 10, PassCount: 8, AvgScore: 82.5, AvgLatencyMS: 120.5, TotalTokens: 1000},
		VariantMetrics{Variant: "candidate", Version: "candidate", SampleCount: 10, PassCount: 9, AvgScore: 88.25, AvgLatencyMS: 110.25, TotalTokens: 950},
	)
	if err != nil || validated.Verdict != VerdictPromote || validated.Status != ExperimentValidated {
		t.Fatalf("RecordValidation = %+v err=%v", validated, err)
	}
	wantValidatedJSON := mustExperimentJSON(t, validated)

	// Simulate restart: new Service instance, empty promptOptSpecs, fresh manager.
	svc2 := NewService(q, nil, nil)
	listed := svc2.ListPromptOptimizations(wsID)
	if len(listed) != 1 || listed[0].ID != exp.ID {
		t.Fatalf("List after restart = %+v, want experiment %s", listed, exp.ID)
	}
	if got := mustExperimentJSON(t, listed[0]); got != wantValidatedJSON {
		t.Fatalf("PostgreSQL round-trip JSON drift:\nwant %s\ngot  %s", wantValidatedJSON, got)
	}
	if other := svc2.ListPromptOptimizations(uuid.New()); len(other) != 0 {
		t.Fatalf("workspace isolation broken: %+v", other)
	}

	reviewed, err := svc2.ReviewPromptOptimization(wsID, exp.ID, "alice", true, "LGTM")
	if err != nil || reviewed.Status != ExperimentApproved || reviewed.Approval == nil ||
		reviewed.Approval.Decision != "approved" || reviewed.Approval.Reviewer != "alice" || reviewed.Approval.Note != "LGTM" {
		t.Fatalf("Review after restart = %+v err=%v", reviewed, err)
	}

	svc3 := NewService(q, nil, nil)
	listed = svc3.ListPromptOptimizations(wsID)
	if len(listed) != 1 || listed[0].Status != ExperimentApproved || listed[0].Approval == nil || listed[0].Approval.Decision != "approved" {
		t.Fatalf("approved state not persisted: %+v", listed)
	}

	if _, err := q.UpsertAgentProfile(ctx, sqlc.UpsertAgentProfileParams{
		WorkspaceID:           ws.ID,
		Slug:                  "default",
		Name:                  "Default Support Profile",
		Description:           "test profile",
		SkillGroupSlug:        "general",
		SystemPrompt:          baseOverride,
		AllowedTools:          json.RawMessage(`["query_order"]`),
		KbCategories:          json.RawMessage(`[]`),
		SkillSlugs:            json.RawMessage(`[]`),
		HandoffTriggers:       json.RawMessage(`[]`),
		MaxTurnsBeforeHandoff: 12,
		IsDefault:             true,
		Enabled:               true,
	}); err != nil {
		t.Fatalf("UpsertAgentProfile failed: %v", err)
	}

	promotedExp, err := svc3.PromotePromptOptimization(ctx, wsID, exp.ID, "alice")
	if err != nil || promotedExp.Status != ExperimentPromoted {
		t.Fatalf("Promote after restart = %+v err=%v", promotedExp, err)
	}
	prof, err := q.GetDefaultAgentProfile(ctx, toPGUUID(wsID))
	if err != nil {
		t.Fatalf("GetDefaultAgentProfile failed: %v", err)
	}
	if prof.SystemPrompt != candidateOverride {
		t.Fatalf("promoted profile prompt = %q, want recovered candidate override %q", prof.SystemPrompt, candidateOverride)
	}

	svc4 := NewService(q, nil, nil)
	listed = svc4.ListPromptOptimizations(wsID)
	if len(listed) != 1 || listed[0].Status != ExperimentPromoted {
		t.Fatalf("promoted state not persisted: %+v", listed)
	}

	rolledBack, err := svc4.RollbackPromptOptimization(ctx, wsID, exp.ID, "bob", "latency spike")
	if err != nil || rolledBack.Status != ExperimentRolledBack || rolledBack.Approval == nil ||
		rolledBack.Approval.Decision != "rolled_back" || rolledBack.Approval.Reviewer != "bob" || rolledBack.Approval.Note != "latency spike" {
		t.Fatalf("Rollback after restart = %+v err=%v", rolledBack, err)
	}
	prof, err = q.GetDefaultAgentProfile(ctx, toPGUUID(wsID))
	if err != nil {
		t.Fatalf("GetDefaultAgentProfile after rollback failed: %v", err)
	}
	if prof.SystemPrompt != baseOverride {
		t.Fatalf("rolled back profile prompt = %q, want recovered base override %q", prof.SystemPrompt, baseOverride)
	}

	svc5 := NewService(q, nil, nil)
	listed = svc5.ListPromptOptimizations(wsID)
	if len(listed) != 1 {
		t.Fatalf("final List after restart = %+v, want 1 experiment", listed)
	}
	final := listed[0]
	if final.Status != ExperimentRolledBack || final.Verdict != VerdictPromote || final.VerdictReason == "" {
		t.Fatalf("final experiment state = %+v", final)
	}
	if final.Baseline.SHA256 != baseRev.SHA256 || final.Candidate.SHA256 != candRev.SHA256 {
		t.Fatalf("prompt sha256 mismatch after restart: baseline=%q candidate=%q", final.Baseline.SHA256, final.Candidate.SHA256)
	}
	if final.BaselineMetrics == nil || final.CandidateMetrics == nil ||
		final.BaselineMetrics.AvgScore != 82.5 || final.CandidateMetrics.AvgScore != 88.25 ||
		final.BaselineMetrics.TotalTokens != 1000 || final.CandidateMetrics.TotalTokens != 950 {
		t.Fatalf("metrics mismatch after restart: baseline=%+v candidate=%+v", final.BaselineMetrics, final.CandidateMetrics)
	}
	if final.CreatedAt.IsZero() || final.UpdatedAt.IsZero() || !final.UpdatedAt.After(final.CreatedAt) {
		t.Fatalf("timestamps not preserved: created=%v updated=%v", final.CreatedAt, final.UpdatedAt)
	}

	// State-transition error semantics remain ErrInvalidExperimentState / ErrExperimentNotFound.
	mgr := NewExperimentManagerWithStore(1, newPGPromptExperimentStore(q))
	if _, err := mgr.Review(exp.ID, "alice", true, ""); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("Review from rolled_back = %v, want ErrInvalidExperimentState", err)
	}
	if _, _, err := mgr.Promote(exp.ID); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("Promote from rolled_back = %v, want ErrInvalidExperimentState", err)
	}
	if _, _, err := mgr.Rollback(exp.ID, "alice", ""); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("Rollback from rolled_back = %v, want ErrInvalidExperimentState", err)
	}
	if _, err := mgr.RecordValidation(exp.ID,
		VariantMetrics{SampleCount: 10, PassCount: 8, AvgScore: 82},
		VariantMetrics{SampleCount: 10, PassCount: 9, AvgScore: 88},
	); !errors.Is(err, ErrInvalidExperimentState) {
		t.Fatalf("RecordValidation from rolled_back = %v, want ErrInvalidExperimentState", err)
	}
	if _, _, err := mgr.Promote("exp_missing"); !errors.Is(err, ErrExperimentNotFound) {
		t.Fatalf("Promote missing = %v, want ErrExperimentNotFound", err)
	}
	if _, err := svc5.ReviewPromptOptimization(wsID, exp.ID, "alice", true, ""); err == nil {
		t.Fatal("service review from rolled_back should fail")
	}
	if _, err := svc5.ReviewPromptOptimization(uuid.New(), exp.ID, "alice", true, ""); err == nil {
		t.Fatal("service review cross-workspace should fail")
	}
}
