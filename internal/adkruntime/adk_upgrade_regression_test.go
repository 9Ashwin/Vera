package adkruntime_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"net/http"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/anthropicmodel"
	"google.golang.org/genai"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/skills"
)

type fakeNetTimeoutErr struct {
	msg     string
	timeout bool
}

func (e fakeNetTimeoutErr) Error() string   { return e.msg }
func (e fakeNetTimeoutErr) Timeout() bool   { return e.timeout }
func (e fakeNetTimeoutErr) Temporary() bool { return e.timeout }

type fakeStreamLLM struct {
	name   string
	chunks []*model.LLMResponse
}

func (f *fakeStreamLLM) Name() string                     { return f.name }
func (f *fakeStreamLLM) Capabilities() model.Capabilities { return model.Capabilities{} }

func (f *fakeStreamLLM) GenerateContent(_ context.Context, _ *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		for _, c := range f.chunks {
			if !yield(c, nil) {
				return
			}
		}
	}
}

// TestADKUpgradeRegression_RunSingleTurnAgent_ModeSingleTurn guards Vera's SequentialAgent wrapper
// in RunSingleTurnAgent against ADK v2 upgrades.
// ADK v2.9.0 rejects root ModeSingleTurn LLMAgents inside runner.Run ("root LlmAgent must use ModeChat"),
// so RunSingleTurnAgent wraps ModeSingleTurn agents (Copilot / Eval Judge) in a 1-step SequentialAgent.
func TestADKUpgradeRegression_RunSingleTurnAgent_ModeSingleTurn(t *testing.T) {
	ctx := t.Context()

	var copilotIncludeNone bool
	copilotLLM := &scriptedLLM{
		name: "upgrade-copilot",
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(_ context.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				// ModeSingleTurn + IncludeContentsNone sends strictly the current turn prompt.
				copilotIncludeNone = len(req.Contents) == 1
				return &model.LLMResponse{
					Content:      genai.NewContentFromText(`{"summary":"ok","suggested_reply":"您好"}`, genai.RoleModel),
					TurnComplete: true,
				}, nil
			},
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				t.Fatal("ModeSingleTurn Copilot agent must terminate after 1 turn")
				return nil, nil
			},
		},
	}

	copilotAg, err := adkruntime.NewCopilotAgent(copilotLLM, `Return JSON: {"summary":"...","suggested_reply":"..."}`)
	if err != nil {
		t.Fatalf("NewCopilotAgent: %v", err)
	}
	out, _, err := adkruntime.RunSingleTurnAgent(ctx, copilotAg, "draft reply")
	if err != nil {
		t.Fatalf("RunSingleTurnAgent(Copilot): %v", err)
	}
	if !strings.Contains(out, `"suggested_reply"`) || !copilotIncludeNone || copilotLLM.callIndex.Load() != 1 {
		t.Fatalf("unexpected copilot regression result: out=%q calls=%d includeNone=%v", out, copilotLLM.callIndex.Load(), copilotIncludeNone)
	}

	judgeLLM := &scriptedLLM{
		name: "upgrade-judge",
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(_ context.Context, _ *model.LLMRequest) (*model.LLMResponse, error) {
				return &model.LLMResponse{
					Content:      genai.NewContentFromText(`{"accuracy":30,"policy_compliance":30,"completeness":20,"tone_clarity":20,"reason":"verified"}`, genai.RoleModel),
					TurnComplete: true,
				}, nil
			},
			func(context.Context, *model.LLMRequest) (*model.LLMResponse, error) {
				t.Fatal("ModeSingleTurn Judge agent must terminate after 1 turn")
				return nil, nil
			},
		},
	}
	judgeAg, err := adkruntime.NewJudgeAgent(judgeLLM, `Return rubric JSON: {"accuracy": 30}`)
	if err != nil {
		t.Fatalf("NewJudgeAgent: %v", err)
	}
	judgeOut, _, err := adkruntime.RunSingleTurnAgent(ctx, judgeAg, "grade response")
	if err != nil {
		t.Fatalf("RunSingleTurnAgent(Judge): %v", err)
	}
	if !strings.Contains(judgeOut, `"accuracy":30`) || judgeLLM.callIndex.Load() != 1 {
		t.Fatalf("unexpected judge regression result: out=%q calls=%d", judgeOut, judgeLLM.callIndex.Load())
	}
}

// TestADKUpgradeRegression_IsTransientModelError_TypedAndFallback locks typed SDK error extraction
// (openai-go, adk anthropicmodel, genai) and string fallback markers before any ADK version bump.
func TestADKUpgradeRegression_IsTransientModelError_TypedAndFallback(t *testing.T) {
	ctx := t.Context()

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if code, ok := adkruntime.ExtractHTTPStatusCode(&openai.Error{StatusCode: http.StatusTooManyRequests}); !ok || code != 429 {
		t.Fatalf("ExtractHTTPStatusCode(openai 429) = (%d, %v), want (429, true)", code, ok)
	}
	if code, ok := adkruntime.ExtractHTTPStatusCode(&anthropicmodel.APIError{StatusCode: 529}); !ok || code != 529 {
		t.Fatalf("ExtractHTTPStatusCode(anthropic 529) = (%d, %v), want (529, true)", code, ok)
	}
	if code, ok := adkruntime.ExtractHTTPStatusCode(genai.APIError{Code: http.StatusServiceUnavailable}); !ok || code != 503 {
		t.Fatalf("ExtractHTTPStatusCode(genai value 503) = (%d, %v), want (503, true)", code, ok)
	}
	if code, ok := adkruntime.ExtractHTTPStatusCode(&genai.APIError{Code: http.StatusBadGateway}); !ok || code != 502 {
		t.Fatalf("ExtractHTTPStatusCode(genai ptr 502) = (%d, %v), want (502, true)", code, ok)
	}

	cases := []struct {
		name string
		ctx  context.Context
		err  error
		want bool
	}{
		{"openai_429", ctx, &openai.Error{StatusCode: http.StatusTooManyRequests}, true},
		{"openai_503", ctx, &openai.Error{StatusCode: http.StatusServiceUnavailable}, true},
		{"openai_400", ctx, &openai.Error{StatusCode: http.StatusBadRequest}, false},
		{"openai_401", ctx, &openai.Error{StatusCode: http.StatusUnauthorized}, false},
		{"openai_403", ctx, &openai.Error{StatusCode: http.StatusForbidden}, false},
		{"anthropic_429", ctx, &anthropicmodel.APIError{StatusCode: 429}, true},
		{"anthropic_529", ctx, &anthropicmodel.APIError{StatusCode: 529}, true},
		{"anthropic_400", ctx, &anthropicmodel.APIError{StatusCode: 400}, false},
		{"genai_val_503", ctx, genai.APIError{Code: 503}, true},
		{"genai_ptr_429", ctx, &genai.APIError{Code: 429}, true},
		{"genai_val_403", ctx, genai.APIError{Code: 403}, false},
		{"net_timeout", ctx, fakeNetTimeoutErr{msg: "i/o timeout", timeout: true}, true},
		{"net_nontimeout", ctx, fakeNetTimeoutErr{msg: "invalid host", timeout: false}, false},
		{"io_eof", ctx, io.EOF, true},
		{"io_unexpected_eof", ctx, io.ErrUnexpectedEOF, true},
		{"deadline_live_ctx", ctx, context.DeadlineExceeded, true},
		{"deadline_canceled_ctx", canceledCtx, context.DeadlineExceeded, false},
		{"context_canceled", ctx, fmt.Errorf("aborted: %w", context.Canceled), false},
	}

	for _, marker := range []string{
		"status 429", "429 too many requests",
		"status 500", "status 502", "status 503", "status 504", "status 529",
		"500 internal server error", "502 bad gateway", "503 service unavailable", "504 gateway timeout",
		"service unavailable", "overloaded", "connection reset", "connection refused",
	} {
		cases = append(cases, struct {
			name string
			ctx  context.Context
			err  error
			want bool
		}{
			name: "marker_" + strings.ReplaceAll(marker, " ", "_"),
			ctx:  ctx,
			err:  errors.New("upstream error: " + marker),
			want: true,
		})
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := adkruntime.IsTransientModelError(tc.ctx, tc.err); got != tc.want {
				t.Fatalf("IsTransientModelError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestADKUpgradeRegression_StreamHygieneModel_DSMLAndRepetition verifies DSML tag stripping and
// degenerate repetition halting at the model.LLM boundary without mutating caller response fixtures.
func TestADKUpgradeRegression_StreamHygieneModel_DSMLAndRepetition(t *testing.T) {
	ctx := t.Context()

	rawDSMLResp := &model.LLMResponse{
		Content: &genai.Content{
			Role: genai.RoleModel,
			Parts: []*genai.Part{
				{Text: "<｜DSML｜function_calls>"},
				{Text: "正常回复内容。"},
				{Text: "</｜DSML｜function_calls>"},
			},
		},
		TurnComplete: true,
	}
	dsmlInner := &fakeStreamLLM{
		name: "dsml-raw",
		chunks: []*model.LLMResponse{
			{
				Content: &genai.Content{
					Role:  genai.RoleModel,
					Parts: []*genai.Part{{Text: "<｜DSML｜invoke name=\"x\">"}},
				},
				Partial: true,
			},
			rawDSMLResp,
		},
	}
	decoratedDSML := adkruntime.NewStreamHygieneModel(dsmlInner)
	if adkruntime.NewStreamHygieneModel(decoratedDSML) != decoratedDSML {
		t.Fatal("expected NewStreamHygieneModel to be idempotent")
	}

	var gotResps []*model.LLMResponse
	for resp, err := range decoratedDSML.GenerateContent(ctx, &model.LLMRequest{}, true) {
		if err != nil {
			t.Fatalf("GenerateContent unexpected error: %v", err)
		}
		gotResps = append(gotResps, resp)
	}
	if len(gotResps) != 1 {
		t.Fatalf("expected DSML-only partial chunk to be skipped leaving 1 final chunk, got %d", len(gotResps))
	}
	if len(gotResps[0].Content.Parts) != 1 || gotResps[0].Content.Parts[0].Text != "正常回复内容。" {
		t.Fatalf("unexpected sanitized parts: %+v", gotResps[0].Content.Parts)
	}
	if len(rawDSMLResp.Content.Parts) != 3 {
		t.Fatalf("caller fixture was mutated: parts len = %d, want 3", len(rawDSMLResp.Content.Parts))
	}

	phrase := "请稍等我正在为您核实订单信息，"
	repeatChunks := make([]*model.LLMResponse, 0, 10)
	for range 10 {
		repeatChunks = append(repeatChunks, &model.LLMResponse{
			Content: &genai.Content{
				Role:  genai.RoleModel,
				Parts: []*genai.Part{{Text: phrase}},
			},
			Partial: true,
		})
	}
	repeatInner := &fakeStreamLLM{name: "repeat-raw", chunks: repeatChunks}
	decoratedRepeat := adkruntime.NewStreamHygieneModel(repeatInner)

	var streamedCount int
	var terminal *model.LLMResponse
	for resp, err := range decoratedRepeat.GenerateContent(ctx, &model.LLMRequest{}, true) {
		if err != nil {
			t.Fatalf("GenerateContent repetition unexpected error: %v", err)
		}
		if resp.Partial {
			streamedCount++
		} else {
			terminal = resp
		}
	}
	if streamedCount != 5 {
		t.Fatalf("expected repetition sentinel to halt on 6th chunk after 5 partials, got %d partials", streamedCount)
	}
	if terminal == nil || !terminal.TurnComplete || terminal.Partial {
		t.Fatalf("expected terminal TurnComplete non-partial response after halt, got %+v", terminal)
	}
}

// TestADKUpgradeRegression_SkillToolsetContract verifies ADK's native skilltoolset registers
// list_skills/load_skill/load_skill_resource and injects <available_skills> XML into SystemInstruction.
func TestADKUpgradeRegression_SkillToolsetContract(t *testing.T) {
	ctx := t.Context()

	var (
		hasListSkills   bool
		hasLoadSkill    bool
		hasLoadResource bool
		sysInstText     string
	)
	inspectLLM := &scriptedLLM{
		name: "skill-inspect-llm",
		steps: []func(context.Context, *model.LLMRequest) (*model.LLMResponse, error){
			func(_ context.Context, req *model.LLMRequest) (*model.LLMResponse, error) {
				_, hasListSkills = req.Tools["list_skills"]
				_, hasLoadSkill = req.Tools["load_skill"]
				_, hasLoadResource = req.Tools["load_skill_resource"]
				if req.Config != nil && req.Config.SystemInstruction != nil {
					var sb strings.Builder
					for _, p := range req.Config.SystemInstruction.Parts {
						if p != nil {
							sb.WriteString(p.Text)
						}
					}
					sysInstText = sb.String()
				}
				return &model.LLMResponse{
					Content:      genai.NewContentFromText("reviewed skill catalog", genai.RoleModel),
					TurnComplete: true,
				}, nil
			},
		},
	}

	src := adkruntime.NewMergedSkillSource(adkruntime.MergedSkillSourceConfig{
		EmbeddedFS: skills.FS,
	})
	ag, err := adkruntime.BuildSupportAgent(ctx, adkruntime.SupportAgentConfig{
		Model:        inspectLLM,
		SystemPrompt: "Base prompt",
		SkillSource:  src,
	})
	if err != nil {
		t.Fatalf("BuildSupportAgent(SkillSource): %v", err)
	}

	runSingleTurn(t, ag, nil, "check refund SOP")
	if !hasListSkills || !hasLoadSkill || !hasLoadResource {
		t.Fatalf("missing skilltoolset tools: list_skills=%v load_skill=%v load_skill_resource=%v",
			hasListSkills, hasLoadSkill, hasLoadResource)
	}
	for _, want := range []string{"<available_skills>", "return-refund", "shipping-issue", "invoice"} {
		if !strings.Contains(sysInstText, want) {
			t.Fatalf("expected SystemInstruction to contain %q, got:\n%s", want, sysInstText)
		}
	}
}
