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
)

type preparedExecutionInputs struct {
	contextBlocks    []string
	skillSrc         skill.Source
	wsAPITools       []tool.Tool
	mcpToolsets      []tool.Toolset
	pendingApprovals []PendingApprovalFact
	archivedIndex    string
	cleanup          func()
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
	// Apply the profile boundary to replay candidates too.
	if len(input.SkillSlugs) > 0 && skillSrc != nil {
		skillSrc = adkruntime.NewFilteredSkillSource(skillSrc, input.SkillSlugs)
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
		contextBlocks    []string
		ctxProvErr       error
		wsAPITools       []tool.Tool
		mcpToolsets      []tool.Toolset
		pendingApprovals []PendingApprovalFact
		archivedIndex    string
		mcpCleanup       func()
		wg               sync.WaitGroup
	)

	wg.Go(func() {
		contextBlocks, ctxProvErr = collectContextBlocksParallel(prepCtx, allCtxProvs, input.UserMessage)
	})
	wg.Go(func() {
		if e.wsAPIToolsProvider != nil && input.WorkspaceID != uuid.Nil {
			loadedTools, wErr := e.wsAPIToolsProvider(prepCtx, input.WorkspaceID)
			if wErr != nil {
				slog.WarnContext(prepCtx, "load workspace api tools failed",
					"workspace_id", input.WorkspaceID.String(), "error", wErr)
				return
			}
			wsAPITools = loadedTools
		}
	})
	wg.Go(func() {
		if e.mcpToolsetsProvider != nil && input.WorkspaceID != uuid.Nil {
			loadedSets, cleanupFn, mErr := e.mcpToolsetsProvider(prepCtx, input.WorkspaceID)
			if mErr != nil {
				slog.WarnContext(prepCtx, "load external mcp toolsets failed",
					"workspace_id", input.WorkspaceID.String(), "error", mErr)
				return
			}
			mcpToolsets = loadedSets
			mcpCleanup = cleanupFn
		}
	})
	wg.Go(func() {
		if e.pendingApprovalsProvider != nil && input.WorkspaceID != uuid.Nil && input.ConversationID != uuid.Nil {
			if facts, pErr := e.pendingApprovalsProvider(prepCtx, input.WorkspaceID, input.ConversationID); pErr == nil {
				pendingApprovals = facts
			}
		}
		if e.convSvc != nil && input.WorkspaceID != uuid.Nil && input.ConversationID != uuid.Nil {
			if msgs, mErr := e.convSvc.ListMessages(prepCtx, input.WorkspaceID, input.ConversationID); mErr == nil {
				snap := BuildConversationCompactionSnapshot(
					msgs,
					defaultCompactionRecentKeep,
					defaultCompactionMsgThreshold,
					defaultCompactionTokenThreshold,
				)
				archivedIndex = snap.FormatInstructionBlock()
			}
		}
	})
	wg.Wait()

	if ctxProvErr != nil {
		if mcpCleanup != nil {
			mcpCleanup()
		}
		telemetry.FinishChildObservation(prepSpan, "", ctxProvErr)
		return preparedExecutionInputs{}, ctxProvErr
	}

	extraKB := strings.TrimSpace(input.ExtraKBContext)
	if extraKB == "" {
		extraKB = strings.TrimSpace(e.replayExtraKBContext)
	}
	if extraKB != "" {
		contextBlocks = append(contextBlocks, "[Candidate Official Knowledge Base Context]\n"+extraKB)
	}

	telemetry.FinishChildObservation(prepSpan, fmt.Sprintf("ctx_blocks=%d ws_tools=%d mcp_sets=%d",
		len(contextBlocks), len(wsAPITools), len(mcpToolsets)), nil)

	return preparedExecutionInputs{
		contextBlocks:    contextBlocks,
		skillSrc:         skillSrc,
		wsAPITools:       wsAPITools,
		mcpToolsets:      mcpToolsets,
		pendingApprovals: pendingApprovals,
		archivedIndex:    archivedIndex,
		cleanup:          mcpCleanup,
	}, nil
}
