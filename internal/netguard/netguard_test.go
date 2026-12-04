package netguard

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateIPAndURLPolicies(t *testing.T) {
	ctx := t.Context()

	blockedIPs := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",
		"0.0.0.0",
		"224.0.0.1",
	}
	for _, raw := range blockedIPs {
		if err := ValidatePublicIP(net.ParseIP(raw)); !errors.Is(err, ErrSSRFBlocked) {
			t.Fatalf("expected ErrSSRFBlocked for %s, got %v", raw, err)
		}
	}

	if err := ValidatePublicIP(net.ParseIP("93.184.216.34")); err != nil {
		t.Fatalf("expected public IP to pass, got %v", err)
	}

	blockedPublicURLs := []string{
		"file:///etc/passwd",
		"http://localhost:8088/healthz",
		"http://127.0.0.1:5433/",
		"http://169.254.169.254/latest/meta-data/",
		"http://service.internal/admin",
		"http://printer.local/status",
	}
	for _, u := range blockedPublicURLs {
		if _, err := ValidateURL(ctx, u, PublicHTTP); err == nil {
			t.Fatalf("PublicHTTP should block %s", u)
		}
	}

	// HTTPS-only webhook policy rejects plain http and local/private targets.
	for _, u := range []string{
		"http://hooks.example.com/cb",
		"https://localhost/hook",
		"https://127.0.0.1:8443/hook",
		"https://10.0.0.5/hook",
		"https://169.254.169.254/latest/meta-data",
		"https://service.internal/webhook",
	} {
		if _, err := ValidateURL(ctx, u, PublicHTTPSNoDNS); err == nil {
			t.Fatalf("PublicHTTPSNoDNS should block %s", u)
		}
	}
	if _, err := ValidateURL(ctx, "https://hooks.example.com/vera", PublicHTTPSNoDNS); err != nil {
		t.Fatalf("PublicHTTPSNoDNS should accept public https URL without DNS: %v", err)
	}

	// WebSocket policy requires ws/wss.
	if _, err := ValidateURL(ctx, "https://ws.example.com/sock", PublicWS); !errors.Is(err, ErrInvalidScheme) {
		t.Fatalf("PublicWS should reject non-ws scheme, got %v", err)
	}
}

func TestBlockMetadataPolicyAndRedirectGuard(t *testing.T) {
	ctx := t.Context()

	// BlockMetadata(true) allows local dev/test HTTP servers while still blocking metadata/link-local.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect-meta" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	devPolicy := BlockMetadata(true)
	if _, err := ValidateURL(ctx, srv.URL, devPolicy); err != nil {
		t.Fatalf("BlockMetadata(true) should allow loopback server %s: %v", srv.URL, err)
	}
	if _, err := ValidateURL(ctx, "http://169.254.169.254/latest/meta-data/", devPolicy); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("BlockMetadata(true) must block cloud metadata URL, got %v", err)
	}
	if _, err := ValidateURL(ctx, "http://[fe80::1]/", devPolicy); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("BlockMetadata(true) must block IPv6 link-local URL, got %v", err)
	}

	client := NewHTTPClient(devPolicy, 3*time.Second)
	okResp, err := client.Get(srv.URL + "/ok")
	if err != nil {
		t.Fatalf("GET loopback under BlockMetadata(true) failed: %v", err)
	}
	_ = okResp.Body.Close()

	redirResp, err := client.Get(srv.URL + "/redirect-meta")
	if err == nil {
		_ = redirResp.Body.Close()
		t.Fatal("expected redirect to cloud metadata to be blocked")
	}

	// BlockMetadata(false) (production) blocks loopback and RFC1918 in addition to metadata.
	prodPolicy := BlockMetadata(false)
	for _, raw := range []string{srv.URL, "http://10.0.0.8:8090", "http://169.254.169.254/latest/"} {
		if _, err := ValidateURL(ctx, raw, prodPolicy); !errors.Is(err, ErrSSRFBlocked) {
			t.Fatalf("BlockMetadata(false) must block %s, got %v", raw, err)
		}
	}
}

func TestClientIPTrustedProxyResistsSpoofing(t *testing.T) {
	// Untrusted direct peer must ignore spoofed X-Forwarded-For.
	rDirect := httptest.NewRequest(http.MethodGet, "/", nil)
	rDirect.RemoteAddr = "198.51.100.7:44321"
	rDirect.Header.Set("X-Forwarded-For", "1.1.1.1, 2.2.2.2")
	if got := ClientIP(rDirect); got != "198.51.100.7" {
		t.Fatalf("untrusted peer ClientIP = %q, want 198.51.100.7", got)
	}

	// Trusted proxy walks XFF right to left and returns the first untrusted client IP.
	rTrusted := httptest.NewRequest(http.MethodGet, "/", nil)
	rTrusted.RemoteAddr = "127.0.0.1:54321"
	rTrusted.Header.Set("X-Forwarded-For", "1.1.1.1, 198.51.100.9, 10.0.0.1")
	if got := ClientIP(rTrusted); got != "198.51.100.9" {
		t.Fatalf("trusted peer ClientIP = %q, want 198.51.100.9", got)
	}

	// Normal single proxy chain.
	rSingle := httptest.NewRequest(http.MethodGet, "/", nil)
	rSingle.RemoteAddr = "127.0.0.1:54321"
	rSingle.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.1")
	if got := ClientIP(rSingle); got != "203.0.113.10" {
		t.Fatalf("single proxy ClientIP = %q, want 203.0.113.10", got)
	}
}
