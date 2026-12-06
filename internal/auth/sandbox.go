package auth

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

// CreateIsolatedSandbox provisions a brand-new, completely isolated demo workspace and ephemeral admin operator
// with a hard TTL and active sandbox capacity limit so public deployments cannot be abused.
func (s *Service) CreateIsolatedSandbox(ctx context.Context, locale string, ttlHours, maxActive int) (TokenPair, uuid.UUID, string, error) {
	if maxActive > 0 {
		activeCount, err := s.queries.CountActiveSandboxes(ctx)
		if err == nil && int(activeCount) >= maxActive {
			return TokenPair{}, uuid.Nil, "", apperror.TooManyRequests("sandbox_capacity_reached", "active demo sandboxes reached capacity; please try again later")
		}
	}
	if ttlHours <= 0 {
		ttlHours = 24
	}

	tag := uuid.NewString()[:6]
	slug := "sandbox-" + tag
	isEN := strings.EqualFold(strings.TrimSpace(locale), "en")
	name := "Vera 体验空间 #" + tag
	opName := "体验管理员 #" + tag
	if isEN {
		name = "Vera Sandbox #" + tag
		opName = "Sandbox Admin #" + tag
	}

	expiresAt := time.Now().Add(time.Duration(ttlHours) * time.Hour)
	ws, err := s.queries.CreateSandboxWorkspace(ctx, sqlc.CreateSandboxWorkspaceParams{
		Slug:      slug,
		Name:      name,
		ExpiresAt: pgtype.Timestamptz{Time: expiresAt, Valid: true},
	})
	if err != nil {
		return TokenPair{}, uuid.Nil, "", apperror.Internal("create sandbox workspace", err)
	}
	wsID := uuid.UUID(ws.ID.Bytes)

	hash, err := bcrypt.GenerateFromPassword([]byte(uuid.NewString()), bcrypt.MinCost)
	if err != nil {
		return TokenPair{}, uuid.Nil, "", apperror.Internal("hash sandbox password", err)
	}

	op, err := s.queries.UpsertOperator(ctx, sqlc.UpsertOperatorParams{
		WorkspaceID:  ws.ID,
		Email:        "demo-" + tag + "@sandbox.vera.local",
		Name:         opName,
		Role:         string(RoleAdmin),
		PasswordHash: string(hash),
	})
	if err != nil {
		return TokenPair{}, uuid.Nil, "", apperror.Internal("create sandbox operator", err)
	}
	_ = s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
		OperatorID:  op.ID,
		WorkspaceID: ws.ID,
		Role:        string(RoleAdmin),
	})

	pair, err := s.issueOperatorTokensForWorkspace(ctx, op, wsID, RoleAdmin)
	if err != nil {
		return TokenPair{}, uuid.Nil, "", err
	}
	return pair, wsID, slug, nil
}

// CleanupExpiredSandboxes deletes expired isolated sandbox workspaces (cascading all child rows).
func (s *Service) CleanupExpiredSandboxes(ctx context.Context) (int64, error) {
	if s.queries == nil {
		return 0, nil
	}
	return s.queries.DeleteExpiredSandboxes(ctx)
}

// CheckSandboxAIQuota enforces a turn cap on ephemeral sandbox workspaces so public demos cannot drain LLM credits.
func (s *Service) CheckSandboxAIQuota(ctx context.Context, workspaceID uuid.UUID, maxTurns int) error {
	if s.queries == nil || maxTurns <= 0 {
		return nil
	}
	ws, err := s.queries.GetWorkspaceGovernance(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil || !ws.IsSandbox {
		return nil
	}
	if ws.ExpiresAt.Valid && time.Now().After(ws.ExpiresAt.Time) {
		return apperror.Forbidden("sandbox_expired", "this demo sandbox has expired; please create a new one or sign in to a full workspace")
	}
	runs, err := s.queries.CountAgentRunsByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err == nil && int(runs) >= maxTurns {
		return apperror.TooManyRequests("sandbox_quota_exceeded", fmt.Sprintf("demo sandbox AI turn limit (%d) reached; sign in to a workspace for unlimited access", maxTurns))
	}
	return nil
}

// IsSandboxWorkspace reports whether workspaceID is an ephemeral demo sandbox.
func (s *Service) IsSandboxWorkspace(ctx context.Context, workspaceID uuid.UUID) bool {
	if s.queries == nil {
		return false
	}
	ws, err := s.queries.GetWorkspaceGovernance(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	return err == nil && ws.IsSandbox
}
