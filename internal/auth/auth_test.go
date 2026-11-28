package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func signTestOperatorJWT(t *testing.T, secret string, claims operatorClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign operator jwt: %v", err)
	}
	return signed
}

func signTestVisitorJWT(t *testing.T, secret string, claims visitorClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign visitor jwt: %v", err)
	}
	return signed
}

func TestParseOperatorToken(t *testing.T) {
	svc := NewService(nil, "op-secret-123", "vis-secret-456")
	wsID := uuid.New()
	opID := uuid.New()
	now := time.Now()

	valid := signTestOperatorJWT(t, "op-secret-123", operatorClaims{
		WorkspaceID: wsID.String(),
		Email:       "admin@vera.local",
		Name:        "Admin",
		Role:        string(RoleAdmin),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
			Issuer:    "vera",
		},
	})

	p, err := svc.ParseOperatorToken(valid)
	if err != nil {
		t.Fatalf("ParseOperatorToken valid: %v", err)
	}
	if p.Kind != PrincipalOperator || p.WorkspaceID != wsID || p.SubjectID != opID || p.Role != RoleAdmin || p.Email != "admin@vera.local" {
		t.Fatalf("unexpected principal: %+v", p)
	}

	expired := signTestOperatorJWT(t, "op-secret-123", operatorClaims{
		WorkspaceID: wsID.String(),
		Role:        string(RoleOperator),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(-time.Minute)),
		},
	})
	if _, err := svc.ParseOperatorToken(expired); err == nil {
		t.Fatalf("expected error for expired operator token")
	}

	wrongSecret := signTestOperatorJWT(t, "other-secret", operatorClaims{
		WorkspaceID: wsID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	if _, err := svc.ParseOperatorToken(wrongSecret); err == nil {
		t.Fatalf("expected error for tampered/wrong-secret token")
	}

	badWorkspace := signTestOperatorJWT(t, "op-secret-123", operatorClaims{
		WorkspaceID: "not-a-uuid",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	if _, err := svc.ParseOperatorToken(badWorkspace); err == nil {
		t.Fatalf("expected error for malformed workspace claim")
	}

	badSubject := signTestOperatorJWT(t, "op-secret-123", operatorClaims{
		WorkspaceID: wsID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "not-a-uuid",
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	if _, err := svc.ParseOperatorToken(badSubject); err == nil {
		t.Fatalf("expected error for malformed subject claim")
	}

	// Visitor token signed with visitor secret must never authenticate as operator.
	visTok := signTestVisitorJWT(t, "vis-secret-456", visitorClaims{
		WorkspaceID: wsID.String(),
		ExternalID:  "buyer-alice",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   uuid.NewString(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	if _, err := svc.ParseOperatorToken(visTok); err == nil {
		t.Fatalf("visitor token must be rejected by ParseOperatorToken")
	}
}

func TestParseVisitorToken(t *testing.T) {
	svc := NewService(nil, "op-secret-123", "vis-secret-456")
	wsID := uuid.New()
	visID := uuid.New()
	now := time.Now()

	valid := signTestVisitorJWT(t, "vis-secret-456", visitorClaims{
		WorkspaceID: wsID.String(),
		ExternalID:  "buyer-alice",
		Name:        "Alice Lin",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   visID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
			Issuer:    "vera-visitor",
		},
	})

	p, err := svc.ParseVisitorToken(valid)
	if err != nil {
		t.Fatalf("ParseVisitorToken valid: %v", err)
	}
	if p.Kind != PrincipalVisitor || p.WorkspaceID != wsID || p.SubjectID != visID || p.ExternalID != "buyer-alice" || p.Name != "Alice Lin" {
		t.Fatalf("unexpected visitor principal: %+v", p)
	}

	opTok := signTestOperatorJWT(t, "op-secret-123", operatorClaims{
		WorkspaceID: wsID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   visID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	if _, err := svc.ParseVisitorToken(opTok); err == nil {
		t.Fatalf("operator token must be rejected by ParseVisitorToken")
	}
}

func TestDeskAndVisitorMiddlewareAndRBAC(t *testing.T) {
	svc := NewService(nil, "op-secret", "vis-secret")
	wsID := uuid.New()
	opID := uuid.New()
	visID := uuid.New()
	now := time.Now()

	viewerTok := signTestOperatorJWT(t, "op-secret", operatorClaims{
		WorkspaceID: wsID.String(),
		Email:       "viewer@vera.local",
		Role:        string(RoleViewer),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	adminTok := signTestOperatorJWT(t, "op-secret", operatorClaims{
		WorkspaceID: wsID.String(),
		Email:       "admin@vera.local",
		Role:        string(RoleAdmin),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   opID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	visTok := signTestVisitorJWT(t, "vis-secret", visitorClaims{
		WorkspaceID: wsID.String(),
		ExternalID:  "buyer-alice",
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   visID.String(),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := PrincipalFromContext(r.Context())
		if !ok {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Subject", p.SubjectID.String())
		w.WriteHeader(http.StatusOK)
	})

	deskChain := svc.AuthenticateDesk(RequireRoles(RoleAdmin, RoleOperator)(okHandler))

	// Missing credentials -> 401.
	rec := httptest.NewRecorder()
	deskChain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/desk/conversations", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing credentials: got %d, want 401", rec.Code)
	}

	// Viewer -> 403 Forbidden.
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/desk/approvals/1/decide", nil)
	req.Header.Set("Authorization", "Bearer "+viewerTok)
	deskChain.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer role: got %d, want 403", rec.Code)
	}

	// Admin Bearer -> 200.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/desk/approvals/1/decide", nil)
	req.Header.Set("Authorization", "Bearer "+adminTok)
	deskChain.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Subject") != opID.String() {
		t.Fatalf("admin bearer: got %d subject=%q", rec.Code, rec.Header().Get("X-Subject"))
	}

	// Query ?token= allowed on GET (SSE) but rejected on POST.
	rec = httptest.NewRecorder()
	deskChain.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/desk/stream?token="+adminTok, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ?token= SSE: got %d, want 200", rec.Code)
	}
	rec = httptest.NewRecorder()
	deskChain.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/desk/approvals/1/decide?token="+adminTok, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST ?token= must be rejected: got %d, want 401", rec.Code)
	}

	// Visitor middleware: X-Visitor-Token, Bearer, and GET ?token=.
	visChain := svc.AuthenticateVisitor(okHandler)
	for _, tc := range []struct {
		name   string
		method string
		target string
		hdr    string
		val    string
		want   int
	}{
		{"header X-Visitor-Token", http.MethodPost, "/api/v1/visitor/chat", "X-Visitor-Token", visTok, http.StatusOK},
		{"header Bearer", http.MethodPost, "/api/v1/visitor/chat", "Authorization", "Bearer " + visTok, http.StatusOK},
		{"GET query token", http.MethodGet, "/api/v1/visitor/stream?token=" + visTok, "", "", http.StatusOK},
		{"POST query token rejected", http.MethodPost, "/api/v1/visitor/chat?token=" + visTok, "", "", http.StatusUnauthorized},
		{"missing visitor token", http.MethodGet, "/api/v1/visitor/stream", "", "", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.hdr != "" {
				r.Header.Set(tc.hdr, tc.val)
			}
			w := httptest.NewRecorder()
			visChain.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status=%d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestHelpersAndNilSafeRateLimiter(t *testing.T) {
	// RateLimitPublic must pass through safely when Redis is nil.
	called := false
	mw := RateLimitPublic(nil, "public", 10, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if !called || rec.Code != http.StatusOK {
		t.Fatalf("nil redis rate limiter failed: called=%v status=%d", called, rec.Code)
	}

	// clientIP extracts first X-Forwarded-For entry or RemoteAddr host.
	r1 := httptest.NewRequest(http.MethodGet, "/", nil)
	r1.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.1")
	r1.RemoteAddr = "127.0.0.1:54321"
	if got := clientIP(r1); got != "203.0.113.10" {
		t.Fatalf("clientIP XFF = %q, want 203.0.113.10", got)
	}
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "198.51.100.7:44321"
	if got := clientIP(r2); got != "198.51.100.7" {
		t.Fatalf("clientIP RemoteAddr = %q, want 198.51.100.7", got)
	}

	h1 := hashToken("vera_secret_token")
	h2 := hashToken("vera_secret_token")
	if h1 != h2 || len(h1) != 64 {
		t.Fatalf("unexpected hashToken output: len=%d", len(h1))
	}
	if h1 == hashToken("vera_other_token") {
		t.Fatalf("hashToken collision on distinct inputs")
	}
}

func TestRoleHierarchyAndRequireMinRole(t *testing.T) {
	if !RoleOwner.HasAtLeast(RoleOwner) || !RoleOwner.HasAtLeast(RoleAdmin) || !RoleOwner.HasAtLeast(RoleViewer) {
		t.Fatalf("owner must satisfy all minimum role tiers")
	}
	if RoleAdmin.HasAtLeast(RoleOwner) || !RoleAdmin.HasAtLeast(RoleAdmin) || !RoleAdmin.HasAtLeast(RoleOperator) {
		t.Fatalf("unexpected admin tier comparisons")
	}
	if !RoleOwner.CanManage(RoleAdmin) || !RoleOwner.CanManage(RoleOwner) {
		t.Fatalf("owner must be able to manage admin and owner")
	}
	if RoleAdmin.CanManage(RoleOwner) || RoleAdmin.CanManage(RoleAdmin) || !RoleAdmin.CanManage(RoleOperator) || !RoleAdmin.CanManage(RoleViewer) {
		t.Fatalf("admin must manage operator/viewer only")
	}
	if RoleOperator.CanManage(RoleViewer) || Role("unknown").IsValid() {
		t.Fatalf("operator cannot manage members and unknown role must be invalid")
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	adminGate := RequireMinRole(RoleAdmin)(okHandler)

	for _, tc := range []struct {
		role Role
		want int
	}{
		{RoleOwner, http.StatusOK},
		{RoleAdmin, http.StatusOK},
		{RoleOperator, http.StatusForbidden},
		{RoleViewer, http.StatusForbidden},
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/desk/members", nil)
		req = req.WithContext(WithPrincipal(req.Context(), Principal{Kind: PrincipalOperator, Role: tc.role}))
		adminGate.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("RequireMinRole(admin) for %s: got %d, want %d", tc.role, rec.Code, tc.want)
		}
	}
}
