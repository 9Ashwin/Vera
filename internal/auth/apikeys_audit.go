package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreatedAPIKey returns the newly created key metadata and one-time plaintext secret.
type CreatedAPIKey struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	KeyPrefix string    `json:"key_prefix"`
	PlainKey  string    `json:"key"`
	Scopes    []string  `json:"scopes"`
	CreatedAt time.Time `json:"created_at"`
}

// CreateAPIKey mints a new workspace API key, stores only its SHA-256 hash, and writes an audit entry.
func (s *Service) CreateAPIKey(ctx context.Context, actor Principal, name string, scopes []string) (CreatedAPIKey, error) {
	if name == "" {
		return CreatedAPIKey{}, apperror.BadRequest("invalid_input", "api key name is required")
	}
	if len(scopes) == 0 {
		scopes = []string{"read", "write"}
	}
	rawSecret, err := randomHex(24)
	if err != nil {
		return CreatedAPIKey{}, apperror.Internal("generate api key", err)
	}
	plain := "rdk_" + rawSecret
	prefix := plain[:12]

	rec, err := s.queries.CreateAPIKey(ctx, sqlc.CreateAPIKeyParams{
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
		Name:        name,
		KeyPrefix:   prefix,
		KeyHash:     hashToken(plain),
		Scopes:      scopes,
		CreatedBy:   pgtype.UUID{Bytes: actor.SubjectID, Valid: true},
	})
	if err != nil {
		return CreatedAPIKey{}, apperror.Internal("create api key", err)
	}

	keyID := uuid.UUID(rec.ID.Bytes)
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "api_key.create", "api_key", keyID.String(), map[string]any{
		"name":   name,
		"prefix": prefix,
		"scopes": scopes,
	})

	return CreatedAPIKey{
		ID:        keyID,
		Name:      rec.Name,
		KeyPrefix: rec.KeyPrefix,
		PlainKey:  plain,
		Scopes:    rec.Scopes,
		CreatedAt: rec.CreatedAt.Time,
	}, nil
}

// ListAPIKeys lists non-sensitive metadata for workspace API keys.
func (s *Service) ListAPIKeys(ctx context.Context, workspaceID uuid.UUID) ([]sqlc.ListAPIKeysByWorkspaceRow, error) {
	rows, err := s.queries.ListAPIKeysByWorkspace(ctx, pgtype.UUID{Bytes: workspaceID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list api keys", err)
	}
	return rows, nil
}

// RevokeAPIKey marks an API key as revoked and records an audit entry.
func (s *Service) RevokeAPIKey(ctx context.Context, actor Principal, keyID uuid.UUID) error {
	n, err := s.queries.RevokeAPIKey(ctx, sqlc.RevokeAPIKeyParams{
		ID:          pgtype.UUID{Bytes: keyID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: actor.WorkspaceID, Valid: true},
	})
	if err != nil {
		return apperror.Internal("revoke api key", err)
	}
	if n == 0 {
		return apperror.NotFound("api_key_not_found", "api key not found or already revoked")
	}
	_ = s.RecordAudit(ctx, actor.WorkspaceID, string(actor.Kind), actor.SubjectID.String(), "api_key.revoke", "api_key", keyID.String(), nil)
	return nil
}

// AuthenticateAPIKey resolves a raw API key header into a workspace-scoped Principal.
func (s *Service) AuthenticateAPIKey(ctx context.Context, rawKey string) (Principal, error) {
	rec, err := s.queries.GetAPIKeyByHash(ctx, hashToken(rawKey))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Principal{}, apperror.Unauthorized("invalid_api_key", "invalid api key")
		}
		return Principal{}, apperror.Internal("lookup api key", err)
	}
	if rec.RevokedAt.Valid {
		return Principal{}, apperror.Unauthorized("api_key_revoked", "api key has been revoked")
	}
	_ = s.queries.TouchAPIKeyLastUsed(ctx, rec.ID)

	return Principal{
		Kind:        PrincipalAPIKey,
		WorkspaceID: uuid.UUID(rec.WorkspaceID.Bytes),
		SubjectID:   uuid.UUID(rec.ID.Bytes),
		Name:        rec.Name,
		Role:        RoleOperator,
		Scopes:      rec.Scopes,
	}, nil
}

// RecordAudit writes a structured audit event into audit_logs.
func (s *Service) RecordAudit(ctx context.Context, workspaceID uuid.UUID, actorType, actorID, action, resourceType, resourceID string, payload map[string]any) error {
	raw := []byte(`{}`)
	if payload != nil {
		if b, err := json.Marshal(payload); err == nil {
			raw = b
		}
	}
	_, err := s.queries.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
		WorkspaceID:  pgtype.UUID{Bytes: workspaceID, Valid: true},
		ActorType:    actorType,
		ActorID:      actorID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Payload:      raw,
		TraceID:      telemetry.TraceID(ctx),
	})
	if err != nil {
		slog.ErrorContext(ctx, "audit log write failed",
			"workspace_id", workspaceID,
			"actor_type", actorType,
			"actor_id", actorID,
			"action", action,
			"resource_type", resourceType,
			"resource_id", resourceID,
			"error", err,
		)
	}
	return err
}

// ListAuditLogs returns recent audit log rows for a workspace.
func (s *Service) ListAuditLogs(ctx context.Context, workspaceID uuid.UUID, limit int32) ([]sqlc.AuditLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.queries.ListAuditLogsByWorkspace(ctx, sqlc.ListAuditLogsByWorkspaceParams{
		WorkspaceID: pgtype.UUID{Bytes: workspaceID, Valid: true},
		Limit:       limit,
	})
	if err != nil {
		return nil, apperror.Internal("list audit logs", err)
	}
	return rows, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
