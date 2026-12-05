package auth

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/9Ashwin/vera/internal/telemetry"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"
)

const (
	DefaultWorkspaceSlug = "default"
	DefaultAdminEmail    = "admin@vera.local"
	DefaultAdminPassword = "vera-admin-123"
	DefaultOperatorEmail = "operator@vera.local"
	DefaultViewerEmail   = "viewer@vera.local"

	accessTokenTTL  = 30 * time.Minute
	refreshTokenTTL = 7 * 24 * time.Hour
	visitorTokenTTL = 24 * time.Hour
)

// DemoBuyer describes a seeded demo Visitor profile.
type DemoBuyer struct {
	ExternalID  string `json:"external_id"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
}

// SeededDemoBuyers are pre-created in the default workspace for end-to-end testing and demos.
var SeededDemoBuyers = []DemoBuyer{
	{ExternalID: "buyer-alice", DisplayName: "林晓雨 (VIP买家)", Description: "名下有 4 笔订单：ORD-50001 (¥498 拆单 2 包裹 + 券/余额复合支付)、ORD-10086 (¥199 可自确认退款/开票)、ORD-10087 (¥1299 需坐席审批)、ORD-30001 (¥289 已签收 12 天超 7 天无理由期)"},
	{ExternalID: "buyer-bob", DisplayName: "陈志明 (普通买家)", Description: "名下有 2 笔订单：ORD-20001 (¥359 机械键盘在途滞留待查)、ORD-50002 (¥399 已付款但仓库履约回执超时待核验)"},
	{ExternalID: "buyer-chen", DisplayName: "周敏 (新客)", Description: "名下有 1 笔订单：ORD-40001 (¥399 限定香薰礼盒已签收 1 天)"},
}

// Service manages workspace seeding, operator/visitor/API-key auth, members, invitations, and audit logging.
type Service struct {
	queries            *sqlc.Queries
	jwtSecret          []byte
	visitorTokenSecret []byte
	ssoStore           *SSOTicketStore
	defaultWorkspaceID uuid.UUID
	globalWorkspaceID  uuid.UUID
	bootstrapEmail     string
	bootstrapPassword  string
}

// SetBootstrapAdmin configures the initial workspace owner email and password seeded on first boot.
func (s *Service) SetBootstrapAdmin(email, password string) {
	if e := strings.TrimSpace(email); e != "" {
		s.bootstrapEmail = e
	}
	if password != "" {
		s.bootstrapPassword = password
	}
}

// GlobalWorkspaceSlug is the seeded English flagship store for multi-store & bilingual showcase.
const GlobalWorkspaceSlug = "global-flagship"

// GlobalWorkspaceID returns the seeded English Global Flagship Store workspace ID.
func (s *Service) GlobalWorkspaceID() uuid.UUID {
	return s.globalWorkspaceID
}

func NewService(queries *sqlc.Queries, jwtSecret, visitorTokenSecret string) *Service {
	return &Service{
		queries:            queries,
		jwtSecret:          []byte(jwtSecret),
		visitorTokenSecret: []byte(visitorTokenSecret),
	}
}

// DefaultWorkspaceID returns the seeded default workspace UUID.
func (s *Service) DefaultWorkspaceID() uuid.UUID {
	return s.defaultWorkspaceID
}

// SeedDefaultWorkspace idempotently creates the default workspace, operators, and demo visitors.
func (s *Service) SeedDefaultWorkspace(ctx context.Context) error {
	ws, err := s.queries.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
		Slug: DefaultWorkspaceSlug,
		Name: "Vera Default Storefront",
	})
	if err != nil {
		return fmt.Errorf("upsert default workspace: %w", err)
	}
	s.defaultWorkspaceID = ws.ID.Bytes

	adminEmail := cmp.Or(s.bootstrapEmail, DefaultAdminEmail)
	adminPassword := cmp.Or(s.bootstrapPassword, DefaultAdminPassword)
	adminHash, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash default admin password: %w", err)
	}

	seedOps := []struct {
		email string
		name  string
		role  Role
	}{
		{adminEmail, "Workspace Owner", RoleOwner},
		{DefaultOperatorEmail, "Support Operator", RoleOperator},
		{DefaultViewerEmail, "Audit Viewer", RoleViewer},
	}
	for _, op := range seedOps {
		row, err := s.queries.UpsertOperator(ctx, sqlc.UpsertOperatorParams{
			WorkspaceID:  ws.ID,
			Email:        op.email,
			Name:         op.name,
			Role:         string(op.role),
			PasswordHash: string(adminHash),
		})
		if err != nil {
			return fmt.Errorf("seed operator %s: %w", op.email, err)
		}
		_ = s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
			OperatorID:  row.ID,
			WorkspaceID: ws.ID,
			Role:        string(op.role),
		})
	}

	for _, buyer := range SeededDemoBuyers {
		meta, _ := json.Marshal(map[string]string{"description": buyer.Description})
		if _, err := s.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
			WorkspaceID: ws.ID,
			ExternalID:  buyer.ExternalID,
			DisplayName: buyer.DisplayName,
			Metadata:    meta,
		}); err != nil {
			return fmt.Errorf("seed demo visitor %s: %w", buyer.ExternalID, err)
		}
	}

	// Seed 2nd flagship store (English Global Store) for multi-store & bilingual experience.
	globalWS, err := s.queries.UpsertWorkspace(ctx, sqlc.UpsertWorkspaceParams{
		Slug: GlobalWorkspaceSlug,
		Name: "Vera Global Store",
	})
	if err == nil {
		s.globalWorkspaceID = globalWS.ID.Bytes
		for _, op := range seedOps {
			if row, qErr := s.queries.GetOperatorByEmail(ctx, sqlc.GetOperatorByEmailParams{
				WorkspaceID: ws.ID,
				Email:       op.email,
			}); qErr == nil {
				_ = s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
					OperatorID:  row.ID,
					WorkspaceID: globalWS.ID,
					Role:        string(op.role),
				})
			}
		}
		enBuyers := []struct{ ext, name, desc string }{
			{"buyer-alice", "Alice Lin (VIP)", "VIP member with delivered electronics orders"},
			{"buyer-bob", "Bob Chen", "Standard customer with an in-transit shipment"},
			{"buyer-chen", "Grace Zhou", "New customer with a collector gift-box order"},
		}
		for _, b := range enBuyers {
			meta, _ := json.Marshal(map[string]string{"description": b.desc})
			_, _ = s.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
				WorkspaceID: globalWS.ID,
				ExternalID:  b.ext,
				DisplayName: b.name,
				Metadata:    meta,
			})
		}
	}

	return nil
}

// TokenPair holds an operator access JWT and opaque refresh token.
type TokenPair struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Operator     Principal `json:"operator"`
}

type operatorClaims struct {
	WorkspaceID        string `json:"wid"`
	Email              string `json:"email"`
	Name               string `json:"name"`
	Role               string `json:"role"`
	TokenVersion       int    `json:"tv,omitzero"`
	MustChangePassword bool   `json:"mcp,omitzero"`
	jwt.RegisteredClaims
}

type visitorClaims struct {
	WorkspaceID string `json:"wid"`
	ExternalID  string `json:"ext"`
	Name        string `json:"name"`
	jwt.RegisteredClaims
}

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

// LoginOperator authenticates an operator by email/password within a workspace (or across workspaces if workspaceSlug is omitted).
func (s *Service) LoginOperator(ctx context.Context, workspaceSlug, email, password string) (TokenPair, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
	}

	var (
		op       sqlc.Operator
		targetWS uuid.UUID
		role     Role
	)

	if strings.TrimSpace(workspaceSlug) != "" {
		ws, err := s.queries.GetWorkspaceBySlug(ctx, strings.TrimSpace(workspaceSlug))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
			}
			return TokenPair{}, apperror.Internal("lookup workspace", err)
		}
		targetWS = uuid.UUID(ws.ID.Bytes)
		found, err := s.queries.GetOperatorByEmail(ctx, sqlc.GetOperatorByEmailParams{
			WorkspaceID: ws.ID,
			Email:       email,
		})
		if err != nil {
			// Also allow cross-workspace member who belongs via operator_workspaces.
			globalOp, gErr := s.queries.FindOperatorByEmailAnyWorkspace(ctx, email)
			if gErr != nil {
				return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
			}
			memRole, rErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
				OperatorID:  globalOp.ID,
				WorkspaceID: ws.ID,
			})
			if rErr != nil {
				return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
			}
			op = globalOp
			role = Role(memRole)
		} else {
			op = found
			if memRole, rErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
				OperatorID:  found.ID,
				WorkspaceID: ws.ID,
			}); rErr == nil && memRole != "" {
				role = Role(memRole)
			} else {
				role = Role(found.Role)
			}
		}
	} else {
		// Default login without specifying a workspace slug: prefer default workspace, then any active membership.
		var found sqlc.Operator
		var err error
		if defWS, wErr := s.queries.GetWorkspaceBySlug(ctx, DefaultWorkspaceSlug); wErr == nil {
			found, err = s.queries.GetOperatorByEmail(ctx, sqlc.GetOperatorByEmailParams{
				WorkspaceID: defWS.ID,
				Email:       email,
			})
			if err == nil {
				targetWS = uuid.UUID(defWS.ID.Bytes)
			}
		} else {
			err = pgx.ErrNoRows
		}
		if err != nil {
			found, err = s.queries.FindOperatorByEmailAnyWorkspace(ctx, email)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
				}
				return TokenPair{}, apperror.Internal("lookup operator", err)
			}
			targetWS = uuid.UUID(found.WorkspaceID.Bytes)
		}
		op = found
		if memRole, rErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
			OperatorID:  op.ID,
			WorkspaceID: pgtype.UUID{Bytes: targetWS, Valid: true},
		}); rErr == nil && memRole != "" {
			role = Role(memRole)
		} else {
			// Fall back to first assigned workspace if removed from home workspace.
			if wss, lErr := s.queries.ListWorkspacesForOperator(ctx, op.ID); lErr == nil && len(wss) > 0 {
				targetWS = uuid.UUID(wss[0].ID.Bytes)
				role = Role(wss[0].Role)
			} else {
				role = Role(op.Role)
			}
		}
	}

	if !op.IsActive {
		return TokenPair{}, apperror.Forbidden("operator_disabled", "operator account is disabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(op.PasswordHash), []byte(password)); err != nil {
		return TokenPair{}, apperror.Unauthorized("invalid_credentials", "invalid email or password")
	}

	pair, err := s.issueOperatorTokensForWorkspace(ctx, op, targetWS, role)
	if err != nil {
		return TokenPair{}, err
	}
	_ = s.RecordAudit(ctx, targetWS, "operator", uuid.UUID(op.ID.Bytes).String(), "operator.login", "operator", uuid.UUID(op.ID.Bytes).String(), map[string]any{"email": op.Email})
	return pair, nil
}

// RefreshOperator rotates a valid refresh token and issues a fresh access/refresh pair.
func (s *Service) RefreshOperator(ctx context.Context, rawRefresh string) (TokenPair, error) {
	if rawRefresh == "" {
		return TokenPair{}, apperror.Unauthorized("invalid_refresh_token", "refresh token is required")
	}
	hash := hashToken(rawRefresh)
	rt, err := s.queries.GetRefreshTokenByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, apperror.Unauthorized("invalid_refresh_token", "invalid refresh token")
		}
		return TokenPair{}, apperror.Internal("lookup refresh token", err)
	}
	if rt.RevokedAt.Valid || time.Now().After(rt.ExpiresAt.Time) {
		return TokenPair{}, apperror.Unauthorized("refresh_token_expired", "refresh token is revoked or expired")
	}

	op, err := s.queries.GetOperatorByID(ctx, rt.OperatorID)
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("invalid_refresh_token", "operator not found")
	}
	if !op.IsActive {
		return TokenPair{}, apperror.Forbidden("operator_disabled", "operator account is disabled")
	}

	if err := s.queries.RevokeRefreshTokenByHash(ctx, hash); err != nil {
		return TokenPair{}, apperror.Internal("revoke old refresh token", err)
	}
	return s.issueOperatorTokens(ctx, op)
}

// LogoutOperator revokes the given refresh token.
func (s *Service) LogoutOperator(ctx context.Context, rawRefresh string) error {
	if rawRefresh == "" {
		return nil
	}
	return s.queries.RevokeRefreshTokenByHash(ctx, hashToken(rawRefresh))
}

func (s *Service) issueOperatorTokens(ctx context.Context, op sqlc.Operator) (TokenPair, error) {
	return s.issueOperatorTokensForWorkspace(ctx, op, uuid.UUID(op.WorkspaceID.Bytes), Role(op.Role))
}

func (s *Service) issueOperatorTokensForWorkspace(ctx context.Context, op sqlc.Operator, wsID uuid.UUID, role Role) (TokenPair, error) {
	now := time.Now()
	exp := now.Add(accessTokenTTL)
	opID := uuid.UUID(op.ID.Bytes)
	if !role.IsValid() {
		role = Role(op.Role)
	}

	claims := operatorClaims{
		WorkspaceID:        wsID.String(),
		Email:              op.Email,
		Name:               op.Name,
		Role:               string(role),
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
		return TokenPair{}, apperror.Internal("sign access token", err)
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
			WorkspaceID:        wsID,
			SubjectID:          opID,
			Email:              op.Email,
			Name:               op.Name,
			Role:               role,
			TokenVersion:       int(op.TokenVersion),
			MustChangePassword: op.MustChangePassword,
		},
	}, nil
}

// ParseOperatorToken validates a JWT access token and returns its Principal.
func (s *Service) ParseOperatorToken(raw string) (Principal, error) {
	var claims operatorClaims
	parsed, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.jwtSecret, nil
	})
	if err != nil || !parsed.Valid {
		return Principal{}, apperror.Unauthorized("invalid_token", "invalid or expired access token")
	}
	wsID, err := uuid.Parse(claims.WorkspaceID)
	if err != nil {
		return Principal{}, apperror.Unauthorized("invalid_token", "malformed workspace claim")
	}
	subID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return Principal{}, apperror.Unauthorized("invalid_token", "malformed subject claim")
	}
	return Principal{
		Kind:               PrincipalOperator,
		WorkspaceID:        wsID,
		SubjectID:          subID,
		Email:              claims.Email,
		Name:               claims.Name,
		Role:               Role(claims.Role),
		TokenVersion:       claims.TokenVersion,
		MustChangePassword: claims.MustChangePassword,
	}, nil
}

// VisitorTokenResult holds a signed Visitor embed token and resolved Visitor principal.
type VisitorTokenResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Visitor   Principal `json:"visitor"`
}

// IssueVisitorToken upserts a visitor in the workspace and signs a short-lived Visitor Embed Token.
func (s *Service) IssueVisitorToken(ctx context.Context, workspaceSlug, externalID, displayName string) (VisitorTokenResult, error) {
	wsSlug := cmp.Or(workspaceSlug, DefaultWorkspaceSlug)
	ws, err := s.queries.GetWorkspaceBySlug(ctx, wsSlug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VisitorTokenResult{}, apperror.NotFound("workspace_not_found", "workspace not found")
		}
		return VisitorTokenResult{}, apperror.Internal("lookup workspace", err)
	}

	if externalID == "" {
		suffix, err := randomHex(8)
		if err != nil {
			return VisitorTokenResult{}, apperror.Internal("generate visitor id", err)
		}
		externalID = "anon-" + suffix
	}
	if displayName == "" {
		displayName = "访客 " + externalID
	}

	v, err := s.queries.UpsertVisitor(ctx, sqlc.UpsertVisitorParams{
		WorkspaceID: ws.ID,
		ExternalID:  externalID,
		DisplayName: displayName,
		Metadata:    []byte(`{}`),
	})
	if err != nil {
		return VisitorTokenResult{}, apperror.Internal("upsert visitor", err)
	}

	now := time.Now()
	exp := now.Add(visitorTokenTTL)
	vID := uuid.UUID(v.ID.Bytes)
	wsID := uuid.UUID(ws.ID.Bytes)

	claims := visitorClaims{
		WorkspaceID: wsID.String(),
		ExternalID:  v.ExternalID,
		Name:        v.DisplayName,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   vID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			Issuer:    "vera-visitor",
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString(s.visitorTokenSecret)
	if err != nil {
		return VisitorTokenResult{}, apperror.Internal("sign visitor token", err)
	}

	return VisitorTokenResult{
		Token:     signed,
		ExpiresAt: exp,
		Visitor: Principal{
			Kind:        PrincipalVisitor,
			WorkspaceID: wsID,
			SubjectID:   vID,
			ExternalID:  v.ExternalID,
			Name:        v.DisplayName,
		},
	}, nil
}

// ParseVisitorToken validates a Visitor Embed Token.
func (s *Service) ParseVisitorToken(raw string) (Principal, error) {
	var claims visitorClaims
	parsed, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return s.visitorTokenSecret, nil
	})
	if err != nil || !parsed.Valid {
		return Principal{}, apperror.Unauthorized("invalid_visitor_token", "invalid or expired visitor token")
	}
	wsID, err := uuid.Parse(claims.WorkspaceID)
	if err != nil {
		return Principal{}, apperror.Unauthorized("invalid_visitor_token", "malformed workspace claim")
	}
	subID, err := uuid.Parse(claims.Subject)
	if err != nil {
		return Principal{}, apperror.Unauthorized("invalid_visitor_token", "malformed subject claim")
	}
	return Principal{
		Kind:        PrincipalVisitor,
		WorkspaceID: wsID,
		SubjectID:   subID,
		ExternalID:  claims.ExternalID,
		Name:        claims.Name,
	}, nil
}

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
