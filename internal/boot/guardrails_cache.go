package boot

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/assistant"
	"github.com/9Ashwin/vera/internal/auth"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/handoff"
	"github.com/9Ashwin/vera/internal/knowledge"
	"github.com/9Ashwin/vera/internal/ledger"
	"github.com/9Ashwin/vera/internal/settings"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pgvector/pgvector-go"
)

const semanticCacheMinSimilarity = 0.94

type pgSemanticCacheStore struct {
	q        *sqlc.Queries
	embedder *knowledge.Embedder
	ttl      time.Duration
}

func (s *pgSemanticCacheStore) Lookup(
	ctx context.Context,
	workspaceID uuid.UUID,
	profileSlug string,
	kbGen int,
	query string,
) (assistant.SemanticCacheHit, bool) {
	if s == nil || s.q == nil || workspaceID == uuid.Nil {
		return assistant.SemanticCacheHit{}, false
	}
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	prof := strings.TrimSpace(profileSlug)
	qHash := assistant.HashNormalizedCacheQuery(query)

	if row, err := s.q.GetSemanticCacheByHash(ctx, sqlc.GetSemanticCacheByHashParams{
		WorkspaceID:  wsPG,
		ProfileSlug:  prof,
		KbGeneration: int32(kbGen),
		QueryHash:    qHash,
	}); err == nil && strings.TrimSpace(row.ResponseText) != "" {
		_ = s.q.TouchSemanticCacheHit(ctx, row.ID)
		return assistant.SemanticCacheHit{
			EntryID:      uuid.UUID(row.ID.Bytes).String(),
			ResponseText: row.ResponseText,
			Citations:    decodeCitationsJSON(row.Citations),
			Exact:        true,
		}, true
	}

	if s.embedder != nil {
		vec := s.embedder.Embed(ctx, assistant.NormalizeCacheQuery(query))
		if vRow, err := s.q.SearchSemanticCacheVector(ctx, sqlc.SearchSemanticCacheVectorParams{
			WorkspaceID:  wsPG,
			ProfileSlug:  prof,
			KbGeneration: int32(kbGen),
			Embedding:    vec,
		}); err == nil && vRow.Sim >= semanticCacheMinSimilarity && strings.TrimSpace(vRow.ResponseText) != "" {
			_ = s.q.TouchSemanticCacheHit(ctx, vRow.ID)
			return assistant.SemanticCacheHit{
				EntryID:      uuid.UUID(vRow.ID.Bytes).String(),
				ResponseText: vRow.ResponseText,
				Citations:    decodeCitationsJSON(vRow.Citations),
				Exact:        false,
			}, true
		}
	}
	return assistant.SemanticCacheHit{}, false
}

func (s *pgSemanticCacheStore) Store(
	ctx context.Context,
	workspaceID uuid.UUID,
	profileSlug string,
	kbGen int,
	query, response string,
	citations []map[string]any,
) error {
	if s == nil || s.q == nil || workspaceID == uuid.Nil || strings.TrimSpace(response) == "" {
		return nil
	}
	citBytes, _ := json.Marshal(citations)
	if len(citBytes) == 0 {
		citBytes = []byte("[]")
	}
	var emb pgvector.Vector
	if s.embedder != nil {
		emb = s.embedder.Embed(ctx, assistant.NormalizeCacheQuery(query))
	}
	ttl := s.ttl
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return s.q.UpsertSemanticCacheEntry(ctx, sqlc.UpsertSemanticCacheEntryParams{
		WorkspaceID:  pgtype.UUID{Bytes: workspaceID, Valid: true},
		ProfileSlug:  strings.TrimSpace(profileSlug),
		KbGeneration: int32(kbGen),
		QueryHash:    assistant.HashNormalizedCacheQuery(query),
		QueryText:    strings.TrimSpace(query),
		ResponseText: response,
		Citations:    citBytes,
		Embedding:    emb,
		ExpiresAt:    pgtype.Timestamptz{Time: time.Now().UTC().Add(ttl), Valid: true},
	})
}

func decodeCitationsJSON(raw json.RawMessage) []map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out []map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func wireRuntimeGuardsAndCache(
	engine *assistant.Engine,
	queries *sqlc.Queries,
	settingsSvc *settings.Service,
	handoffSvc *handoff.Service,
	authSvc *auth.Service,
	approvalSvc *ledger.ApprovalService,
	embedder *knowledge.Embedder,
) {
	if approvalSvc != nil && settingsSvc != nil {
		approvalSvc.SetTimeoutReader(func(ctx context.Context, workspaceID uuid.UUID) int {
			dto, err := settingsSvc.Get(ctx, workspaceID)
			if err != nil {
				return 60
			}
			return dto.ApprovalTimeoutMinutes
		})
	}

	if engine == nil {
		return
	}

	if settingsSvc != nil {
		engine.SetGuardPolicyProvider(func(ctx context.Context, workspaceID uuid.UUID) assistant.TurnGuardPolicy {
			dto, err := settingsSvc.Get(ctx, workspaceID)
			if err != nil {
				return assistant.TurnGuardPolicy{PIIMaskingEnabled: true, RefundCapCNY: 500}
			}
			rules := make([]assistant.SensitiveWordRule, 0, len(dto.SensitiveWords))
			for _, r := range dto.SensitiveWords {
				rules = append(rules, assistant.SensitiveWordRule{
					Word:   r.Word,
					Action: r.Action,
				})
			}
			capCNY := float64(dto.RefundAutoLimitCNY)
			if capCNY <= 0 {
				capCNY = 500
			}
			return assistant.TurnGuardPolicy{
				PIIMaskingEnabled:     dto.PIIMaskingEnabled,
				SensitiveWords:        rules,
				DailyTokenQuota:       dto.DailyTokenQuota,
				VisitorDailyTurnQuota: dto.VisitorDailyTurnQuota,
				SemanticCacheEnabled:  dto.SemanticCacheEnabled,
				KBGeneration:          dto.KBGeneration,
				RefundCapCNY:          capCNY,
			}
		})
	}

	if handoffSvc != nil {
		engine.SetAutoEscalator(func(ctx context.Context, in assistant.RunInput, reason, detail string) map[string]any {
			pkg, err := handoffSvc.Escalate(ctx, handoff.EscalateInput{
				WorkspaceID:       in.WorkspaceID,
				ConversationID:    in.ConversationID,
				Reason:            reason,
				Intent:            in.UserMessage,
				VerifiedEntities:  map[string]any{"buyer_external_id": in.BuyerExternalID, "detail": detail},
				ActionsTaken:      []string{"runtime_guardrail_escalation"},
				SuggestedNextStep: "系统合规与迭代门禁自动转人工跟进，请核实后回复。",
			})
			if err != nil {
				return nil
			}
			return map[string]any{
				"handoff_package_id":  uuid.UUID(pkg.ID.Bytes).String(),
				"reason":              pkg.Reason,
				"intent":              pkg.Intent,
				"suggested_next_step": pkg.SuggestedNextStep,
			}
		})
	}

	if authSvc != nil {
		engine.SetGuardAuditRecorder(authSvc.RecordAudit)
	}

	if queries != nil {
		engine.SetQuotaChecker(func(ctx context.Context, workspaceID, visitorID uuid.UUID, policy assistant.TurnGuardPolicy) (bool, string) {
			wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
			if policy.DailyTokenQuota > 0 {
				if usage, err := queries.GetWorkspaceTodayUsage(ctx, wsPG); err == nil && usage.TodayTokens >= policy.DailyTokenQuota {
					return true, "daily_token_quota_exceeded"
				}
			}
			if policy.VisitorDailyTurnQuota > 0 && visitorID != uuid.Nil {
				if cnt, err := queries.CountVisitorTodayRuns(ctx, sqlc.CountVisitorTodayRunsParams{
					WorkspaceID: wsPG,
					VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
				}); err == nil && cnt >= int64(policy.VisitorDailyTurnQuota) {
					return true, "visitor_daily_turn_quota_exceeded"
				}
			}
			return false, ""
		})

		engine.SetSemanticCache(&pgSemanticCacheStore{
			q:        queries,
			embedder: embedder,
			ttl:      24 * time.Hour,
		})
	}
}
