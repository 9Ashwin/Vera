package auth

import (
	"cmp"
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// WorkspaceMembership represents a store/workspace accessible by an operator.
type WorkspaceMembership struct {
	ID        string    `json:"id"`
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

var slugSanitizeRe = regexp.MustCompile(`[^a-z0-9-]+`)

// ListOperatorWorkspaces returns all workspaces the operator belongs to.
func (s *Service) ListOperatorWorkspaces(ctx context.Context, operatorID uuid.UUID) ([]WorkspaceMembership, error) {
	rows, err := s.queries.ListWorkspacesForOperator(ctx, pgtype.UUID{Bytes: operatorID, Valid: true})
	if err != nil {
		return nil, apperror.Internal("list operator workspaces", err)
	}
	out := make([]WorkspaceMembership, 0, len(rows))
	for _, r := range rows {
		out = append(out, WorkspaceMembership{
			ID:        uuid.UUID(r.ID.Bytes).String(),
			Slug:      r.Slug,
			Name:      r.Name,
			Role:      r.Role,
			CreatedAt: r.CreatedAt.Time,
		})
	}
	return out, nil
}

// CreateWorkspace creates a new isolated store/workspace and grants the creator admin membership.
func (s *Service) CreateWorkspace(ctx context.Context, actor Principal, name, slug string) (sqlc.Workspace, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return sqlc.Workspace{}, apperror.BadRequest("invalid_input", "店铺/工作空间名称不能为空")
	}
	slug = strings.ToLower(strings.TrimSpace(slug))
	slug = slugSanitizeRe.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "store-" + uuid.NewString()[:8]
	}

	ws, err := s.queries.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
		Slug: slug,
		Name: name,
	})
	if err != nil {
		return sqlc.Workspace{}, apperror.Internal("create workspace", err)
	}
	if err := s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
		OperatorID:  pgtype.UUID{Bytes: actor.SubjectID, Valid: true},
		WorkspaceID: ws.ID,
		Role:        string(RoleOwner),
	}); err != nil {
		return sqlc.Workspace{}, apperror.Internal("link operator workspace", err)
	}
	return ws, nil
}

// SwitchWorkspace issues a fresh operator TokenPair scoped to targetWorkspaceID.
func (s *Service) SwitchWorkspace(ctx context.Context, actor Principal, targetWorkspaceID uuid.UUID) (TokenPair, error) {
	role, err := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
		OperatorID:  pgtype.UUID{Bytes: actor.SubjectID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: targetWorkspaceID, Valid: true},
	})
	if err != nil {
		return TokenPair{}, apperror.Forbidden("workspace_forbidden", "您无权访问该工作空间")
	}

	op, err := s.queries.GetOperatorByID(ctx, pgtype.UUID{Bytes: actor.SubjectID, Valid: true})
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("operator_not_found", "账号状态异常")
	}
	if !op.IsActive {
		return TokenPair{}, apperror.Forbidden("operator_disabled", "账号已停用")
	}

	now := time.Now()
	exp := now.Add(accessTokenTTL)
	opID := uuid.UUID(op.ID.Bytes)

	claims := operatorClaims{
		WorkspaceID:        targetWorkspaceID.String(),
		Email:              op.Email,
		Name:               op.Name,
		Role:               cmp.Or(role, op.Role),
		TokenVersion:       int(op.TokenVersion),
		MustChangePassword: op.MustChangePassword,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			Issuer:    "vera",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return TokenPair{}, apperror.Internal("sign switched token", err)
	}
	rawRefresh, err := randomHex(32)
	if err != nil {
		return TokenPair{}, apperror.Internal("generate refresh token", err)
	}
	if _, err := s.queries.CreateRefreshToken(ctx, sqlc.CreateRefreshTokenParams{
		OperatorID: op.ID,
		TokenHash:  hashToken(rawRefresh),
		ExpiresAt:  pgtype.Timestamptz{Time: now.Add(refreshTokenTTL), Valid: true},
	}); err != nil {
		return TokenPair{}, apperror.Internal("persist refresh token", err)
	}

	return TokenPair{
		AccessToken:  signed,
		RefreshToken: rawRefresh,
		ExpiresAt:    exp,
		Operator: Principal{
			Kind:               PrincipalOperator,
			WorkspaceID:        targetWorkspaceID,
			SubjectID:          opID,
			Email:              op.Email,
			Name:               op.Name,
			Role:               Role(cmp.Or(role, op.Role)),
			TokenVersion:       int(op.TokenVersion),
			MustChangePassword: op.MustChangePassword,
		},
	}, nil
}
