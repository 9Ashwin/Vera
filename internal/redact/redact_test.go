package redact_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/9Ashwin/vera/internal/redact"
)

func TestBuiltInPatternRedaction(t *testing.T) {
	reg := redact.NewRegistry()

	cases := []struct {
		name         string
		input        string
		mustNotHave  []string
		mustPreserve []string
	}{
		{
			name:         "openai and anthropic keys",
			input:        "openai=sk-proj-1234567890abcdef anthropic=sk-ant-api03-abcdef123456",
			mustNotHave:  []string{"sk-proj-1234567890abcdef", "sk-ant-api03-abcdef123456"},
			mustPreserve: []string{redact.Mask},
		},
		{
			name:         "google github slack and langfuse keys",
			input:        "g=AIzaSyDummyKey1234567890 gh=ghp_abcdef1234567890 slack=xoxb-123456-789012-abcdef lf1=pk-lf-12345678 lf2=sk-lf-87654321 lf3=lf_pk_abcdef12 lf4=lf_sk_12345678",
			mustNotHave:  []string{"AIzaSyDummyKey1234567890", "ghp_abcdef1234567890", "xoxb-123456-789012-abcdef", "pk-lf-12345678", "sk-lf-87654321", "lf_pk_abcdef12", "lf_sk_12345678"},
			mustPreserve: []string{redact.Mask},
		},
		{
			name:         "bearer and basic auth headers",
			input:        "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.payload.sig; Proxy-Authorization: Basic dXNlcjpwYXNzMTIz",
			mustNotHave:  []string{"eyJhbGciOiJIUzI1NiJ9", "dXNlcjpwYXNzMTIz"},
			mustPreserve: []string{"Authorization: Bearer [REDACTED]", "Basic [REDACTED]"},
		},
		{
			name:         "postgres and redis DSNs",
			input:        "pg=postgres://vera:superSecretPass@127.0.0.1:5433/vera?sslmode=disable redis=redis://:myRedisPass@127.0.0.1:6380/0",
			mustNotHave:  []string{"superSecretPass", "myRedisPass"},
			mustPreserve: []string{"postgres://vera:[REDACTED]@127.0.0.1:5433/vera?sslmode=disable", "redis://:[REDACTED]@127.0.0.1:6380/0"},
		},
		{
			name:         "key value secrets preserve token counters",
			input:        `{"api_key":"my-api-secret","password":"pw12345","input_tokens":150,"token_count":300} secret=topsecret99 visitor_token=vt_998877`,
			mustNotHave:  []string{"my-api-secret", "pw12345", "topsecret99", "vt_998877"},
			mustPreserve: []string{`"input_tokens":150`, `"token_count":300`, `"api_key":"[REDACTED]"`, `"password":"[REDACTED]"`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := reg.Redact(tc.input)
			for _, forbidden := range tc.mustNotHave {
				if strings.Contains(got, forbidden) {
					t.Errorf("redacted output still contains %q: %s", forbidden, got)
				}
			}
			for _, want := range tc.mustPreserve {
				if !strings.Contains(got, want) {
					t.Errorf("redacted output missing %q: %s", want, got)
				}
			}
		})
	}
}

func TestExactSecretsLongestFirstAndMinLength(t *testing.T) {
	reg := redact.NewRegistry()
	reg.SetSecrets(
		"",
		"short", // 5 chars: ignored
		"sharedSecret",
		"sharedSecretExtendedValue",
	)

	// Short secret should not be redacted.
	if got := reg.Redact("keep short intact"); got != "keep short intact" {
		t.Fatalf("short string was unexpectedly redacted: %q", got)
	}

	// Longest secret must match first so no trailing "ExtendedValue" leaks.
	got := reg.Redact("val=sharedSecretExtendedValue and val2=sharedSecret")
	want := "val=[REDACTED] and val2=[REDACTED]"
	if got != want {
		t.Fatalf("Redact() = %q, want %q", got, want)
	}

	// Register appends without wiping existing secrets.
	reg.Register("extraRuntimeSecret123")
	if got := reg.Redact("both sharedSecret and extraRuntimeSecret123"); got != "both [REDACTED] and [REDACTED]" {
		t.Fatalf("Register() failed: got %q", got)
	}

	// RedactBytes must not mutate original slice.
	orig := []byte("token=extraRuntimeSecret123")
	out := reg.RedactBytes(orig)
	if string(out) != "token=[REDACTED]" {
		t.Fatalf("RedactBytes() = %q", string(out))
	}
	if string(orig) != "token=extraRuntimeSecret123" {
		t.Fatalf("RedactBytes mutated input slice: %q", string(orig))
	}
}

func TestRedactMapNestedAndNonMutating(t *testing.T) {
	reg := redact.NewRegistry("custom-runtime-secret-42")
	input := map[string]any{
		"api_key":      "plain-key-value",
		"input_tokens": 256,
		"dsn":          "postgres://vera:pgpass@localhost:5433/vera",
		"nested": map[string]any{
			"authorization": "Bearer secret-jwt-token",
			"note":          "contains custom-runtime-secret-42 inside",
			"tags":          []string{"safe", "sk-1234567890abcdef"},
		},
		"items": []any{
			map[string]any{"password": "nested-password", "ok": true},
			"redis://:redis-pw@localhost:6380/0",
		},
	}

	got := reg.RedactMap(input)

	// Input must remain untouched.
	if input["api_key"] != "plain-key-value" {
		t.Fatalf("RedactMap mutated original map")
	}

	if got["api_key"] != redact.Mask {
		t.Fatalf("api_key = %v, want %q", got["api_key"], redact.Mask)
	}
	if got["input_tokens"] != 256 {
		t.Fatalf("input_tokens = %v, want 256", got["input_tokens"])
	}
	if got["dsn"] != "postgres://vera:[REDACTED]@localhost:5433/vera" {
		t.Fatalf("dsn = %v", got["dsn"])
	}

	nested := got["nested"].(map[string]any)
	if nested["authorization"] != redact.Mask {
		t.Fatalf("nested.authorization = %v, want %q", nested["authorization"], redact.Mask)
	}
	if nested["note"] != "contains [REDACTED] inside" {
		t.Fatalf("nested.note = %v", nested["note"])
	}
	tags := nested["tags"].([]string)
	if tags[0] != "safe" || tags[1] != redact.Mask {
		t.Fatalf("nested.tags = %v", tags)
	}

	items := got["items"].([]any)
	item0 := items[0].(map[string]any)
	if item0["password"] != redact.Mask || item0["ok"] != true {
		t.Fatalf("items[0] = %v", item0)
	}
	if items[1] != "redis://:[REDACTED]@localhost:6380/0" {
		t.Fatalf("items[1] = %v", items[1])
	}
}

func TestConcurrentRegistryReadWrite(t *testing.T) {
	reg := redact.NewRegistry("initial-secret-value")

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 100 {
				reg.Register(fmt.Sprintf("worker-%d-secret-%04d", i, j))
				if j%25 == 0 {
					reg.SetSecrets("initial-secret-value", fmt.Sprintf("rotated-%d-%d", i, j))
				}
			}
		})
	}
	for range 8 {
		wg.Go(func() {
			for range 100 {
				out := reg.Redact("auth=Bearer abcdef123456 secret=initial-secret-value")
				if strings.Contains(out, "abcdef123456") || strings.Contains(out, "initial-secret-value") {
					t.Errorf("concurrent redaction leaked secret: %s", out)
				}
			}
		})
	}
	wg.Wait()
}

func TestSlogHandlerScrubbing(t *testing.T) {
	reg := redact.NewRegistry("runtime-hmac-secret-999")
	var buf bytes.Buffer
	base := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	logger := slog.New(redact.NewSlogHandler(base, reg)).
		With(slog.String("api_key", "leaked-with-attr")).
		WithGroup("req")

	logger.Info(
		"calling upstream with sk-proj-998877665544 and runtime-hmac-secret-999",
		slog.String("dsn", "postgres://vera:mysecret@127.0.0.1:5433/vera"),
		slog.Int("input_tokens", 88),
		slog.Any("err", errors.New("failed auth Bearer tok_1234567890")),
		slog.Any("payload", map[string]any{"password": "pw-secret", "safe": "hello"}),
	)

	raw := buf.String()
	for _, forbidden := range []string{
		"leaked-with-attr",
		"sk-proj-998877665544",
		"runtime-hmac-secret-999",
		"mysecret",
		"tok_1234567890",
		"pw-secret",
	} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("slog output leaked %q: %s", forbidden, raw)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("failed to parse JSON log: %v\nraw: %s", err, raw)
	}
	if parsed["api_key"] != redact.Mask {
		t.Fatalf("api_key attr = %v, want %q", parsed["api_key"], redact.Mask)
	}
	reqGroup := parsed["req"].(map[string]any)
	if reqGroup["input_tokens"] != float64(88) {
		t.Fatalf("req.input_tokens = %v, want 88", reqGroup["input_tokens"])
	}
	payload := reqGroup["payload"].(map[string]any)
	if payload["safe"] != "hello" || payload["password"] != redact.Mask {
		t.Fatalf("req.payload = %v", payload)
	}
}

func TestPackageDefaultConvenienceAPI(t *testing.T) {
	t.Cleanup(func() { redact.Default().Clear() })

	redact.SetSecrets("global-secret-12345")
	redact.Register("global-extra-67890")

	if got := redact.Redact("a=global-secret-12345 b=global-extra-67890"); got != "a=[REDACTED] b=[REDACTED]" {
		t.Fatalf("package Redact() = %q", got)
	}
	if got := string(redact.RedactBytes([]byte("global-secret-12345"))); got != redact.Mask {
		t.Fatalf("package RedactBytes() = %q", got)
	}
	m := redact.RedactMap(map[string]any{"k": "global-extra-67890"})
	if m["k"] != redact.Mask {
		t.Fatalf("package RedactMap() = %v", m)
	}
}
