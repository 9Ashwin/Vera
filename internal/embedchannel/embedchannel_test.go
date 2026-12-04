package embedchannel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSessionTokensAndHMACSignatures(t *testing.T) {
	ctx := context.Background()
	store := NewSessionStore(nil)
	chID := uuid.New()
	convID := uuid.New()

	pubTok, err := GeneratePublishToken()
	if err != nil {
		t.Fatalf("GeneratePublishToken: %v", err)
	}
	if !IsPublishToken(pubTok) || IsSessionToken(pubTok) {
		t.Fatalf("unexpected token classification for %q", pubTok)
	}

	emsTok, ttlSec, err := store.IssueSessionToken(ctx, chID)
	if err != nil {
		t.Fatalf("IssueSessionToken: %v", err)
	}
	if ttlSec != int(SessionTokenTTL.Seconds()) || !IsSessionToken(emsTok) {
		t.Fatalf("unexpected session token (%q, ttl=%d)", emsTok, ttlSec)
	}

	resolvedCh, ok, err := store.ResolveSessionToken(ctx, emsTok)
	if err != nil || !ok || resolvedCh != chID {
		t.Fatalf("ResolveSessionToken failed: resolved=%s ok=%v err=%v", resolvedCh, ok, err)
	}

	// Expiry invalidates ems_ token.
	expStore := NewSessionStore(nil)
	expStore.ttl = -time.Second
	expiredTok, _, _ := expStore.IssueSessionToken(ctx, chID)
	if _, ok, _ := expStore.ResolveSessionToken(ctx, expiredTok); ok {
		t.Fatal("expected expired session token to be rejected")
	}

	// HMAC signature binds (publishToken, channelID, convID) and breaks immediately on publishToken rotation.
	sig := SignSession(pubTok, chID, convID)
	if !VerifySessionSig(pubTok, chID, convID, sig) {
		t.Fatal("expected VerifySessionSig to accept valid signature")
	}
	if VerifySessionSig(pubTok, chID, uuid.New(), sig) {
		t.Fatal("signature must not verify for another conversation")
	}
	rotatedPub, _ := GeneratePublishToken()
	if VerifySessionSig(rotatedPub, chID, convID, sig) {
		t.Fatal("rotating publish token must immediately invalidate existing HMAC session signatures")
	}
}

func TestThreeTierRateLimiter(t *testing.T) {
	ctx := context.Background()
	chID := uuid.New()
	now := time.Unix(1_700_000_000, 0)
	lim := NewRateLimiter(nil)
	lim.now = func() time.Time { return now }

	// 1. Per-IP minute limit = 2
	if ok, _ := lim.Allow(ctx, chID, "1.1.1.1", 2, 500); !ok {
		t.Fatal("req 1 should pass")
	}
	if ok, _ := lim.Allow(ctx, chID, "1.1.1.1", 2, 500); !ok {
		t.Fatal("req 2 should pass")
	}
	if ok, _ := lim.Allow(ctx, chID, "1.1.1.1", 2, 500); ok {
		t.Fatal("req 3 from same IP in same minute must be rate limited")
	}

	// 2. Global channel minute cap = max(perIP*20, 120) = 120 across rotating IPs
	// Already 2 requests counted in globalMin? Notice allowKey incremented globalMin twice on req 1 and 2, failed on req 3 BEFORE globalMin!
	for i := 0; i < 118; i++ {
		ip := fmt.Sprintf("2.2.%d.%d", i/250, i%250)
		if ok, reason := lim.Allow(ctx, chID, ip, 2, 500); !ok {
			t.Fatalf("rotating IP req %d should pass before global minute cap: %s", i, reason)
		}
	}
	if ok, _ := lim.Allow(ctx, chID, "3.3.3.3", 2, 500); ok {
		t.Fatal("121st request across rotating IPs in same minute must hit channel global minute cap")
	}

	// 3. Advance 1 minute -> minute caps reset, daily cap still enforced (perDayCap = 125, already 120 used)
	now = now.Add(65 * time.Second)
	for i := 0; i < 5; i++ {
		if ok, reason := lim.Allow(ctx, chID, fmt.Sprintf("4.4.4.%d", i), 2, 125); !ok {
			t.Fatalf("req %d after minute reset should pass before daily cap: %s", i, reason)
		}
	}
	if ok, _ := lim.Allow(ctx, chID, "5.5.5.5", 2, 125); ok {
		t.Fatal("126th request in same day must hit daily channel limit")
	}
}

func TestWebhookValidationAndSignedDispatch(t *testing.T) {
	badURLs := []string{
		"http://hooks.example.com/cb",
		"https://localhost/hook",
		"https://127.0.0.1:8443/hook",
		"https://10.0.0.5/hook",
		"https://169.254.169.254/latest/meta-data",
		"https://service.internal/webhook",
	}
	for _, u := range badURLs {
		if _, err := ValidateWebhookURL(u); err == nil {
			t.Errorf("ValidateWebhookURL(%q) should fail SSRF/HTTPS validation", u)
		}
	}
	if got, err := ValidateWebhookURL("https://hooks.example.com/vera"); err != nil || got != "https://hooks.example.com/vera" {
		t.Fatalf("expected valid https URL, got (%q, %v)", got, err)
	}

	var gotSig, gotUA string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Vera-Signature")
		gotUA = r.Header.Get("User-Agent")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	disp := NewWebhookDispatcher(srv.Client())
	secret := "whsec_test_123"
	err := disp.DispatchSync(context.Background(), srv.URL, secret, WebhookEvent{
		Type:           "handoff_created",
		ChannelID:      "ch-1",
		ConversationID: "conv-1",
		Reason:         "vip escalation",
	})
	if err != nil {
		t.Fatalf("DispatchSync failed: %v", err)
	}
	if gotUA != webhookUserAgent {
		t.Fatalf("expected User-Agent %q, got %q", webhookUserAgent, gotUA)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("signature mismatch: got %q, want %q", gotSig, wantSig)
	}
}
