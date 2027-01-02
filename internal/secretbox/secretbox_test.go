package secretbox

import (
	"errors"
	"strings"
	"testing"
)

func TestBoxSealOpenRoundTripAndIdempotency(t *testing.T) {
	box := New("master-secret-key-material")

	plain := "sk-live-super-secret-value-12345"
	sealed, err := box.Seal(plain)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !IsSealed(sealed) || strings.Contains(sealed, plain) {
		t.Fatalf("expected prefixed opaque ciphertext, got %q", sealed)
	}

	// Idempotent double seal
	sealedAgain, err := box.Seal(sealed)
	if err != nil {
		t.Fatalf("double Seal: %v", err)
	}
	if sealedAgain != sealed {
		t.Fatalf("expected Seal to be idempotent on already-sealed input")
	}

	opened, err := box.Open(sealed)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if opened != plain {
		t.Fatalf("Open = %q, want %q", opened, plain)
	}

	// Legacy plaintext passes through transparently
	legacy, err := box.Open("legacy-plaintext-key")
	if err != nil || legacy != "legacy-plaintext-key" {
		t.Fatalf("legacy Open = (%q, %v), want plaintext", legacy, err)
	}

	// Wrong key fails authentication
	wrongBox := New("different-master-key")
	if _, err := wrongBox.Open(sealed); !errors.Is(err, ErrInvalidCiphertext) {
		t.Fatalf("wrong key Open err = %v, want ErrInvalidCiphertext", err)
	}
}

func TestBoxJSONSensitiveKeys(t *testing.T) {
	box := New("json-test-key")
	raw := map[string]any{
		"app_id":             "cli_123",
		"app_secret":         "sec_abc123",
		"verification_token": "tok_xyz789",
		"mode":               "webhook",
	}

	sealed, err := box.SealJSONSensitiveKeys(raw)
	if err != nil {
		t.Fatalf("SealJSONSensitiveKeys: %v", err)
	}
	if sealed["app_id"] != "cli_123" || sealed["mode"] != "webhook" {
		t.Fatalf("non-secret fields modified: %+v", sealed)
	}
	if !IsSealed(sealed["app_secret"].(string)) || !IsSealed(sealed["verification_token"].(string)) {
		t.Fatalf("secret fields not sealed: %+v", sealed)
	}

	var registered []string
	opened, err := box.OpenJSONSensitiveKeys(sealed, func(s string) {
		registered = append(registered, s)
	})
	if err != nil {
		t.Fatalf("OpenJSONSensitiveKeys: %v", err)
	}
	if opened["app_secret"] != "sec_abc123" || opened["verification_token"] != "tok_xyz789" {
		t.Fatalf("opened mismatch: %+v", opened)
	}
	if len(registered) != 2 {
		t.Fatalf("expected 2 secrets registered, got %d", len(registered))
	}
}
