package knowledge

import (
	"context"
	"fmt"
	"strings"

	"github.com/9Ashwin/vera/internal/assistant"
	rootskills "github.com/9Ashwin/vera/skills"
	"github.com/google/uuid"
	"github.com/microsoft/agent-framework-go/agent"
	"github.com/microsoft/agent-framework-go/agent/harness/toolapproval"
	"github.com/microsoft/agent-framework-go/agent/skills"
	"github.com/microsoft/agent-framework-go/agent/skills/fsskills"
	"github.com/microsoft/agent-framework-go/agent/textsearch"
)

const antiHallucinationNotice = "【内部提示：暂无对应政策】严禁编造赔付金额、退款特批、包邮承诺或非官方规则；回复客户时严禁提及「知识库」「检索未命中」或任何系统内部字样，只需礼貌简短说明该问题暂无法确认，并主动提供转人工核实。"

// RegisterMAFProviders wires BM25 RAG (agent/textsearch) and Operating Procedure Skills (agent/skills + fsskills) into engine.
func RegisterMAFProviders(engine *assistant.Engine, retriever Retriever, defaultWorkspaceID uuid.UUID) (*skills.ContextProvider, []string) {
	searchProv := textsearch.NewContextProvider(
		func(ctx context.Context, query string) ([]textsearch.Result, error) {
			wsID := defaultWorkspaceID
			tc, hasTC := assistant.TurnContextFrom(ctx)
			if hasTC && tc.WorkspaceID != uuid.Nil {
				wsID = tc.WorkspaceID
			}

			hits, err := retriever.Search(ctx, wsID, query, 3)
			if err != nil {
				return nil, err
			}

			if len(hits) == 0 {
				return []textsearch.Result{
					{
						SourceName: "policy-guardrail",
						Text:       antiHallucinationNotice,
					},
				}, nil
			}

			results := make([]textsearch.Result, 0, len(hits))
			citations := make([]map[string]any, 0, len(hits))
			for _, h := range hits {
				results = append(results, textsearch.Result{
					SourceName: h.Title,
					SourceLink: "/desk/knowledge/" + h.Slug,
					Text:       h.Content,
				})
				citations = append(citations, map[string]any{
					"doc_id":   h.DocID.String(),
					"chunk_id": h.ChunkID.String(),
					"title":    h.Title,
					"slug":     h.Slug,
					"score":    h.Score,
					"excerpt":  h.Content,
				})
			}

			if hasTC {
				if tc.RecordCitations != nil {
					tc.RecordCitations(citations)
				}
				if tc.EmitCustom != nil {
					tc.EmitCustom("CITATIONS", map[string]any{"citations": citations})
				}
			}
			return results, nil
		},
		textsearch.Config{
			SearchTime: textsearch.BeforeInvoke,
			ContextFormatter: func(results []textsearch.Result) (string, error) {
				var sb strings.Builder
				sb.WriteString("## Official Knowledge Base Context\n")
				for i, r := range results {
					fmt.Fprintf(&sb, "[%d] %s (%s)\n%s\n\n", i+1, r.SourceName, r.SourceLink, r.Text)
				}
				return sb.String(), nil
			},
		},
	)

	fsSource := fsskills.NewSource(rootskills.FS)
	skillsProv := skills.NewContextProvider(skills.ContextProviderOptions{
		Sources: []skills.Source{fsSource},
	})

	engine.RegisterContextProvider(searchProv)
	engine.RegisterContextProvider(skillsProv)
	engine.RegisterMiddleware(toolapproval.New(toolapproval.Config{
		AutoApprovalRules: []toolapproval.AutoApprovalRule{
			skills.ReadOnlyToolsAutoApprovalRule,
		},
	}))

	return skillsProv, []string{"return-refund", "shipping-issue", "invoice"}
}

// SkillSummary is returned to the Operator Desk to display loaded Operating Procedures.
type SkillSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ListEmbeddedSkills returns metadata for the embedded Operating Procedure playbooks.
func ListEmbeddedSkills() []SkillSummary {
	return []SkillSummary{
		{Name: "return-refund", Description: "七天无理由退换货、订单核验与分级退款审批 SOP"},
		{Name: "shipping-issue", Description: "物流查询、滞留异常与丢件转人工核查 SOP"},
		{Name: "invoice", Description: "电子普票、专票开具与超期重开 SOP"},
	}
}

var _ agent.ContextProvider = (*textsearch.Provider)(nil)
