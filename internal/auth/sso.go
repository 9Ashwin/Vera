package auth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"
)

const (
	ssoTicketPrefix = "vera_sso_"
	ssoTicketTTL    = 60 * time.Second
	ssoRedisPrefix  = "vera:auth:sso:"
)

type ssoTicketPayload struct {
	OperatorID  string `json:"operator_id"`
	WorkspaceID string `json:"workspace_id"`
	Role        string `json:"role"`
	ExpiresAt   int64  `json:"expires_at"`
}

// SSOTicketStore persists short-lived single-use Desk SSO tickets in Redis (with in-memory fallback).
type SSOTicketStore struct {
	rdb *redis.Client
	ttl time.Duration

	mu     sync.Mutex
	memory map[string]ssoTicketPayload
}

// NewSSOTicketStore constructs a single-use SSO ticket store backed by Redis when available.
func NewSSOTicketStore(rdb *redis.Client) *SSOTicketStore {
	return &SSOTicketStore{
		rdb:    rdb,
		ttl:    ssoTicketTTL,
		memory: make(map[string]ssoTicketPayload),
	}
}

func (s *SSOTicketStore) Save(ctx context.Context, ticketHash string, payload ssoTicketPayload) error {
	payload.ExpiresAt = time.Now().Add(s.ttl).UnixNano()
	if s.rdb != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if err := s.rdb.Set(ctx, ssoRedisPrefix+ticketHash, raw, s.ttl).Err(); err != nil {
			return err
		}
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixNano()
	for k, v := range s.memory {
		if v.ExpiresAt > 0 && now > v.ExpiresAt {
			delete(s.memory, k)
		}
	}
	s.memory[ticketHash] = payload
	return nil
}

func (s *SSOTicketStore) Consume(ctx context.Context, ticketHash string) (ssoTicketPayload, bool, error) {
	if s.rdb != nil {
		raw, err := s.rdb.GetDel(ctx, ssoRedisPrefix+ticketHash).Bytes()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				return ssoTicketPayload{}, false, nil
			}
			return ssoTicketPayload{}, false, err
		}
		var payload ssoTicketPayload
		if err := json.Unmarshal(raw, &payload); err != nil {
			return ssoTicketPayload{}, false, nil
		}
		if payload.ExpiresAt > 0 && time.Now().UnixNano() > payload.ExpiresAt {
			return ssoTicketPayload{}, false, nil
		}
		return payload, true, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	payload, ok := s.memory[ticketHash]
	if !ok {
		return ssoTicketPayload{}, false, nil
	}
	delete(s.memory, ticketHash)
	if payload.ExpiresAt > 0 && time.Now().UnixNano() > payload.ExpiresAt {
		return ssoTicketPayload{}, false, nil
	}
	return payload, true, nil
}

// SSOTicketInput describes a host system's request to mint a 60s single-use Desk login ticket.
type SSOTicketInput struct {
	WorkspaceSlug string
	WorkspaceID   uuid.UUID
	Email         string
	Name          string
	Role          Role
	TargetPath    string
	AutoProvision bool
}

// SSOTicketResult returns the single-use ticket and ready-to-embed Desk URL path.
type SSOTicketResult struct {
	Ticket      string    `json:"ticket"`
	ExpiresIn   int       `json:"expires_in"`
	ExpiresAt   time.Time `json:"expires_at"`
	WorkspaceID string    `json:"workspace_id"`
	OperatorID  string    `json:"operator_id"`
	EmbedPath   string    `json:"embed_path"`
}

// SetSSOTicketStore attaches a single-use SSO ticket store to the auth service.
func (s *Service) SetSSOTicketStore(store *SSOTicketStore) {
	s.ssoStore = store
}

// IssueSSOTicket mints a 60-second single-use ticket for embedding Vera Desk into a trusted host portal.
func (s *Service) IssueSSOTicket(ctx context.Context, in SSOTicketInput) (SSOTicketResult, error) {
	if s.ssoStore == nil {
		return SSOTicketResult{}, apperror.Internal("sso ticket store not configured", errors.New("nil store"))
	}
	email := strings.TrimSpace(strings.ToLower(in.Email))
	if email == "" {
		return SSOTicketResult{}, apperror.BadRequest("invalid_email", "operator email is required")
	}

	var (
		wsPGID pgtype.UUID
		wsSlug string
		err    error
	)
	if in.WorkspaceID != uuid.Nil {
		var row sqlc.GetWorkspaceByIDRow
		row, err = s.queries.GetWorkspaceByID(ctx, pgtype.UUID{Bytes: in.WorkspaceID, Valid: true})
		wsPGID = row.ID
		wsSlug = row.Slug
	} else {
		slug := cmp.Or(strings.TrimSpace(in.WorkspaceSlug), DefaultWorkspaceSlug)
		var row sqlc.Workspace
		row, err = s.queries.GetWorkspaceBySlug(ctx, slug)
		wsPGID = row.ID
		wsSlug = row.Slug
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SSOTicketResult{}, apperror.NotFound("workspace_not_found", "workspace not found")
		}
		return SSOTicketResult{}, apperror.Internal("lookup workspace", err)
	}
	wsID := uuid.UUID(wsPGID.Bytes)
	if in.WorkspaceID != uuid.Nil && strings.TrimSpace(in.WorkspaceSlug) != "" && !strings.EqualFold(wsSlug, strings.TrimSpace(in.WorkspaceSlug)) {
		return SSOTicketResult{}, apperror.Forbidden("workspace_mismatch", "credential does not match target workspace")
	}

	requestedRole := sanitizeProvisionedRole(in.Role)
	var (
		op           sqlc.Operator
		resolvedRole Role
	)

	found, err := s.queries.GetOperatorByEmail(ctx, sqlc.GetOperatorByEmailParams{
		WorkspaceID: wsPGID,
		Email:       email,
	})
	if err == nil {
		op = found
		if memRole, rErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
			OperatorID:  op.ID,
			WorkspaceID: wsPGID,
		}); rErr == nil && memRole != "" {
			resolvedRole = Role(memRole)
		} else {
			resolvedRole = Role(op.Role)
		}
	} else if errors.Is(err, pgx.ErrNoRows) {
		globalOp, gErr := s.queries.FindOperatorByEmailAnyWorkspace(ctx, email)
		switch {
		case gErr == nil:
			op = globalOp
			memRole, mErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
				OperatorID:  op.ID,
				WorkspaceID: wsPGID,
			})
			if mErr == nil && memRole != "" {
				resolvedRole = Role(memRole)
			} else {
				if !in.AutoProvision {
					return SSOTicketResult{}, apperror.Forbidden("not_workspace_member", "operator does not belong to target workspace")
				}
				if !op.IsActive {
					return SSOTicketResult{}, apperror.Forbidden("operator_disabled", "operator account is disabled")
				}
				if addErr := s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
					OperatorID:  op.ID,
					WorkspaceID: wsPGID,
					Role:        string(requestedRole),
				}); addErr != nil {
					return SSOTicketResult{}, apperror.Internal("provision workspace membership", addErr)
				}
				resolvedRole = requestedRole
			}
		case errors.Is(gErr, pgx.ErrNoRows):
			if !in.AutoProvision {
				return SSOTicketResult{}, apperror.NotFound("operator_not_found", "operator not found in workspace")
			}
			randSecret, rErr := randomHex(24)
			if rErr != nil {
				return SSOTicketResult{}, apperror.Internal("generate random secret", rErr)
			}
			pwHash, hErr := bcrypt.GenerateFromPassword([]byte(randSecret), bcrypt.MinCost)
			if hErr != nil {
				return SSOTicketResult{}, apperror.Internal("hash provisioned operator secret", hErr)
			}
			displayName := cmp.Or(strings.TrimSpace(in.Name), emailLocalPart(email))
			created, cErr := s.queries.CreateOperatorAccount(ctx, sqlc.CreateOperatorAccountParams{
				WorkspaceID:        wsPGID,
				Email:              email,
				Name:               displayName,
				Role:               string(requestedRole),
				PasswordHash:       string(pwHash),
				MustChangePassword: false,
			})
			if cErr != nil {
				return SSOTicketResult{}, apperror.Internal("provision sso operator", cErr)
			}
			if addErr := s.queries.AddOperatorWorkspace(ctx, sqlc.AddOperatorWorkspaceParams{
				OperatorID:  created.ID,
				WorkspaceID: wsPGID,
				Role:        string(requestedRole),
			}); addErr != nil {
				return SSOTicketResult{}, apperror.Internal("provision operator membership", addErr)
			}
			op = created
			resolvedRole = requestedRole
		default:
			return SSOTicketResult{}, apperror.Internal("lookup operator", gErr)
		}
	} else {
		return SSOTicketResult{}, apperror.Internal("lookup workspace operator", err)
	}

	if !op.IsActive {
		return SSOTicketResult{}, apperror.Forbidden("operator_disabled", "operator account is disabled")
	}

	randHex, err := randomHex(32)
	if err != nil {
		return SSOTicketResult{}, apperror.Internal("generate sso ticket", err)
	}
	rawTicket := ssoTicketPrefix + randHex
	payload := ssoTicketPayload{
		OperatorID:  uuid.UUID(op.ID.Bytes).String(),
		WorkspaceID: wsID.String(),
		Role:        string(resolvedRole),
	}
	if err := s.ssoStore.Save(ctx, hashToken(rawTicket), payload); err != nil {
		return SSOTicketResult{}, apperror.Internal("save sso ticket", err)
	}

	opID := uuid.UUID(op.ID.Bytes)
	_ = s.RecordAudit(ctx, wsID, "system", "sso", "auth.sso_ticket_issued", "operator", opID.String(), map[string]any{
		"email":          op.Email,
		"auto_provision": in.AutoProvision,
	})

	targetPath := normalizeDeskEmbedTarget(in.TargetPath)
	sep := "?"
	if strings.Contains(targetPath, "?") {
		sep = "&"
	}
	embedPath := fmt.Sprintf("%s%sembed=1&ticket=%s", targetPath, sep, url.QueryEscape(rawTicket))

	return SSOTicketResult{
		Ticket:      rawTicket,
		ExpiresIn:   int(ssoTicketTTL.Seconds()),
		ExpiresAt:   time.Now().Add(ssoTicketTTL),
		WorkspaceID: wsID.String(),
		OperatorID:  opID.String(),
		EmbedPath:   embedPath,
	}, nil
}

// ExchangeSSOTicket atomically redeems a single-use SSO ticket for a standard Operator TokenPair.
func (s *Service) ExchangeSSOTicket(ctx context.Context, rawTicket string) (TokenPair, error) {
	if s.ssoStore == nil {
		return TokenPair{}, apperror.Internal("sso ticket store not configured", errors.New("nil store"))
	}
	rawTicket = strings.TrimSpace(rawTicket)
	if !strings.HasPrefix(rawTicket, ssoTicketPrefix) {
		return TokenPair{}, apperror.Unauthorized("invalid_sso_ticket", "invalid or expired sso ticket")
	}

	payload, ok, err := s.ssoStore.Consume(ctx, hashToken(rawTicket))
	if err != nil {
		return TokenPair{}, apperror.Internal("consume sso ticket", err)
	}
	if !ok {
		return TokenPair{}, apperror.Unauthorized("invalid_sso_ticket", "invalid or expired sso ticket")
	}

	opID, err := uuid.Parse(payload.OperatorID)
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("invalid_sso_ticket", "malformed operator id in ticket")
	}
	wsID, err := uuid.Parse(payload.WorkspaceID)
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("invalid_sso_ticket", "malformed workspace id in ticket")
	}

	op, err := s.queries.GetOperatorByID(ctx, pgtype.UUID{Bytes: opID, Valid: true})
	if err != nil {
		return TokenPair{}, apperror.Unauthorized("invalid_sso_ticket", "operator not found")
	}
	if !op.IsActive {
		return TokenPair{}, apperror.Forbidden("operator_disabled", "operator account is disabled")
	}

	role := Role(payload.Role)
	if liveRole, rErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
		OperatorID:  op.ID,
		WorkspaceID: pgtype.UUID{Bytes: wsID, Valid: true},
	}); rErr == nil && liveRole != "" {
		role = Role(liveRole)
	}
	if !role.IsValid() {
		role = RoleOperator
	}

	pair, err := s.issueOperatorTokensForWorkspace(ctx, op, wsID, role)
	if err != nil {
		return TokenPair{}, err
	}
	_ = s.RecordAudit(ctx, wsID, "operator", opID.String(), "auth.sso_exchanged", "operator", opID.String(), map[string]any{
		"email": op.Email,
	})
	return pair, nil
}

// AuthenticateOperatorBearer parses a Desk Operator JWT and verifies live account status,
// token_version, and current workspace role against PostgreSQL.
func (s *Service) AuthenticateOperatorBearer(ctx context.Context, rawBearer string) (Principal, error) {
	p, err := s.ParseOperatorToken(rawBearer)
	if err != nil {
		return Principal{}, err
	}
	if s.queries != nil {
		state, stateErr := s.queries.GetOperatorSecurityState(ctx, pgtype.UUID{Bytes: p.SubjectID, Valid: true})
		if stateErr != nil || !state.IsActive || (p.TokenVersion > 0 && int(state.TokenVersion) != p.TokenVersion) {
			return Principal{}, apperror.Unauthorized("session_revoked", "session has been revoked or account disabled")
		}
		if liveRole, roleErr := s.queries.GetOperatorWorkspaceRole(ctx, sqlc.GetOperatorWorkspaceRoleParams{
			OperatorID:  pgtype.UUID{Bytes: p.SubjectID, Valid: true},
			WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
		}); roleErr == nil && liveRole != "" {
			p.Role = Role(liveRole)
		}
	}
	return p, nil
}

// sanitizeProvisionedRole enforces that auto-provisioned SSO accounts never exceed admin privilege.
func sanitizeProvisionedRole(role Role) Role {
	switch role {
	case RoleAdmin, RoleOperator, RoleViewer:
		return role
	case RoleOwner:
		return RoleAdmin
	default:
		return RoleOperator
	}
}

func normalizeDeskEmbedTarget(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/desk") {
		return "/desk"
	}
	if strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n") {
		return "/desk"
	}
	return trimmed
}

func emailLocalPart(email string) string {
	if local, _, ok := strings.Cut(email, "@"); ok && strings.TrimSpace(local) != "" {
		return strings.TrimSpace(local)
	}
	return "SSO Operator"
}
