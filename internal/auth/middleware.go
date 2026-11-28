package auth

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/apperror"
	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
)

// AuthenticateDesk authenticates either an Operator Bearer JWT or a Workspace X-API-Key.
func (s *Service) AuthenticateDesk(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
			p, err := s.AuthenticateAPIKey(r.Context(), apiKey)
			if err != nil {
				apperror.WriteHTTP(w, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
			return
		}

		rawBearer, ok := extractBearer(r)
		if !ok {
			// EventSource in browsers cannot set custom Authorization headers; support ?token= for SSE GETs.
			if r.Method == http.MethodGet {
				rawBearer = strings.TrimSpace(r.URL.Query().Get("token"))
			}
		}
		if rawBearer == "" {
			apperror.WriteHTTP(w, apperror.Unauthorized("missing_credentials", "authorization header or X-API-Key is required"))
			return
		}

		p, err := s.ParseOperatorToken(rawBearer)
		if err != nil {
			apperror.WriteHTTP(w, err)
			return
		}
		if s.queries != nil {
			state, stateErr := s.queries.GetOperatorSecurityState(r.Context(), pgtype.UUID{Bytes: p.SubjectID, Valid: true})
			if stateErr != nil || !state.IsActive || (p.TokenVersion > 0 && int(state.TokenVersion) != p.TokenVersion) {
				apperror.WriteHTTP(w, apperror.Unauthorized("session_revoked", "session has been revoked or account disabled"))
				return
			}
			// Always use live workspace role from operator_workspaces so role changes apply immediately.
			if liveRole, roleErr := s.queries.GetOperatorWorkspaceRole(r.Context(), sqlcGetRoleParams(p)); roleErr == nil && liveRole != "" {
				p.Role = Role(liveRole)
			}
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// AuthenticateVisitor authenticates a Visitor Embed Token from X-Visitor-Token, Bearer, or ?token=.
func (s *Service) AuthenticateVisitor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.Header.Get("X-Visitor-Token"))
		if raw == "" {
			raw, _ = extractBearer(r)
		}
		if raw == "" && r.Method == http.MethodGet {
			raw = strings.TrimSpace(r.URL.Query().Get("token"))
		}
		if raw == "" {
			apperror.WriteHTTP(w, apperror.Unauthorized("missing_visitor_token", "visitor token is required"))
			return
		}

		p, err := s.ParseVisitorToken(raw)
		if err != nil {
			apperror.WriteHTTP(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}

// RequireRoles enforces that the authenticated Principal holds one of allowedRoles.
func RequireRoles(allowedRoles ...Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFromContext(r.Context())
			if !ok {
				apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "authentication required"))
				return
			}
			if !slices.Contains(allowedRoles, p.Role) {
				apperror.WriteHTTP(w, apperror.Forbidden("insufficient_role", "role does not have permission for this action"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireMinRole enforces hierarchical RBAC (owner > admin > operator > viewer).
func RequireMinRole(min Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := PrincipalFromContext(r.Context())
			if !ok {
				apperror.WriteHTTP(w, apperror.Unauthorized("unauthenticated", "authentication required"))
				return
			}
			if !p.Role.HasAtLeast(min) {
				apperror.WriteHTTP(w, apperror.Forbidden("insufficient_role", "role does not have permission for this action"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RateLimitPublic enforces a fixed-window Redis rate limit per client IP on public endpoints.
func RateLimitPublic(rdb *redis.Client, keyPrefix string, limit int64, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rdb == nil || limit <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			ip := clientIP(r)
			key := fmt.Sprintf("rl:%s:%s", keyPrefix, ip)
			count, err := rdb.Incr(r.Context(), key).Result()
			if err == nil {
				if count == 1 {
					_ = rdb.Expire(r.Context(), key, window).Err()
				}
				if count > limit {
					apperror.WriteHTTP(w, apperror.TooManyRequests("rate_limit_exceeded", "too many requests, please try again shortly"))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func extractBearer(r *http.Request) (string, bool) {
	h := strings.TrimSpace(r.Header.Get("Authorization"))
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok {
		return "", false
	}
	return strings.TrimSpace(tok), true
}

func sqlcGetRoleParams(p Principal) sqlc.GetOperatorWorkspaceRoleParams {
	return sqlc.GetOperatorWorkspaceRoleParams{
		OperatorID:  pgtype.UUID{Bytes: p.SubjectID, Valid: true},
		WorkspaceID: pgtype.UUID{Bytes: p.WorkspaceID, Valid: true},
	}
}

func clientIP(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		ip, _, _ := strings.Cut(fwd, ",")
		return strings.TrimSpace(ip)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
