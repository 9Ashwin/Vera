package job

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestCreateStepsNormalizationAndDefaults(t *testing.T) {
	t.Parallel()

	eng := NewEngine(Config{}, NewMemoryStore(), nil, nil)
	longDetail := strings.Repeat("长", 620)
	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "steps_demo",
		Title:       "Steps demo",
		Steps: []JobStep{
			{Label: "  collect info  "},
			{Key: "verify", Label: "verify", Status: StepInProgress, Detail: " " + longDetail + " "},
		},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if len(j.Steps) != 2 {
		t.Fatalf("steps = %d, want 2", len(j.Steps))
	}
	if j.Steps[0].Key != "step-1" || j.Steps[0].Label != "collect info" || j.Steps[0].Status != StepPending {
		t.Fatalf("unexpected first step: %+v", j.Steps[0])
	}
	if j.Steps[0].UpdatedAt == nil || j.Steps[0].UpdatedAt.IsZero() {
		t.Fatalf("expected created step to have UpdatedAt")
	}
	if j.Steps[1].Key != "verify" || j.Steps[1].Status != StepInProgress {
		t.Fatalf("unexpected second step: %+v", j.Steps[1])
	}
	if got := len([]rune(j.Steps[1].Detail)); got != maxStepDetailRunes {
		t.Fatalf("detail runes = %d, want truncated to %d", got, maxStepDetailRunes)
	}

	tooMany := make([]JobStep, maxStepsPerJob+1)
	for i := range tooMany {
		tooMany[i] = JobStep{Label: fmt.Sprintf("step %d", i)}
	}
	cases := []struct {
		name  string
		steps []JobStep
	}{
		{name: "too many", steps: tooMany},
		{name: "duplicate key", steps: []JobStep{{Key: "a", Label: "A"}, {Key: "a", Label: "B"}}},
		{name: "empty label", steps: []JobStep{{Key: "a", Label: "   "}}},
		{name: "invalid status", steps: []JobStep{{Key: "a", Label: "A", Status: "bogus"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := eng.Create(t.Context(), CreateRequest{
				WorkspaceID: "ws_1",
				Kind:        "steps_demo",
				Title:       "invalid steps",
				Steps:       tc.steps,
			})
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}

	// Auto keys avoid colliding with explicit keys.
	auto, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "steps_demo",
		Title:       "auto key collision",
		Steps: []JobStep{
			{Key: "step-1", Label: "explicit"},
			{Label: "auto one"},
			{Label: "auto two"},
		},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if auto.Steps[1].Key != "step-2" || auto.Steps[2].Key != "step-3" {
		t.Fatalf("unexpected auto keys: %+v", auto.Steps)
	}
}

func TestUpdateStepsDiffingLogsAndTimestamps(t *testing.T) {
	t.Parallel()

	eng := NewEngine(Config{}, NewMemoryStore(), nil, nil)
	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "steps_demo",
		Title:       "Steps update",
		Steps: []JobStep{
			{Key: "a", Label: "A"},
			{Key: "b", Label: "B"},
			{Key: "c", Label: "C"},
		},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	origA := *j.Steps[0].UpdatedAt
	origB := *j.Steps[1].UpdatedAt
	origC := *j.Steps[2].UpdatedAt
	time.Sleep(2 * time.Millisecond)

	next := []JobStep{
		{Key: "a", Label: "A", Status: StepDone},
		{Key: "b", Label: "B"},                      // unchanged
		{Key: "c", Label: "C", Detail: "with note"}, // detail change
		{Key: "d", Label: "D", Status: StepInProgress},
	}
	res, err := eng.Update(t.Context(), j.ID, UpdateRequest{Steps: &next})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if !slicesContain(res.ChangedFields, "steps") {
		t.Fatalf("changed fields = %v, want steps", res.ChangedFields)
	}
	got := res.Job.Steps
	if len(got) != 4 {
		t.Fatalf("steps = %d, want 4", len(got))
	}
	if got[0].Status != StepDone || !got[0].UpdatedAt.After(origA) {
		t.Fatalf("step a should refresh UpdatedAt: %+v", got[0])
	}
	if !got[1].UpdatedAt.Equal(origB) {
		t.Fatalf("unchanged step b UpdatedAt changed: got %v want %v", got[1].UpdatedAt, origB)
	}
	if got[2].Detail != "with note" || !got[2].UpdatedAt.After(origC) {
		t.Fatalf("step c detail/UpdatedAt not refreshed: %+v", got[2])
	}
	if got[3].Key != "d" || got[3].UpdatedAt == nil || got[3].Status != StepInProgress {
		t.Fatalf("step d not added properly: %+v", got[3])
	}

	var stepMsgs []string
	for _, entry := range res.Job.Logs {
		if entry.Kind == "step" {
			stepMsgs = append(stepMsgs, entry.Message)
		}
	}
	joined := strings.Join(stepMsgs, "\n")
	for _, want := range []string{
		"step a: pending -> done",
		"step c: detail updated",
		"step added: d (in_progress)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("step logs missing %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "step b") {
		t.Fatalf("unchanged step b should not log: %s", joined)
	}

	// Label-only update keeps UpdatedAt.
	labelOnly := []JobStep{
		{Key: "a", Label: "A renamed", Status: StepDone},
	}
	before := res.Job.UpdatedAt
	time.Sleep(2 * time.Millisecond)
	res2, err := eng.Update(t.Context(), j.ID, UpdateRequest{Steps: &labelOnly})
	if err != nil {
		t.Fatalf("Update label failed: %v", err)
	}
	if res2.Job.Steps[0].Label != "A renamed" || !res2.Job.Steps[0].UpdatedAt.Equal(*got[0].UpdatedAt) {
		t.Fatalf("label-only update altered UpdatedAt: %+v", res2.Job.Steps[0])
	}
	if !res2.Job.UpdatedAt.After(before) {
		t.Fatalf("job UpdatedAt did not advance")
	}
	// b/c/d removed in labelOnly update.
	removedLog := false
	for _, entry := range res2.Job.Logs {
		if entry.Kind == "step" && strings.Contains(entry.Message, "step removed: b") {
			removedLog = true
		}
	}
	if !removedLog {
		t.Fatalf("expected removed step log, got %+v", res2.Job.Logs)
	}

	// Nil steps leaves steps untouched.
	saved, err := eng.Update(t.Context(), j.ID, UpdateRequest{Title: new("retitled")})
	if err != nil {
		t.Fatalf("Update title failed: %v", err)
	}
	if len(saved.Job.Steps) != 1 || saved.Job.Steps[0].Label != "A renamed" {
		t.Fatalf("nil steps should not modify steps: %+v", saved.Job.Steps)
	}

	// Explicit empty steps clears.
	empty := []JobStep{}
	cleared, err := eng.Update(t.Context(), j.ID, UpdateRequest{Steps: &empty})
	if err != nil {
		t.Fatalf("Update clear failed: %v", err)
	}
	if len(cleared.Job.Steps) != 0 {
		t.Fatalf("expected steps cleared, got %+v", cleared.Job.Steps)
	}

	// Invalid steps rejected without mutating job.
	bad := []JobStep{{Key: "x", Label: ""}}
	if _, err := eng.Update(t.Context(), j.ID, UpdateRequest{Steps: &bad}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("invalid step err = %v, want ErrInvalidConfig", err)
	}
}

func TestUpdateStepsLogCap(t *testing.T) {
	t.Parallel()

	eng := NewEngine(Config{}, NewMemoryStore(), nil, nil)
	j, err := eng.Create(t.Context(), CreateRequest{
		WorkspaceID: "ws_1",
		Kind:        "steps_demo",
		Title:       "Log cap",
		Steps:       []JobStep{{Key: "a", Label: "A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxLogsPerJob+10; i++ {
		status := StepDone
		if i%2 == 1 {
			status = StepPending
		}
		steps := []JobStep{{Key: "a", Label: "A", Status: status}}
		if _, err := eng.Update(t.Context(), j.ID, UpdateRequest{Steps: &steps}); err != nil {
			t.Fatalf("update %d failed: %v", i, err)
		}
	}
	final, err := eng.Get(t.Context(), j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Logs) > maxLogsPerJob {
		t.Fatalf("logs = %d, want <= %d", len(final.Logs), maxLogsPerJob)
	}
}

func TestMemoryStorePreservesStepsAndClones(t *testing.T) {
	t.Parallel()

	store := NewMemoryStore()
	now := time.Now().UTC()
	stored, err := store.Create(context.Background(), Job{
		ID:          "job_1",
		WorkspaceID: "ws_1",
		Kind:        "steps_demo",
		Title:       "clone",
		Status:      StatusRunning,
		Revision:    1,
		Steps: []JobStep{
			{Key: "a", Label: "A", Status: StepPending, UpdatedAt: &now},
		},
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	stored.Steps[0].Status = StepDone
	got, err := store.Get(context.Background(), "job_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Steps[0].Status != StepPending {
		t.Fatalf("store returned aliased steps: %+v", got.Steps)
	}
	got.Steps[0].UpdatedAt = nil
	again, _ := store.Get(context.Background(), "job_1")
	if again.Steps[0].UpdatedAt == nil {
		t.Fatalf("updated_at pointer was aliased")
	}

	// Revision CAS still applies on update.
	if _, err := store.Update(context.Background(), Job{ID: "job_1", Revision: 99, Steps: got.Steps}); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("err = %v, want ErrRevisionConflict", err)
	}
}

func TestMarshalParseStepsAndRowRoundTrip(t *testing.T) {
	t.Parallel()

	raw, err := marshalSteps(nil)
	if err != nil || string(raw) != "[]" {
		t.Fatalf("marshal nil steps = %s, err=%v", raw, err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	steps := []JobStep{
		{Key: "a", Label: "A", Status: StepPending, UpdatedAt: &now},
		{Key: "b", Label: "B", Status: StepFailed, Detail: "boom"},
	}
	raw, err = marshalSteps(steps)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseSteps(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed) != 2 || parsed[0].Key != "a" || !parsed[0].UpdatedAt.Equal(now) || parsed[1].Detail != "boom" {
		t.Fatalf("unexpected parsed steps: %+v", parsed)
	}
	for _, empty := range []json.RawMessage{nil, json.RawMessage(""), json.RawMessage("null"), json.RawMessage("[]")} {
		got, err := parseSteps(empty)
		if err != nil || got != nil {
			t.Fatalf("parseSteps(%q) = %+v, %v; want nil, nil", empty, got, err)
		}
	}
	if _, err := parseSteps(json.RawMessage("{bad")); err == nil {
		t.Fatalf("expected error on invalid steps JSON")
	}

	ws := uuid.New()
	row := sqlc.SupportJob{
		ID:                   "job_1",
		WorkspaceID:          pgtype.UUID{Bytes: ws, Valid: true},
		Kind:                 "steps_demo",
		Title:                "row",
		Status:               string(StatusRunning),
		Payload:              json.RawMessage(`{}`),
		CheckIntervalSeconds: 30,
		Revision:             1,
		PlanVersion:          1,
		Logs:                 json.RawMessage(`[]`),
		Steps:                raw,
	}
	j, err := jobFromRow(row)
	if err != nil {
		t.Fatal(err)
	}
	if len(j.Steps) != 2 || j.Steps[0].Key != "a" {
		t.Fatalf("row steps not decoded: %+v", j.Steps)
	}
	// Legacy rows without steps decode safely to nil.
	row.Steps = nil
	legacy, err := jobFromRow(row)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Steps != nil {
		t.Fatalf("legacy row steps = %+v, want nil", legacy.Steps)
	}
}

func slicesContain(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
