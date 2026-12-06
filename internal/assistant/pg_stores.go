package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/modelcatalog"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pgvector/pgvector-go"
)

const semanticCacheMinSimilarity = 0.94

type pgSemanticCacheStore struct {
	q       *sqlc.Queries
	embedFn func(context.Context, string) pgvector.Vector
	ttl     time.Duration
}

// NewPGSemanticCacheStore returns a PostgreSQL + pgvector SemanticCacheStore.
func NewPGSemanticCacheStore(
	q *sqlc.Queries,
	embedFn func(context.Context, string) pgvector.Vector,
	ttl time.Duration,
) SemanticCacheStore {
	return &pgSemanticCacheStore{
		q:       q,
		embedFn: embedFn,
		ttl:     ttl,
	}
}

func (s *pgSemanticCacheStore) Lookup(
	ctx context.Context,
	workspaceID uuid.UUID,
	profileSlug string,
	kbGen int,
	query string,
) (SemanticCacheHit, bool) {
	if s == nil || s.q == nil || workspaceID == uuid.Nil {
		return SemanticCacheHit{}, false
	}
	wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
	prof := strings.TrimSpace(profileSlug)
	qHash := HashNormalizedCacheQuery(query)

	if row, err := s.q.GetSemanticCacheByHash(ctx, sqlc.GetSemanticCacheByHashParams{
		WorkspaceID:  wsPG,
		ProfileSlug:  prof,
		KbGeneration: int32(kbGen),
		QueryHash:    qHash,
	}); err == nil && strings.TrimSpace(row.ResponseText) != "" {
		_ = s.q.TouchSemanticCacheHit(ctx, row.ID)
		return SemanticCacheHit{
			EntryID:      uuid.UUID(row.ID.Bytes).String(),
			ResponseText: row.ResponseText,
			Citations:    decodeCitationsJSON(row.Citations),
			Exact:        true,
		}, true
	}

	if s.embedFn != nil {
		vec := s.embedFn(ctx, NormalizeCacheQuery(query))
		if vRow, err := s.q.SearchSemanticCacheVector(ctx, sqlc.SearchSemanticCacheVectorParams{
			WorkspaceID:  wsPG,
			ProfileSlug:  prof,
			KbGeneration: int32(kbGen),
			Embedding:    vec,
		}); err == nil && vRow.Sim >= semanticCacheMinSimilarity && strings.TrimSpace(vRow.ResponseText) != "" {
			_ = s.q.TouchSemanticCacheHit(ctx, vRow.ID)
			return SemanticCacheHit{
				EntryID:      uuid.UUID(vRow.ID.Bytes).String(),
				ResponseText: vRow.ResponseText,
				Citations:    decodeCitationsJSON(vRow.Citations),
				Exact:        false,
			}, true
		}
	}
	return SemanticCacheHit{}, false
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
	if s.embedFn != nil {
		emb = s.embedFn(ctx, NormalizeCacheQuery(query))
	}
	ttl := s.ttl
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return s.q.UpsertSemanticCacheEntry(ctx, sqlc.UpsertSemanticCacheEntryParams{
		WorkspaceID:  pgtype.UUID{Bytes: workspaceID, Valid: true},
		ProfileSlug:  strings.TrimSpace(profileSlug),
		KbGeneration: int32(kbGen),
		QueryHash:    HashNormalizedCacheQuery(query),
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

// NewPGQuotaChecker returns a QuotaChecker enforcing workspace daily token and visitor daily turn limits via PostgreSQL.
func NewPGQuotaChecker(q *sqlc.Queries) QuotaChecker {
	return func(ctx context.Context, workspaceID, visitorID uuid.UUID, policy TurnGuardPolicy) (bool, string) {
		wsPG := pgtype.UUID{Bytes: workspaceID, Valid: true}
		if policy.DailyTokenQuota > 0 {
			if usage, err := q.GetWorkspaceTodayUsage(ctx, wsPG); err == nil && usage.TodayTokens >= policy.DailyTokenQuota {
				return true, "daily_token_quota_exceeded"
			}
		}
		if policy.VisitorDailyTurnQuota > 0 && visitorID != uuid.Nil {
			if cnt, err := q.CountVisitorTodayRuns(ctx, sqlc.CountVisitorTodayRunsParams{
				WorkspaceID: wsPG,
				VisitorID:   pgtype.UUID{Bytes: visitorID, Valid: true},
			}); err == nil && cnt >= int64(policy.VisitorDailyTurnQuota) {
				return true, "visitor_daily_turn_quota_exceeded"
			}
		}
		return false, ""
	}
}

// NewPGRunObserver returns a RunObserver persisting agent run telemetry and cost estimates to PostgreSQL.
func NewPGRunObserver(q *sqlc.Queries) RunObserver {
	return func(obsCtx context.Context, in RunInput, out RunOutcome) {
		_, _ = q.InsertAgentRun(obsCtx, sqlc.InsertAgentRunParams{
			WorkspaceID:      pgtype.UUID{Bytes: in.WorkspaceID, Valid: true},
			ConversationID:   pgtype.UUID{Bytes: in.ConversationID, Valid: true},
			VisitorID:        pgtype.UUID{Bytes: in.VisitorID, Valid: in.VisitorID != uuid.Nil},
			ModelSlot:        string(out.ModelSlot),
			ModelName:        out.ModelName,
			PromptTokens:     int32(out.PromptTokens),
			CompletionTokens: int32(out.CompletionTokens),
			EstimatedCostUsd: modelcatalog.EstimateCostUSD(out.ModelName, out.PromptTokens, out.CompletionTokens),
			LatencyMs:        out.LatencyMs,
			TtftMs:           out.TTFTMs,
			ToolCalls:        int32(out.ToolCalls),
			Outcome:          out.Status,
			CacheHit:         out.CacheHit,
			TraceID:          telemetry.TraceID(obsCtx),
		})
	}
}
