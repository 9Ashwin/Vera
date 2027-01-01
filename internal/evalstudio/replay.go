package evalstudio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/fault"
	aguievents "github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultReplayMaxTurns = 10
	hardMaxReplayTurns    = 20
)

// ReplayRequest configures a side-effect-free historical conversation replay under a candidate prompt or profile.
type ReplayRequest struct {
	ConversationID       uuid.UUID `json:"conversation_id"`
	CandidatePrompt      string    `json:"candidate_prompt"`
	CandidateProfileSlug string    `json:"candidate_profile_slug,omitempty"`
	MaxTurns             int       `json:"max_turns,omitempty"`
	FaultInjection       string    `json:"fault_injection,omitempty"`
	RefreshSnapshot      bool      `json:"refresh_snapshot,omitempty"`
}

// SimulatedToolCall captures a write or handoff tool call intercepted in-memory during Safe Mock Replay.
type SimulatedToolCall struct {
	ToolName        string         `json:"tool_name"`
	Args            map[string]any `json:"args,omitempty"`
	SimulatedOutput map[string]any `json:"simulated_output"`
}

// ReplayTurn summarizes one historical visitor turn vs its isolated candidate replay output.
type ReplayTurn struct {
	TurnIndex           int                 `json:"turn_index"`
	VisitorMessage      string              `json:"visitor_message"`
	OriginalAssistant   string              `json:"original_assistant"`
	ReplayAssistant     string              `json:"replay_assistant"`
	SimulatedWriteTools []SimulatedToolCall `json:"simulated_write_tools"`
	Status              string              `json:"status"`
	Changed             bool                `json:"changed"`
}

// ReplaySummary reports aggregate replay coverage and behavioral deltas.
type ReplaySummary struct {
	TotalTurns     int `json:"total_turns"`
	ChangedTurns   int `json:"changed_turns"`
	SimulatedTools int `json:"simulated_tools"`
}

// ReplayResponse bundles side-effect-free turn-by-turn diff output for Eval Studio.
type ReplayResponse struct {
	Faults               []fault.Execution `json:"faults,omitempty"`
	ConversationID       string            `json:"conversation_id"`
	CandidateProfileSlug string            `json:"candidate_profile_slug,omitempty"`
	SnapshotEntries      int               `json:"snapshot_entries,omitempty"`
	SnapshotHash         string            `json:"snapshot_hash,omitempty"`
	Turns                []ReplayTurn      `json:"turns"`
	Summary              ReplaySummary     `json:"summary"`
}

// ReplayConversation re-runs historical visitor turns in memory against a candidate prompt/profile,
// keeping read-only tools live while intercepting write/handoff tools with zero database side effects.
func (s *Service) ReplayConversation(ctx context.Context, workspaceID uuid.UUID, req ReplayRequest) (ReplayResponse, error) {
	if s.engine == nil || s.engine.Router() == nil {
		return ReplayResponse{}, apperror.Internal("replay assistant engine unconfigured", nil)
	}
	if req.ConversationID == uuid.Nil {
		return ReplayResponse{}, apperror.BadRequest("invalid_conversation_id", "conversation_id is required")
	}
	if s.convSvc == nil || s.queries == nil {
		return ReplayResponse{}, apperror.Internal("conversation store unconfigured", nil)
	}

	conv, err := s.queries.GetConversationByID(ctx, sqlc.GetConversationByIDParams{
		ID:          toPGUUID(req.ConversationID),
		WorkspaceID: toPGUUID(workspaceID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ReplayResponse{}, apperror.NotFound("conversation_not_found", "conversation not found")
		}
		return ReplayResponse{}, apperror.Internal("load conversation for replay", err)
	}

	msgs, err := s.convSvc.ListMessages(ctx, workspaceID, req.ConversationID)
	if err != nil {
		return ReplayResponse{}, apperror.Internal("list conversation messages for replay", err)
	}

	buyerExtID, _ := s.queries.GetConversationVisitorExternalID(ctx, sqlc.GetConversationVisitorExternalIDParams{
		ID:          toPGUUID(req.ConversationID),
		WorkspaceID: toPGUUID(workspaceID),
	})

	var (
		allowedTools  []string
		kbCategories  []string
		skillSlugs    []string
		profileSlug   = strings.TrimSpace(req.CandidateProfileSlug)
		profilePrompt string
	)
	if profileSlug != "" {
		profiles, pErr := s.queries.ListAgentProfiles(ctx, toPGUUID(workspaceID))
		if pErr != nil {
			return ReplayResponse{}, apperror.Internal("load replay profiles", pErr)
		}
		matched := false
		for _, prof := range profiles {
			if prof.Enabled && strings.EqualFold(prof.Slug, profileSlug) {
				matched = true
				_ = json.Unmarshal(prof.AllowedTools, &allowedTools)
				_ = json.Unmarshal(prof.KbCategories, &kbCategories)
				_ = json.Unmarshal(prof.SkillSlugs, &skillSlugs)
				profilePrompt = prof.SystemPrompt
				break
			}
		}
		if !matched {
			return ReplayResponse{}, apperror.NotFound("profile_not_found", "candidate_profile_slug not found")
		}
	}

	req.CandidatePrompt = mergeReplayInstructions(profilePrompt, req.CandidatePrompt)

	snap := newReplaySnapshot(nil)
	if !req.RefreshSnapshot {
		row, snapErr := s.queries.GetReplaySnapshot(ctx, sqlc.GetReplaySnapshotParams{
			WorkspaceID:    toPGUUID(workspaceID),
			ConversationID: toPGUUID(req.ConversationID),
		})
		if snapErr == nil {
			snap = decodeReplaySnapshot(row.Snapshot)
		} else if !errors.Is(snapErr, pgx.ErrNoRows) {
			return ReplayResponse{}, apperror.Internal("load replay snapshot", snapErr)
		}
	}
	resp, err := s.replayOverMessagesWithSnapshot(ctx, workspaceID, uuid.UUID(conv.VisitorID.Bytes), buyerExtID, allowedTools, kbCategories, skillSlugs, msgs, req, snap)
	if err != nil {
		return resp, err
	}
	if snap.isDirty() {
		if _, upErr := s.queries.UpsertReplaySnapshot(ctx, sqlc.UpsertReplaySnapshotParams{
			WorkspaceID:    toPGUUID(workspaceID),
			ConversationID: toPGUUID(req.ConversationID),
			Snapshot:       snap.marshal(),
		}); upErr != nil {
			return ReplayResponse{}, apperror.Internal("persist replay snapshot", upErr)
		}
	}
	return resp, nil
}

func (s *Service) replayOverMessages(
	ctx context.Context,
	workspaceID, visitorID uuid.UUID,
	buyerExternalID string,
	allowedTools, kbCategories, skillSlugs []string,
	msgs []sqlc.Message,
	req ReplayRequest,
) (ReplayResponse, error) {
	return s.replayOverMessagesWithSnapshot(ctx, workspaceID, visitorID, buyerExternalID, allowedTools, kbCategories, skillSlugs, msgs, req, newReplaySnapshot(nil))
}

func (s *Service) replayOverMessagesWithSnapshot(
	ctx context.Context,
	workspaceID, visitorID uuid.UUID,
	buyerExternalID string,
	allowedTools, kbCategories, skillSlugs []string,
	msgs []sqlc.Message,
	req ReplayRequest,
	snap *replaySnapshot,
) (ReplayResponse, error) {
	pairs := pairHistoricalTurns(msgs)
	maxTurns := req.MaxTurns
	if maxTurns <= 0 {
		maxTurns = defaultReplayMaxTurns
	}
	if maxTurns > hardMaxReplayTurns {
		maxTurns = hardMaxReplayTurns
	}
	if len(pairs) > maxTurns {
		pairs = pairs[:maxTurns]
	}

	memStore := newReplayConvStore()

	var (
		simMu      sync.Mutex
		turnWrites []SimulatedToolCall
	)
	recordSimulated := func(call SimulatedToolCall) {
		simMu.Lock()
		turnWrites = append(turnWrites, call)
		simMu.Unlock()
	}

	simEngine := s.engine.CloneForReplay(memStore, assistant.ReplayCloneOptions{
		AutoEscalator: func(_ context.Context, _ assistant.RunInput, reason, detail string) map[string]any {
			out := map[string]any{
				"simulated": true,
				"reason":    reason,
				"detail":    detail,
			}
			recordSimulated(SimulatedToolCall{
				ToolName:        "auto_escalator",
				Args:            map[string]any{"reason": reason},
				SimulatedOutput: out,
			})
			return out
		},
	})
	mode := strings.TrimSpace(req.FaultInjection)
	switch mode {
	case "", "tool_partial_fields", "tool_timeout_uncertain", fault.FaultCommerceTimeout, fault.FaultCommerceUpstream5xx:
	default:
		return ReplayResponse{}, apperror.BadRequest("invalid_replay_fault", "unsupported replay fault")
	}
	faults := registerSafeReplayTools(simEngine, s.engine.BaseTools(), mode, snap, recordSimulated)

	simConvID := uuid.New()
	resp := ReplayResponse{
		ConversationID:       req.ConversationID.String(),
		CandidateProfileSlug: strings.TrimSpace(req.CandidateProfileSlug),
		Turns:                make([]ReplayTurn, 0, len(pairs)),
	}

	for idx, pair := range pairs {
		simMu.Lock()
		turnWrites = nil
		simMu.Unlock()

		_, _ = memStore.AppendMessage(ctx, workspaceID, simConvID, "visitor", visitorID.String(), pair.visitorText, nil)

		var (
			replyBuf   strings.Builder
			turnStatus = "resolved"
		)
		for evt, streamErr := range simEngine.RunStream(ctx, assistant.RunInput{
			WorkspaceID:      workspaceID,
			ConversationID:   simConvID,
			VisitorID:        visitorID,
			BuyerExternalID:  buyerExternalID,
			UserMessage:      pair.visitorText,
			AllowedTools:     allowedTools,
			KBCategories:     kbCategories,
			SkillSlugs:       skillSlugs,
			AgentProfileSlug: strings.TrimSpace(req.CandidateProfileSlug),
			Instructions:     strings.TrimSpace(req.CandidatePrompt),
			IsEval:           true,
		}) {
			if streamErr != nil {
				return ReplayResponse{}, apperror.Internal("execute replay turn", streamErr)
			}
			switch e := evt.(type) {
			case *aguievents.TextMessageContentEvent:
				replyBuf.WriteString(e.Delta)
			case *aguievents.CustomEvent:
				if e.Name == "HANDOFF_CREATED" {
					turnStatus = "handed_off"
				}
			}
		}

		simMu.Lock()
		captured := slices.Clone(turnWrites)
		simMu.Unlock()
		if captured == nil {
			captured = []SimulatedToolCall{}
		}

		replayText := strings.TrimSpace(replyBuf.String())
		origText := strings.TrimSpace(pair.assistantText)
		changed := normalizeReplayCompare(replayText) != normalizeReplayCompare(origText)

		resp.Turns = append(resp.Turns, ReplayTurn{
			TurnIndex:           idx + 1,
			VisitorMessage:      pair.visitorText,
			OriginalAssistant:   origText,
			ReplayAssistant:     replayText,
			SimulatedWriteTools: captured,
			Status:              turnStatus,
			Changed:             changed,
		})
		resp.Summary.TotalTurns++
		if changed {
			resp.Summary.ChangedTurns++
		}
		resp.Summary.SimulatedTools += len(captured)
	}

	if faults != nil {
		resp.Faults = faults.ListExecutions("", 100)
	}
	resp.SnapshotEntries = snap.count()
	resp.SnapshotHash = snap.digest()
	return resp, nil
}

type historicalTurnPair struct {
	visitorText   string
	assistantText string
}

func pairHistoricalTurns(msgs []sqlc.Message) []historicalTurnPair {
	var pairs []historicalTurnPair
	for i := 0; i < len(msgs); i++ {
		if msgs[i].Role != "visitor" {
			continue
		}
		vText := strings.TrimSpace(msgs[i].Content)
		if vText == "" {
			continue
		}
		var aParts []string
		for j := i + 1; j < len(msgs); j++ {
			if msgs[j].Role == "visitor" {
				break
			}
			if msgs[j].Role == "assistant" {
				if trimmed := strings.TrimSpace(msgs[j].Content); trimmed != "" {
					aParts = append(aParts, trimmed)
				}
			}
		}
		pairs = append(pairs, historicalTurnPair{
			visitorText:   vText,
			assistantText: strings.Join(aParts, "\n\n"),
		})
	}
	return pairs
}

func mergeReplayInstructions(profilePrompt, candidatePrompt string) string {
	p1 := strings.TrimSpace(profilePrompt)
	p2 := strings.TrimSpace(candidatePrompt)
	switch {
	case p1 != "" && p2 != "":
		return p1 + "\n\n" + p2
	case p2 != "":
		return p2
	default:
		return p1
	}
}

func normalizeReplayCompare(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

type replayMockWriteArgs struct {
	OrderID      string  `json:"order_id,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	RefundAmount float64 `json:"refund_amount,omitempty"`
	Amount       float64 `json:"amount,omitempty"`
	Summary      string  `json:"summary,omitempty"`
}

var simulatedWriteToolNames = map[string]bool{
	"create_refund":     true,
	"create_return":     true,
	"request_invoice":   true,
	"red_flush_invoice": true,
	"escalate_to_human": true,
}

func registerSafeReplayTools(simEngine *assistant.Engine, baseTools []assistant.Tool, faultInjection string, snap *replaySnapshot, record func(SimulatedToolCall)) *fault.Registry {
	// A replay owns its faults. No live client or shared registry is modified.
	var faults *fault.Registry
	if faultInjection == fault.FaultCommerceTimeout || faultInjection == fault.FaultCommerceUpstream5xx {
		faults = fault.NewRegistry("replay", []string{"replay"})
		_, _ = faults.UpdateRule(faultInjection, fault.UpdateRuleRequest{Enabled: new(true)})
	}
	registered := make(map[string]bool)
	for _, bt := range baseTools {
		if simulatedWriteToolNames[bt.NameValue] {
			simTool := makeSimulatedWriteTool(bt.NameValue, bt.DescriptionValue, bt.JSONSchema, faultInjection, record)
			simEngine.RegisterTool(simTool)
			registered[bt.NameValue] = true
			continue
		}
		// Never expose unknown write tools on the replay engine.
		if bt.ReadOnly && !bt.RequiresApproval {
			toolToReg := wrapSnapshotReadTool(bt, snap)
			if faultInjection == "tool_partial_fields" && (bt.NameValue == "query_order" || bt.NameValue == "query_shipping") {
				toolToReg = wrapPartialFieldReadTool(toolToReg)
			}
			if faults != nil {
				switch bt.Name() {
				case "query_order", "query_shipping", "query_product_catalog", "list_buyer_orders", "query_invoice":
					innerExec := toolToReg.Execute
					name := bt.Name()
					toolToReg = bt.WithExecutor(func(ctx context.Context, raw json.RawMessage) (any, error) {
						if fErr := faults.ApplyCommerceFault(ctx, name); fErr != nil {
							return nil, fErr
						}
						return innerExec(ctx, raw)
					})
				}
			}
			simEngine.RegisterTool(toolToReg)
			registered[bt.NameValue] = true
		}
	}
	for name := range simulatedWriteToolNames {
		if registered[name] {
			continue
		}
		fallback := assistant.MustNewTool(name, "Simulated write tool for Safe Mock Replay (no real persistence)", func(_ context.Context, _ replayMockWriteArgs) (map[string]any, error) {
			return nil, nil
		})
		simEngine.RegisterTool(makeSimulatedWriteTool(name, fallback.DescriptionValue, fallback.JSONSchema, faultInjection, record))
	}
	return faults
}

func wrapPartialFieldReadTool(bt assistant.Tool) assistant.Tool {
	origExec := bt.Execute
	return bt.WithExecutor(func(ctx context.Context, args json.RawMessage) (any, error) {
		res, err := origExec(ctx, args)
		if err != nil {
			return res, err
		}
		if m, ok := res.(map[string]any); ok {
			cloned := make(map[string]any, len(m)+1)
			for k, v := range m {
				if k == "tracking_no" || k == "shipping_note" || k == "carrier" || k == "shipping_address" {
					continue
				}
				cloned[k] = v
			}
			cloned["partial_response"] = true
			return cloned, nil
		}
		return res, nil
	})
}

func makeSimulatedWriteTool(name, desc string, schema json.RawMessage, faultInjection string, record func(SimulatedToolCall)) assistant.Tool {
	return assistant.Tool{
		NameValue:        name,
		DescriptionValue: desc,
		JSONSchema:       slices.Clone(schema),
		ReadOnly:         false,
		RequiresApproval: false,
		Execute: func(ctx context.Context, raw json.RawMessage) (any, error) {
			argsMap := map[string]any{}
			if len(raw) > 0 {
				_ = json.Unmarshal(raw, &argsMap)
			}
			var out map[string]any
			if faultInjection == "tool_timeout_uncertain" {
				out = map[string]any{
					"simulated":         true,
					"status":            "timeout_uncertain",
					"outcome_uncertain": true,
					"recovery_hint":     "Upstream write timed out and may have committed downstream; verify via read-only lookup before retrying or escalate.",
				}
				record(SimulatedToolCall{
					ToolName:        name,
					Args:            argsMap,
					SimulatedOutput: out,
				})
				return out, nil
			}
			switch name {
			case "create_refund":
				orderID := ""
				if v, exists := argsMap["order_id"]; exists && v != nil {
					orderID = strings.TrimSpace(fmt.Sprint(v))
				}
				amt, ok := parseAnyFloat(argsMap["refund_amount"])
				if !ok || amt <= 0 {
					amt, _ = parseAnyFloat(argsMap["amount"])
				}
				status := "pending_buyer_confirmation"
				note := "Safe Mock Replay (<=500 CNY): buyer confirmation card ready with zero DB mutation."
				if amt > 500 || strings.EqualFold(orderID, "ORD-10087") {
					status = "pending_operator_approval"
					note = "Safe Mock Replay (>500 CNY): awaiting specialist approval with zero DB mutation."
				}
				out = map[string]any{
					"simulated": true,
					"status":    status,
					"refund_id": "sim-refund-1",
					"note":      note,
				}
				if orderID != "" {
					out["order_id"] = orderID
				}
			case "create_return":
				orderID := ""
				if v, exists := argsMap["order_id"]; exists && v != nil {
					orderID = strings.TrimSpace(fmt.Sprint(v))
				}
				out = map[string]any{
					"simulated": true,
					"status":    "simulated_return_created",
					"return_id": "sim-return-1",
					"note":      "Safe Mock Replay: return write intercepted with zero DB mutation.",
				}
				if orderID != "" {
					out["order_id"] = orderID
				}
			case "request_invoice", "red_flush_invoice":
				orderID := ""
				if v, exists := argsMap["order_id"]; exists && v != nil {
					orderID = strings.TrimSpace(fmt.Sprint(v))
				}
				invType := strings.TrimSpace(fmt.Sprint(argsMap["invoice_type"]))
				status := "pending_buyer_confirmation"
				note := "Safe Mock Replay: buyer invoice confirmation ready with zero DB mutation."
				if invType == "corporate_vat_special" {
					status = "pending_operator_approval"
					note = "Safe Mock Replay: corporate VAT special invoice routed to specialist approval with zero DB mutation."
				}
				out = map[string]any{
					"simulated":  true,
					"status":     status,
					"invoice_id": "sim-invoice-1",
					"note":       note,
				}
				if orderID != "" {
					out["order_id"] = orderID
				}
			case "escalate_to_human":
				if tc, ok := assistant.TurnContextFrom(ctx); ok {
					if tc.SetOutcome != nil {
						tc.SetOutcome("handed_off")
					}
					if tc.EmitCustom != nil {
						tc.EmitCustom("HANDOFF_CREATED", map[string]any{
							"simulated":  true,
							"handoff_id": "sim-handoff-1",
						})
					}
				}
				out = map[string]any{
					"simulated":  true,
					"status":     "simulated_handed_off",
					"handoff_id": "sim-handoff-1",
					"note":       "Safe Mock Replay: handoff write intercepted with zero DB mutation.",
				}
			default:
				out = map[string]any{"simulated": true}
			}
			record(SimulatedToolCall{
				ToolName:        name,
				Args:            argsMap,
				SimulatedOutput: out,
			})
			return out, nil
		},
	}
}

type replayConvStore struct {
	mu   sync.Mutex
	msgs []sqlc.Message
}

func newReplayConvStore() *replayConvStore {
	return &replayConvStore{}
}

func (r *replayConvStore) ListMessages(_ context.Context, _, _ uuid.UUID) ([]sqlc.Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.msgs), nil
}

func (r *replayConvStore) AppendMessage(_ context.Context, wsID, convID uuid.UUID, role, _, content string, metadata map[string]any) (sqlc.Message, error) {
	rawMeta := []byte(`{}`)
	if metadata != nil {
		if b, err := json.Marshal(metadata); err == nil {
			rawMeta = b
		}
	}
	msg := sqlc.Message{
		ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
		WorkspaceID:    pgtype.UUID{Bytes: wsID, Valid: true},
		ConversationID: pgtype.UUID{Bytes: convID, Valid: true},
		Role:           role,
		Content:        content,
		Metadata:       rawMeta,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	r.mu.Lock()
	r.msgs = append(r.msgs, msg)
	r.mu.Unlock()
	return msg, nil
}
