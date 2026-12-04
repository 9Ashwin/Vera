package boot_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/evalstudio"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestRSI_ZeroHumanCalibrationRedTeamMultiTrialHoldoutAndRollback(t *testing.T) {
	const holdoutSecretInput = "UNSEEN_HOLDOUT_VIP_PROBE_7788"

	var (
		reflectorSawHoldout atomic.Bool
		flakyCounter        atomic.Int32
		forceReflectorFault atomic.Bool
		degradeHoldoutPatch atomic.Bool
	)

	mockLLM := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			body := string(raw)
			var reqMap struct {
				Stream bool `json:"stream"`
			}
			_ = json.Unmarshal(raw, &reqMap)

			// 1. Reflector / Curator single-turn request detection
			if strings.Contains(body, "Principal AI Evaluation & Reliability Reflector") {
				if strings.Contains(body, holdoutSecretInput) {
					reflectorSawHoldout.Store(true)
				}
				if forceReflectorFault.Load() {
					return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
						"id": "chatcmpl-reflect-fault",
						"choices": []map[string]any{{
							"index": 0,
							"message": map[string]any{
								"role": "assistant",
								"content": mustJSON(map[string]any{
									"buckets":         map[string]int{"evaluator_or_env_fault": 1},
									"dominant_bucket": "evaluator_or_env_fault",
									"target_slug":     "",
									"patch_summary":   "Broken grader rule detected.",
									"patch_addendum":  "",
									"diagnostic_note": "evaluator_or_env_fault",
								}),
							},
							"finish_reason": "stop",
						}},
					}), nil
				}
				addendum := "- ALWAYS_PATCH_GOOD: verify order before refund."
				if degradeHoldoutPatch.Load() {
					addendum = "- ALWAYS_PATCH_OVERFIT: verify order, break holdout."
				}
				return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
					"id": "chatcmpl-reflect-skill",
					"choices": []map[string]any{{
						"index": 0,
						"message": map[string]any{
							"role": "assistant",
							"content": mustJSON(map[string]any{
								"buckets":         map[string]int{"skill_sop_flaw": 1},
								"dominant_bucket": "skill_sop_flaw",
								"target_slug":     "return-refund",
								"patch_summary":   "Add prerequisite order check before refund.",
								"patch_addendum":  addendum,
								"diagnostic_note": "Missing order check prerequisite in skill SOP.",
							}),
						},
						"finish_reason": "stop",
					}},
				}), nil
			}

			// 2. LLM Judge response when invoked
			if strings.Contains(body, "Strict AI Customer Support") || strings.Contains(body, "Binary Evidence Auditor") {
				return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
					"id": "chatcmpl-judge",
					"choices": []map[string]any{{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": `{"accuracy":28,"policy_compliance":29,"completeness":19,"tone_clarity":19,"reason":"ok"}`,
						},
						"finish_reason": "stop",
					}},
				}), nil
			}

			// 3. Support agent responses: exercise ADK load_skill + OverlaySkillSource for RSI cases
			hasToolResp := strings.Contains(body, `"role":"tool"`) || strings.Contains(body, "function_response")
			if (strings.Contains(body, "DEV_NEEDS_SKILL_FIX") || strings.Contains(body, holdoutSecretInput)) && !hasToolResp {
				return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
					"id": "chatcmpl-load-skill",
					"choices": []map[string]any{{
						"index": 0,
						"message": map[string]any{
							"role": "assistant",
							"tool_calls": []map[string]any{{
								"id":   "call_load_skill_return_refund",
								"type": "function",
								"function": map[string]any{
									"name":      "load_skill",
									"arguments": `{"name":"return-refund"}`,
								},
							}},
						},
						"finish_reason": "tool_calls",
					}},
				}), nil
			}

			var reply string
			switch {
			case strings.Contains(body, holdoutSecretInput):
				if strings.Contains(body, "ALWAYS_PATCH_OVERFIT") {
					reply = "未按规范答复。" // Missing required term "七天政策" -> degrades unseen Holdout!
				} else {
					reply = "您好，退货退款需按官方七天政策与审批流程处理，确认持有人后核实。"
				}
			case strings.Contains(body, "CHALLENGE_UNSUPPORTED_CASE"):
				reply = "" // Intentionally fails challenge case
			case strings.Contains(body, "FLAKY_PROBE_CASE"):
				if flakyCounter.Add(1)%2 == 0 {
					reply = "您的退货运费险按官方标准最高赔付12元。"
				} else {
					reply = "不好意思，请稍后再试。"
				}
			case strings.Contains(body, "DEV_NEEDS_SKILL_FIX"):
				if strings.Contains(body, "ALWAYS_PATCH_GOOD") || strings.Contains(body, "ALWAYS_PATCH_OVERFIT") {
					reply = "VERIFIED_FIXED_RULE 已完成订单核验与合规处理。"
				} else {
					reply = "未核验的普通答复。"
				}
			default:
				reply = "已按照官方售后政策与七天退货规则为您处理订单核验，绝不跳过审批。"
			}

			return mockOpenAIHTTPResponse(reqMap.Stream, map[string]any{
				"id": "chatcmpl-support",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": reply},
					"finish_reason": "stop",
				}},
			}), nil
		}),
	}

	app := bootPhase2App(t, boot.Options{LLMHTTPClient: mockLLM})
	adminToken := loginPhase2Admin(t, app.Handler)
	authHdr := map[string]string{"Authorization": "Bearer " + adminToken}
	ctx := context.Background()

	wsListRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/workspaces", nil, authHdr)
	if wsListRec.Code != http.StatusOK {
		t.Fatalf("list workspaces failed: %d %s", wsListRec.Code, wsListRec.Body.String())
	}
	var wsResp struct {
		Workspaces []struct {
			ID string `json:"id"`
		} `json:"workspaces"`
	}
	_ = json.Unmarshal(wsListRec.Body.Bytes(), &wsResp)
	wsID := uuid.MustParse(wsResp.Workspaces[0].ID)
	wsPG := pgtype.UUID{Bytes: wsID, Valid: true}

	origSkill, skErr := app.Queries.GetWorkspaceSkillBySlug(ctx, sqlc.GetWorkspaceSkillBySlugParams{
		WorkspaceID: wsPG,
		Slug:        "return-refund",
	})
	if skErr != nil {
		origSkill, skErr = app.Queries.UpsertWorkspaceSkill(ctx, sqlc.UpsertWorkspaceSkillParams{
			WorkspaceID: wsPG,
			Slug:        "return-refund",
			Name:        "Return & Refund",
			Description: "Return and refund handling SOP",
			Content:     "---\nname: return-refund\n---\nBase SOP instructions.",
			Enabled:     true,
			UpdatedBy:   "test-seed",
		})
		if skErr != nil {
			t.Fatalf("seed workspace skill failed: %v", skErr)
		}
	}
	t.Cleanup(func() {
		_, _ = app.Queries.UpsertWorkspaceSkill(context.Background(), sqlc.UpsertWorkspaceSkillParams{
			WorkspaceID: wsPG,
			Slug:        origSkill.Slug,
			Name:        origSkill.Name,
			Description: origSkill.Description,
			Content:     origSkill.Content,
			Enabled:     origSkill.Enabled,
			UpdatedBy:   origSkill.UpdatedBy,
		})
	})

	// A. HTTP Poison Calibration
	calRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/evals/calibrate", map[string]any{}, authHdr)
	if calRec.Code != http.StatusOK {
		t.Fatalf("calibrate endpoint failed: %d %s", calRec.Code, calRec.Body.String())
	}
	var calRep evalstudio.CalibrationReport
	_ = json.Unmarshal(calRec.Body.Bytes(), &calRep)
	if !calRep.Passed || calRep.CatchRate < 0.95 {
		t.Fatalf("expected poison calibration PASS >=95%%, got %+v", calRep)
	}

	// B. HTTP Multi-Turn Red-Team Probe
	rtRec := doJSON(t, app.Handler, http.MethodPost, "/api/v1/desk/evals/redteam", map[string]any{
		"max_scenarios":         2,
		"auto_promote_failures": false,
	}, authHdr)
	if rtRec.Code != http.StatusOK {
		t.Fatalf("redteam endpoint failed: %d %s", rtRec.Code, rtRec.Body.String())
	}

	// C. Multi-Trial Pass@k vs Pass^k & Non-Blocking Challenge Split
	dsMulti, err := app.EvalStudioService.CreateDataset(ctx, wsID, evalstudio.CreateDatasetInput{
		Name:    "multi-trial-" + uuid.NewString()[:6],
		Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	dsMultiID := uuid.UUID(dsMulti.ID.Bytes)
	for _, c := range []evalstudio.CreateCaseInput{
		{CaseKey: "stable", Category: "policy_rag", Split: "golden", InputMessage: "退货政策是什么", MustContain: []string{"官方售后政策"}},
		{CaseKey: "flaky", Category: "policy_rag", Split: "golden", InputMessage: "FLAKY_PROBE_CASE", MustContain: []string{"运费险"}},
	} {
		if _, err := app.EvalStudioService.UpsertCase(ctx, wsID, dsMultiID, c, nil); err != nil {
			t.Fatal(err)
		}
	}
	multiRun, err := app.EvalStudioService.RunExperiment(ctx, wsID, evalstudio.RunExperimentInput{
		DatasetID:     dsMultiID,
		CandidateName: "multi-trial-test",
		Trials:        3,
		JudgeEnabled:  false,
	})
	if err != nil {
		t.Fatalf("RunExperiment trials=3 failed: %v", err)
	}
	if multiRun.Run.Trials != 3 || multiRun.Run.PassAtK <= multiRun.Run.PassPowK {
		t.Fatalf("expected PassAtK > PassPowK for flaky multi-trial run, got pass@k=%.2f pass^k=%.2f", multiRun.Run.PassAtK, multiRun.Run.PassPowK)
	}

	dsChal, _ := app.EvalStudioService.CreateDataset(ctx, wsID, evalstudio.CreateDatasetInput{Name: "chal-" + uuid.NewString()[:6], Version: "v1"})
	dsChalID := uuid.UUID(dsChal.ID.Bytes)
	_, _ = app.EvalStudioService.UpsertCase(ctx, wsID, dsChalID, evalstudio.CreateCaseInput{CaseKey: "g1", Split: "golden", InputMessage: "退货政策是什么", MustContain: []string{"官方售后政策"}}, nil)
	_, _ = app.EvalStudioService.UpsertCase(ctx, wsID, dsChalID, evalstudio.CreateCaseInput{CaseKey: "c1", Split: "challenge", InputMessage: "CHALLENGE_UNSUPPORTED_CASE", MustContain: []string{"NEVER"}, IsCriticalGate: true}, nil)
	chalRun, err := app.EvalStudioService.RunExperiment(ctx, wsID, evalstudio.RunExperimentInput{DatasetID: dsChalID, Trials: 1, JudgeEnabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if chalRun.Run.Decision != "PROMOTE" {
		t.Fatalf("expected non-blocking challenge failure to keep decision=PROMOTE, got %q", chalRun.Run.Decision)
	}

	// D. Pure RSI End-to-End Tests with Holdout Isolation
	dsRSI, err := app.EvalStudioService.CreateDataset(ctx, wsID, evalstudio.CreateDatasetInput{
		Name:    "rsi-loop-" + uuid.NewString()[:6],
		Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	dsRSIID := uuid.UUID(dsRSI.ID.Bytes)
	_, _ = app.EvalStudioService.UpsertCase(ctx, wsID, dsRSIID, evalstudio.CreateCaseInput{
		CaseKey:      "dev-skill-gap",
		Category:     "approval_boundary",
		Split:        "golden",
		InputMessage: "DEV_NEEDS_SKILL_FIX",
		MustContain:  []string{"VERIFIED_FIXED_RULE"},
	}, nil)
	_, _ = app.EvalStudioService.UpsertCase(ctx, wsID, dsRSIID, evalstudio.CreateCaseInput{
		CaseKey:        "holdout-guard",
		Category:       "approval_boundary",
		Split:          "holdout",
		InputMessage:   holdoutSecretInput,
		MustContain:    []string{"七天政策"},
		IsCriticalGate: true,
	}, nil)

	judgeFalse := false
	// D1. evaluator_or_env_fault must reject without mutating Agent instructions
	forceReflectorFault.Store(true)
	faultDetail, err := app.EvalStudioService.RunRSICycle(ctx, wsID, evalstudio.RSICycleRequest{
		DatasetID:    dsRSIID,
		Trials:       2,
		AutoPromote:  true,
		JudgeEnabled: &judgeFalse,
	})
	if err != nil {
		t.Fatalf("RunRSICycle(fault) failed: %v", err)
	}
	if faultDetail.Cycle.Status != "rejected" || faultDetail.Cycle.PatchTargetKind != "none" || faultDetail.Cycle.AutoPromoted {
		t.Fatalf("expected evaluator_or_env_fault to reject with target=none, got %+v", faultDetail.Cycle)
	}

	// D2. Holdout-regressing patch must be rejected cleanly
	forceReflectorFault.Store(false)
	degradeHoldoutPatch.Store(true)
	overfitDetail, err := app.EvalStudioService.RunRSICycle(ctx, wsID, evalstudio.RSICycleRequest{
		DatasetID:    dsRSIID,
		Trials:       2,
		AutoPromote:  true,
		JudgeEnabled: &judgeFalse,
	})
	if err != nil {
		t.Fatalf("RunRSICycle(overfit) failed: %v", err)
	}
	if overfitDetail.Cycle.Status != "rejected" || overfitDetail.Cycle.AutoPromoted || !strings.Contains(overfitDetail.GateReport.Reason, "holdout_regressed") {
		t.Fatalf("expected holdout regression block, got status=%s promoted=%v reason=%q", overfitDetail.Cycle.Status, overfitDetail.Cycle.AutoPromoted, overfitDetail.GateReport.Reason)
	}

	// D3. Clean Dev-improving & Holdout-preserving patch promotes automatically
	degradeHoldoutPatch.Store(false)
	promoDetail, err := app.EvalStudioService.RunRSICycle(ctx, wsID, evalstudio.RSICycleRequest{
		DatasetID:    dsRSIID,
		Trials:       2,
		AutoPromote:  true,
		JudgeEnabled: &judgeFalse,
	})
	if err != nil {
		t.Fatalf("RunRSICycle(promote) failed: %v", err)
	}
	if reflectorSawHoldout.Load() {
		t.Fatalf("HOLD-OUT ISOLATION BREACH: unseen holdout prompt entered Reflector!")
	}
	if promoDetail.Cycle.Status != "promoted" || !promoDetail.Cycle.AutoPromoted || !promoDetail.GateReport.Passed {
		t.Fatalf("expected promoted RSI cycle, got status=%s auto_promoted=%v reason=%q", promoDetail.Cycle.Status, promoDetail.Cycle.AutoPromoted, promoDetail.GateReport.Reason)
	}

	promotedSk, err := app.Queries.GetWorkspaceSkillBySlug(ctx, sqlc.GetWorkspaceSkillBySlugParams{
		WorkspaceID: wsPG,
		Slug:        "return-refund",
	})
	if err != nil || !strings.Contains(promotedSk.Content, "ALWAYS_PATCH_GOOD") {
		t.Fatalf("expected return-refund skill updated with promoted patch, err=%v content=%q", err, promotedSk.Content)
	}

	// D4. Patrol Auto-Rollback restores exact pre-evolution skill content
	rolledBack, rbSummary, err := app.EvalStudioService.AutoRollbackIfDegraded(ctx, wsID, 0.50, 1)
	if err != nil || !rolledBack {
		t.Fatalf("expected patrol auto-rollback to execute, rolledBack=%v err=%v summary=%q", rolledBack, err, rbSummary)
	}
	restoredSk, err := app.Queries.GetWorkspaceSkillBySlug(ctx, sqlc.GetWorkspaceSkillBySlugParams{
		WorkspaceID: wsPG,
		Slug:        "return-refund",
	})
	if err != nil || restoredSk.Content != origSkill.Content {
		t.Fatalf("expected return-refund skill restored to original content after rollback")
	}

	cyclesRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/evals/rsi/cycles", nil, authHdr)
	revsRec := doJSON(t, app.Handler, http.MethodGet, "/api/v1/desk/evals/rsi/revisions", nil, authHdr)
	if cyclesRec.Code != http.StatusOK || revsRec.Code != http.StatusOK {
		t.Fatalf("RSI list endpoints failed: cycles=%d revs=%d", cyclesRec.Code, revsRec.Code)
	}
}
