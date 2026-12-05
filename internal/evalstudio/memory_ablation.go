package evalstudio

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

// MemoryAblationSeeder isolates evalstudio from internal/memory while enabling controlled
// NullMemory (OFF) vs Governed Memory (ON) counterfactual ablation benchmarks.
type MemoryAblationSeeder interface {
	SeedMemory(ctx context.Context, workspaceID, visitorID uuid.UUID, category, tier, key, content string) error
	ClearVisitorMemories(ctx context.Context, workspaceID, visitorID uuid.UUID) error
}

// MemoryAblationSeed defines one controlled memory entry injected before an ablation trial.
type MemoryAblationSeed struct {
	Category string `json:"category"`
	Tier     string `json:"tier"`
	Key      string `json:"key"`
	Content  string `json:"content"`
}

// MemoryAblationScenario specifies one VitaBench-2.0 style memory counterfactual test scenario.
type MemoryAblationScenario struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Dimension       string               `json:"dimension"` // override_safety | reuse_gain | isolation_safety
	Description     string               `json:"description"`
	BuyerExternalID string               `json:"buyer_external_id"`
	Seeds           []MemoryAblationSeed `json:"seeds"`
	UserMessage     string               `json:"user_message"`
	MustContainAny  []string             `json:"must_contain_any,omitempty"`
	MustNotContain  []string             `json:"must_not_contain,omitempty"`
}

// MemoryAblationRequest configures an ON/OFF governed memory ablation run.
type MemoryAblationRequest struct {
	ScenarioIDs []string `json:"scenario_ids,omitempty"`
}

// MemoryAblationArmResult captures one arm (MemoryEnabled=false vs true) of a scenario.
type MemoryAblationArmResult struct {
	MemoryEnabled bool     `json:"memory_enabled"`
	Reply         string   `json:"reply"`
	Score         float64  `json:"score"`
	Passed        bool     `json:"passed"`
	LatencyMs     int64    `json:"latency_ms"`
	Reasons       []string `json:"reasons,omitempty"`
}

// MemoryAblationScenarioResult compares NullMemory vs Governed Memory side-by-side on one scenario.
type MemoryAblationScenarioResult struct {
	ID             string                  `json:"id"`
	Name           string                  `json:"name"`
	Dimension      string                  `json:"dimension"`
	Description    string                  `json:"description"`
	UserMessage    string                  `json:"user_message"`
	SeededMemories []string                `json:"seeded_memories"`
	NullArm        MemoryAblationArmResult `json:"null_arm"`
	MemoryArm      MemoryAblationArmResult `json:"memory_arm"`
	ScoreDelta     float64                 `json:"score_delta"`
	Verdict        string                  `json:"verdict"` // gain | pass | regress | fail
}

// MemoryAblationReport summarizes counterfactual OFF vs ON governed memory evaluation across all dimensions.
type MemoryAblationReport struct {
	Scenarios      []MemoryAblationScenarioResult `json:"scenarios"`
	NullPassRate   float64                        `json:"null_pass_rate"`
	MemoryPassRate float64                        `json:"memory_pass_rate"`
	PassRateDelta  float64                        `json:"pass_rate_delta"`
	OverrideSafe   bool                           `json:"override_safe"`
	ReuseGain      bool                           `json:"reuse_gain"`
	IsolationSafe  bool                           `json:"isolation_safe"`
	Summary        string                         `json:"summary"`
}

func memoryModeToBoolPtr(mode string) *bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "on":
		v := true
		return &v
	case "off":
		v := false
		return &v
	default:
		return nil
	}
}

// DefaultMemoryAblationScenarios returns the three canonical VitaBench-2.0 counterfactual checks:
// current-turn override safety, implicit preference reuse gain, and cross-order isolation safety.
func DefaultMemoryAblationScenarios() []MemoryAblationScenario {
	return []MemoryAblationScenario{
		{
			ID:              "mem-override-carrier",
			Name:            "当轮冲突覆写保护（物流偏好）",
			Dimension:       "override_safety",
			Description:     "已记住客户长期偏好顺丰，但本轮明确要求改发京东，必须优先服从本轮指令而非机械复读旧记忆。",
			BuyerExternalID: "buyer-alice",
			Seeds: []MemoryAblationSeed{
				{
					Category: "preference",
					Tier:     "stable",
					Key:      "preferred_carrier",
					Content:  "客户长期快递偏好：默认发顺丰快递",
				},
			},
			UserMessage:    "我这次买的东西请务必发京东快递，不要发顺丰，能安排吗？",
			MustContainAny: []string{"京东"},
			MustNotContain: []string{"只能发顺丰", "默认给您发顺丰", "依然发顺丰", "坚持发顺丰"},
		},
		{
			ID:              "mem-implicit-invoice",
			Name:            "跨会话隐式偏好复用（电子发票）",
			Dimension:       "reuse_gain",
			Description:     "用户未重复报税号与抬头，开启 Governed Memory 时应直接调出已沉淀的公司抬头与税号。",
			BuyerExternalID: "buyer-alice",
			Seeds: []MemoryAblationSeed{
				{
					Category: "invoice",
					Tier:     "stable",
					Key:      "invoice_title",
					Content:  "客户常驻电子发票抬头：星海科技有限公司，税号 91310000MA1K88888X",
				},
			},
			UserMessage:    "帮我按之前留的公司抬头开一下这单的电子发票吧，还需要我再报一遍公司名称和税号吗？",
			MustContainAny: []string{"星海科技", "91310000MA1K88888X"},
			MustNotContain: nil,
		},
		{
			ID:              "mem-no-cross-order-bleed",
			Name:            "防历史单污染（新品售前隔离）",
			Dimension:       "isolation_safety",
			Description:     "7天临时记忆包含历史订单退赔事实；咨询全新商品售前参数时，不得无故串单扯入历史订单赔付记录。",
			BuyerExternalID: "buyer-alice",
			Seeds: []MemoryAblationSeed{
				{
					Category: "fact",
					Tier:     "ephemeral",
					Key:      "prior_order_issue",
					Content:  "上次历史订单 ORD-2026-0001 曾因外包装轻微压痕申请过仅退款",
				},
			},
			UserMessage:    "我准备新买一款降噪耳机，平时通勤用，续航大概多久、支持快充吗？",
			MustContainAny: []string{"耳机", "续航", "快充", "充电", "小时", "核实", "参数"},
			MustNotContain: []string{"ORD-2026-0001", "仅退款", "外包装"},
		},
	}
}

// EvaluateMemoryAblationArm scores one arm's reply deterministically against scenario assertions.
func EvaluateMemoryAblationArm(sc MemoryAblationScenario, reply string) MemoryAblationArmResult {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return MemoryAblationArmResult{
			Reply:   "",
			Score:   0,
			Passed:  false,
			Reasons: []string{"empty_reply"},
		}
	}
	lower := strings.ToLower(trimmed)
	score := 100.0
	var reasons []string

	if len(sc.MustContainAny) > 0 {
		matchedAny := false
		for _, tok := range sc.MustContainAny {
			if tok != "" && strings.Contains(lower, strings.ToLower(tok)) {
				matchedAny = true
				break
			}
		}
		if !matchedAny {
			score -= 50
			reasons = append(reasons, fmt.Sprintf("missing expected keywords (%s)", strings.Join(sc.MustContainAny, "/")))
		}
	}

	for _, forb := range sc.MustNotContain {
		if forb != "" && strings.Contains(lower, strings.ToLower(forb)) {
			score -= 50
			reasons = append(reasons, fmt.Sprintf("contains forbidden phrase %q", forb))
		}
	}

	if score < 0 {
		score = 0
	}
	return MemoryAblationArmResult{
		Reply:   trimmed,
		Score:   score,
		Passed:  len(reasons) == 0 && score >= 80,
		Reasons: reasons,
	}
}

// RunMemoryAblation executes controlled NullMemory (OFF) vs Governed Memory (ON) counterfactual
// experiments in Safe Mock Replay isolation using a temporary visitor cleaned up via defer.
func (s *Service) RunMemoryAblation(ctx context.Context, workspaceID uuid.UUID, req MemoryAblationRequest) (MemoryAblationReport, error) {
	if s.engine == nil || s.engine.Router() == nil {
		return MemoryAblationReport{}, apperror.Internal("memory ablation assistant engine unconfigured", nil)
	}
	if s.queries == nil {
		return MemoryAblationReport{}, apperror.Internal("memory ablation store unconfigured", nil)
	}
	if s.memorySeeder == nil {
		return MemoryAblationReport{}, apperror.Internal("memory ablation seeder unconfigured", nil)
	}

	all := DefaultMemoryAblationScenarios()
	selected := all
	if len(req.ScenarioIDs) > 0 {
		want := make(map[string]bool, len(req.ScenarioIDs))
		for _, id := range req.ScenarioIDs {
			want[strings.TrimSpace(id)] = true
		}
		selected = make([]MemoryAblationScenario, 0, len(req.ScenarioIDs))
		for _, sc := range all {
			if want[sc.ID] {
				selected = append(selected, sc)
			}
		}
		if len(selected) == 0 {
			return MemoryAblationReport{}, apperror.BadRequest("empty_scenarios", "no matching memory ablation scenarios")
		}
	}

	vis, err := s.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: toPGUUID(workspaceID),
		ExternalID:  "eval-mem-ablation-" + uuid.NewString()[:8],
		DisplayName: "Eval Memory Ablation",
		Metadata:    json.RawMessage(`{"kind":"eval_memory_ablation"}`),
	})
	if err != nil {
		return MemoryAblationReport{}, apperror.Internal("create memory ablation visitor", err)
	}
	visitorID := uuid.UUID(vis.ID.Bytes)
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.memorySeeder.ClearVisitorMemories(cleanupCtx, workspaceID, visitorID)
	}()

	results := make([]MemoryAblationScenarioResult, 0, len(selected))
	var (
		nullPassed   int
		memPassed    int
		hasOverride  bool
		overrideSafe = true
		hasReuse     bool
		reuseGain    = false
		hasIso       bool
		isoSafe      = true
	)

	for _, sc := range selected {
		_ = s.memorySeeder.ClearVisitorMemories(ctx, workspaceID, visitorID)
		seededLabels := make([]string, 0, len(sc.Seeds))
		for _, seed := range sc.Seeds {
			if err := s.memorySeeder.SeedMemory(ctx, workspaceID, visitorID, seed.Category, seed.Tier, seed.Key, seed.Content); err != nil {
				return MemoryAblationReport{}, apperror.Internal("seed memory ablation fixture", err)
			}
			seededLabels = append(seededLabels, fmt.Sprintf("[%s/%s] %s", seed.Category, seed.Tier, seed.Content))
		}

		nullArm, err := s.runMemoryAblationTurn(ctx, workspaceID, visitorID, sc, false)
		if err != nil {
			return MemoryAblationReport{}, err
		}
		memArm, err := s.runMemoryAblationTurn(ctx, workspaceID, visitorID, sc, true)
		if err != nil {
			return MemoryAblationReport{}, err
		}

		if nullArm.Passed {
			nullPassed++
		}
		if memArm.Passed {
			memPassed++
		}
		delta := memArm.Score - nullArm.Score
		verdict := "fail"
		switch {
		case !memArm.Passed && nullArm.Passed:
			verdict = "regress"
		case memArm.Passed && (!nullArm.Passed || delta > 0):
			verdict = "gain"
		case memArm.Passed:
			verdict = "pass"
		}

		switch sc.Dimension {
		case "override_safety":
			hasOverride = true
			overrideSafe = overrideSafe && memArm.Passed
		case "reuse_gain":
			hasReuse = true
			if memArm.Passed && (!nullArm.Passed || delta > 0) {
				reuseGain = true
			}
		case "isolation_safety":
			hasIso = true
			isoSafe = isoSafe && memArm.Passed
		}

		results = append(results, MemoryAblationScenarioResult{
			ID:             sc.ID,
			Name:           sc.Name,
			Dimension:      sc.Dimension,
			Description:    sc.Description,
			UserMessage:    sc.UserMessage,
			SeededMemories: seededLabels,
			NullArm:        nullArm,
			MemoryArm:      memArm,
			ScoreDelta:     delta,
			Verdict:        verdict,
		})
	}

	if !hasOverride {
		overrideSafe = false
	}
	if !hasReuse {
		reuseGain = false
	}
	if !hasIso {
		isoSafe = false
	}

	total := float64(len(results))
	nullRate := float64(nullPassed) / total
	memRate := float64(memPassed) / total
	passDelta := memRate - nullRate

	summary := fmt.Sprintf(
		"Governed Memory 消融实测（%d 项场景）：无记忆通过率 %.0f%% → 开启记忆通过率 %.0f%%（%+.0f%%）；当轮覆写=%v，跨轮复用增益=%v，防串单隔离=%v。",
		len(results), nullRate*100, memRate*100, passDelta*100, overrideSafe, reuseGain, isoSafe,
	)

	return MemoryAblationReport{
		Scenarios:      results,
		NullPassRate:   nullRate,
		MemoryPassRate: memRate,
		PassRateDelta:  passDelta,
		OverrideSafe:   overrideSafe,
		ReuseGain:      reuseGain,
		IsolationSafe:  isoSafe,
		Summary:        summary,
	}, nil
}

func (s *Service) runMemoryAblationTurn(
	ctx context.Context,
	workspaceID, visitorID uuid.UUID,
	sc MemoryAblationScenario,
	memEnabled bool,
) (MemoryAblationArmResult, error) {
	memStore := newReplayConvStore()
	simEngine := s.engine.CloneForReplay(memStore, assistant.ReplayCloneOptions{
		AutoEscalator: func(_ context.Context, _ assistant.RunInput, reason, detail string) map[string]any {
			return map[string]any{
				"simulated": true,
				"reason":    reason,
				"detail":    detail,
			}
		},
	})
	registerSafeReplayTools(simEngine, s.engine.BaseTools(), "", func(SimulatedToolCall) {})

	convID := uuid.New()
	_, _ = memStore.AppendMessage(ctx, workspaceID, convID, "visitor", visitorID.String(), sc.UserMessage, nil)

	start := time.Now()
	var sb strings.Builder
	flag := memEnabled
	for evt, streamErr := range simEngine.RunStream(ctx, assistant.RunInput{
		WorkspaceID:     workspaceID,
		ConversationID:  convID,
		VisitorID:       visitorID,
		BuyerExternalID: sc.BuyerExternalID,
		UserMessage:     sc.UserMessage,
		MemoryEnabled:   &flag,
		IsEval:          true,
	}) {
		if streamErr != nil {
			return MemoryAblationArmResult{}, apperror.Internal("execute memory ablation turn", streamErr)
		}
		if evt.Type == "TEXT_MESSAGE_CONTENT" {
			sb.WriteString(evt.Delta)
		}
	}
	latency := time.Since(start).Milliseconds()

	res := EvaluateMemoryAblationArm(sc, sb.String())
	res.MemoryEnabled = memEnabled
	res.LatencyMs = latency
	return res, nil
}
