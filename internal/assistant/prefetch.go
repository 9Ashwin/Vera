package assistant

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/9Ashwin/vera/internal/adkruntime"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
	"google.golang.org/genai"
)

type preparedExecutionInputs struct {
	historyContents []*genai.Content
	contextBlocks   []string
	skillSrc        skill.Source
	wsAPITools      []tool.Tool
}

type sopMatchSpec struct {
	slug     string
	keywords []string
}

var sopMatchSpecs = []sopMatchSpec{
	{
		slug: "return-refund",
		keywords: []string{
			"退货", "退款", "退了", "退换", "不想要", "拒收", "质量问题", "破损", "坏了",
			"少件", "漏发", "错发", "售后", "赔付", "补差价", "保价", "七天无理由",
			"refund", "return", "damaged", "defective", "broken", "exchange", "warranty",
		},
	},
	{
		slug: "invoice",
		keywords: []string{
			"发票", "专票", "普票", "抬头", "税号", "开票", "重开",
			"invoice", "vat", "tax id", "receipt", "billing",
		},
	},
	{
		slug: "shipping-issue",
		keywords: []string{
			"物流", "快递", "运单", "没收到", "未收到", "卡在", "停滞", "改地址",
			"催发货", "还没发", "云仓", "合箱", "包邮", "shipping", "tracking", "carrier", "delivery",
		},
	},
}

func matchInlineSOPSlugs(userMessage string) []string {
	lower := strings.ToLower(strings.TrimSpace(userMessage))
	if lower == "" {
		return nil
	}
	matched := make([]string, 0, 2)
	for _, spec := range sopMatchSpecs {
		for _, kw := range spec.keywords {
			if strings.Contains(lower, kw) {
				matched = append(matched, spec.slug)
				break
			}
		}
		if len(matched) >= 2 {
			break
		}
	}
	return matched
}

func buildInlineMatchedSOPBlock(ctx context.Context, skillSrc skill.Source, userMessage string) string {
	if skillSrc == nil {
		return ""
	}
	slugs := matchInlineSOPSlugs(userMessage)
	if len(slugs) == 0 {
		return ""
	}
	var sections []string
	for _, slug := range slugs {
		inst, err := skillSrc.LoadInstructions(ctx, slug)
		if err != nil {
			continue
		}
		trimmed := strings.TrimSpace(inst)
		if trimmed == "" {
			continue
		}
		sections = append(sections, fmt.Sprintf("[Preloaded Active Service SOP: %s — ALREADY LOADED, follow directly without calling load_skill again]\n%s", slug, trimmed))
	}
	return strings.Join(sections, "\n\n")
}

// collectContextBlocksParallel evaluates all non-nil ContextProviders concurrently while
// preserving deterministic original slice order and canceling peers on the first error.
func collectContextBlocksParallel(ctx context.Context, provs []ContextProvider, userMessage string) ([]string, error) {
	if len(provs) == 0 {
		return nil, nil
	}

	pCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	blocks := make([]string, len(provs))
	var (
		wg       sync.WaitGroup
		firstErr error
		errOnce  sync.Once
	)

	for i, cp := range provs {
		if cp == nil {
			continue
		}
		wg.Add(1)
		go func(idx int, provider ContextProvider) {
			defer wg.Done()
			block, err := provider(pCtx, userMessage)
			if err != nil {
				errOnce.Do(func() {
					firstErr = fmt.Errorf("context provider: %w", err)
					cancel()
				})
				return
			}
			blocks[idx] = strings.TrimSpace(block)
		}(i, cp)
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}

	out := make([]string, 0, len(provs))
	for _, b := range blocks {
		if b != "" {
			out = append(out, b)
		}
	}
	return out, nil
}

func (e *Engine) buildTurnSkillSource(input RunInput) skill.Source {
	var skillSrc skill.Source
	if e.skillSourceFactory != nil && input.WorkspaceID != uuid.Nil {
		skillSrc = e.skillSourceFactory(input.WorkspaceID)
	}
	mergedSkillOverrides := e.replaySkillOverrides
	if len(input.SkillOverrides) > 0 {
		mergedSkillOverrides = input.SkillOverrides
	}
	if len(mergedSkillOverrides) > 0 {
		ovRecords := make(map[string]adkruntime.SkillRecord, len(mergedSkillOverrides))
		for slug, content := range mergedSkillOverrides {
			if strings.TrimSpace(content) == "" {
				continue
			}
			ovRecords[slug] = adkruntime.SkillRecord{
				Slug:    slug,
				Content: content,
				Enabled: true,
			}
		}
		skillSrc = adkruntime.NewOverlaySkillSource(skillSrc, ovRecords)
	}
	return skillSrc
}

func (e *Engine) prepareExecutionInputs(ctx context.Context, input RunInput) (preparedExecutionInputs, error) {
	prepCtx, prepSpan := telemetry.StartChildObservation(ctx, "pre-llm-prepare", "span", "", "")
	allCtxProvs := make([]ContextProvider, 0, len(e.ctxProvs)+len(input.ContextProviders))
	allCtxProvs = append(allCtxProvs, e.ctxProvs...)
	allCtxProvs = append(allCtxProvs, input.ContextProviders...)

	skillSrc := e.buildTurnSkillSource(input)

	var (
		historyContents []*genai.Content
		histErr         error
		contextBlocks   []string
		ctxProvErr      error
		inlineSOP       string
		wsAPITools      []tool.Tool
		wg              sync.WaitGroup
	)

	wg.Add(4)
	go func() {
		defer wg.Done()
		historyContents, histErr = e.loadConversationHistoryWithCompaction(prepCtx, input)
	}()
	go func() {
		defer wg.Done()
		contextBlocks, ctxProvErr = collectContextBlocksParallel(prepCtx, allCtxProvs, input.UserMessage)
	}()
	go func() {
		defer wg.Done()
		inlineSOP = buildInlineMatchedSOPBlock(prepCtx, skillSrc, input.UserMessage)
	}()
	go func() {
		defer wg.Done()
		if e.wsAPIToolsProvider != nil && input.WorkspaceID != uuid.Nil {
			loadedTools, wErr := e.wsAPIToolsProvider(prepCtx, input.WorkspaceID)
			if wErr != nil {
				slog.WarnContext(prepCtx, "load workspace api tools failed",
					"workspace_id", input.WorkspaceID.String(), "error", wErr)
				return
			}
			wsAPITools = loadedTools
		}
	}()
	wg.Wait()

	if histErr != nil {
		telemetry.FinishChildObservation(prepSpan, "", histErr)
		return preparedExecutionInputs{}, histErr
	}
	if ctxProvErr != nil {
		telemetry.FinishChildObservation(prepSpan, "", ctxProvErr)
		return preparedExecutionInputs{}, ctxProvErr
	}

	if inlineSOP != "" {
		contextBlocks = append(contextBlocks, inlineSOP)
	}
	extraKB := strings.TrimSpace(input.ExtraKBContext)
	if extraKB == "" {
		extraKB = strings.TrimSpace(e.replayExtraKBContext)
	}
	if extraKB != "" {
		contextBlocks = append(contextBlocks, "[Candidate Official Knowledge Base Context]\n"+extraKB)
	}

	telemetry.FinishChildObservation(prepSpan, fmt.Sprintf("history=%d ctx_blocks=%d inline_sop=%v ws_tools=%d",
		len(historyContents), len(contextBlocks), inlineSOP != "", len(wsAPITools)), nil)

	return preparedExecutionInputs{
		historyContents: historyContents,
		contextBlocks:   contextBlocks,
		skillSrc:        skillSrc,
		wsAPITools:      wsAPITools,
	}, nil
}
