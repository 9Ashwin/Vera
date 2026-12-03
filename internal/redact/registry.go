package redact

import (
	"cmp"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Mask is the canonical placeholder substituted for detected or registered secrets.
const Mask = "[REDACTED]"

const minSecretRunes = 6

var (
	// DSN credentials: postgres://user:pass@, postgresql://user:pass@, redis://:pass@, rediss://user:pass@, etc.
	reDSNPassword = regexp.MustCompile(`(?i)\b((?:postgres(?:ql)?|rediss?|mysql|amqps?|mongodb(?:\+srv)?)://[^/\s:@]*:)([^@\s]+)(@)`)

	// Authorization header schemes.
	reBearerToken = regexp.MustCompile(`(?i)\b(Bearer\s+)([A-Za-z0-9\-._~+/=]{6,})`)
	reBasicAuth   = regexp.MustCompile(`(?i)\b(Basic\s+)([A-Za-z0-9+/=]{8,})`)

	// Provider / vendor secret token prefixes.
	reKnownToken = regexp.MustCompile(strings.Join([]string{
		`\bsk-ant-[A-Za-z0-9_-]{8,}`,
		`\b(?:pk-lf-|sk-lf-|lf_pk_|lf_sk_)[A-Za-z0-9_-]{6,}`,
		`\bsk-[A-Za-z0-9_-]{8,}`,
		`\bAIza[0-9A-Za-z_-]{16,}`,
		`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9_]{12,}`,
		`\bgithub_pat_[A-Za-z0-9_]{16,}`,
		`\bxox[baprs]-[A-Za-z0-9-]{10,}`,
	}, "|"))

	// Sensitive key pattern: matches api_key, authorization, password, secret, token (and prefixed variants
	// like access_token, client_secret, llm_api_key) while excluding plural/count fields like input_tokens or token_count.
	sensitiveKeyFragment = `(?:[a-z0-9_.-]*(?:api[_-]?key|authorization|password|passwd|client[_-]?secret|private[_-]?key|access[_-]?token|refresh[_-]?token|hmac[_-]?secret|jwt[_-]?secret|webhook[_-]?secret|secret[_-]?key|secret)|(?:[a-z0-9_.-]*[_-])?token)`

	// Quoted key-value pairs (JSON / structured logs): "api_key": "value" or api_key="value".
	reKVQuoted = regexp.MustCompile(`(?i)("?` + sensitiveKeyFragment + `"?\s*[:=]\s*")([^"]+)(")`)

	// Unquoted key-value pairs (headers / logfmt / query params): api_key=value or Authorization: value.
	reKVUnquoted = regexp.MustCompile(`(?i)(\b` + sensitiveKeyFragment + `\s*[:=]\s*)((?:Bearer|Basic)\s+(?:\[REDACTED\]|[^\s,"';&}\]]+)|\[REDACTED\]|[^\s,"';&}\]]+)`)
)

// Registry holds exact runtime secrets and scrubs text, bytes, and maps using both
// registered runtime secrets and built-in credential patterns.
type Registry struct {
	mu      sync.RWMutex
	secrets map[string]struct{}
	sorted  []string // deduplicated, sorted longest-first
}

var defaultRegistry = NewRegistry()

// Default returns the process-wide default redaction registry.
func Default() *Registry {
	return defaultRegistry
}

// NewRegistry creates a new isolated Registry optionally pre-seeded with runtime secrets.
func NewRegistry(secrets ...string) *Registry {
	r := &Registry{
		secrets: make(map[string]struct{}),
	}
	if len(secrets) > 0 {
		r.SetSecrets(secrets...)
	}
	return r
}

// SetSecrets replaces all exact runtime secrets registered in r.
// Empty strings and strings shorter than 6 runes are ignored.
func (r *Registry) SetSecrets(secrets ...string) {
	if r == nil {
		return
	}
	next := make(map[string]struct{}, len(secrets))
	for _, s := range secrets {
		addSecretVariants(next, s)
	}

	r.mu.Lock()
	r.secrets = next
	r.sorted = buildSortedSecrets(next)
	r.mu.Unlock()
}

// Register adds a single runtime secret to r.
// Empty strings and strings shorter than 6 runes are ignored.
func (r *Registry) Register(secret string) {
	if r == nil {
		return
	}
	variants := make(map[string]struct{}, 2)
	addSecretVariants(variants, secret)
	if len(variants) == 0 {
		return
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.secrets == nil {
		r.secrets = make(map[string]struct{}, len(variants))
	}
	changed := false
	for v := range variants {
		if _, exists := r.secrets[v]; !exists {
			r.secrets[v] = struct{}{}
			changed = true
		}
	}
	if changed {
		r.sorted = buildSortedSecrets(r.secrets)
	}
}

// Clear removes all registered runtime secrets from r.
func (r *Registry) Clear() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.secrets = make(map[string]struct{})
	r.sorted = nil
	r.mu.Unlock()
}

// Redact replaces all exact registered secrets and built-in secret patterns in s with [REDACTED].
func (r *Registry) Redact(s string) string {
	if s == "" {
		return s
	}

	var exact []string
	if r != nil {
		r.mu.RLock()
		exact = r.sorted
		r.mu.RUnlock()
	}

	out := s
	for _, secret := range exact {
		if strings.Contains(out, secret) {
			out = strings.ReplaceAll(out, secret, Mask)
		}
	}

	out = reDSNPassword.ReplaceAllString(out, "${1}"+Mask+"${3}")
	out = reBearerToken.ReplaceAllString(out, "${1}"+Mask)
	out = reBasicAuth.ReplaceAllString(out, "${1}"+Mask)
	out = reKnownToken.ReplaceAllString(out, Mask)
	out = redactQuotedKV(out)
	out = redactUnquotedKV(out)

	return out
}

// RedactBytes returns a newly allocated redacted copy of b.
func (r *Registry) RedactBytes(b []byte) []byte {
	if len(b) == 0 {
		return slices.Clone(b)
	}
	return []byte(r.Redact(string(b)))
}

// RedactMap returns a deep-copied map with sensitive keys and secret values scrubbed.
func (r *Registry) RedactMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if isSensitiveKey(k) {
			out[k] = r.redactSensitiveValue(v)
			continue
		}
		out[k] = r.redactAny(v)
	}
	return out
}

func (r *Registry) redactSensitiveValue(v any) any {
	switch tv := v.(type) {
	case nil:
		return nil
	case string:
		if strings.TrimSpace(tv) == "" {
			return tv
		}
		return Mask
	case []byte:
		if len(tv) == 0 {
			return slices.Clone(tv)
		}
		return []byte(Mask)
	case map[string]any:
		return r.RedactMap(tv)
	case map[string]string:
		out := make(map[string]string, len(tv))
		for k, val := range tv {
			if strings.TrimSpace(val) == "" {
				out[k] = val
			} else {
				out[k] = Mask
			}
		}
		return out
	default:
		return Mask
	}
}

func (r *Registry) redactAny(v any) any {
	switch tv := v.(type) {
	case nil:
		return nil
	case string:
		return r.Redact(tv)
	case []byte:
		return r.RedactBytes(tv)
	case map[string]any:
		return r.RedactMap(tv)
	case map[string]string:
		if tv == nil {
			return nil
		}
		out := make(map[string]string, len(tv))
		for k, val := range tv {
			if isSensitiveKey(k) && strings.TrimSpace(val) != "" {
				out[k] = Mask
			} else {
				out[k] = r.Redact(val)
			}
		}
		return out
	case []any:
		if tv == nil {
			return nil
		}
		out := make([]any, len(tv))
		for i, elem := range tv {
			out[i] = r.redactAny(elem)
		}
		return out
	case []string:
		if tv == nil {
			return nil
		}
		out := make([]string, len(tv))
		for i, elem := range tv {
			out[i] = r.Redact(elem)
		}
		return out
	case error:
		return r.Redact(tv.Error())
	default:
		return v
	}
}

// Package-level convenience API operating on Default().

// SetSecrets replaces the exact runtime secrets in Default().
func SetSecrets(secrets ...string) {
	defaultRegistry.SetSecrets(secrets...)
}

// Register adds a single exact runtime secret to Default().
func Register(secret string) {
	defaultRegistry.Register(secret)
}

// Redact scrubs s using Default().
func Redact(s string) string {
	return defaultRegistry.Redact(s)
}

// RedactBytes scrubs b using Default().
func RedactBytes(b []byte) []byte {
	return defaultRegistry.RedactBytes(b)
}

// RedactMap deep-copies and scrubs m using Default().
func RedactMap(m map[string]any) map[string]any {
	return defaultRegistry.RedactMap(m)
}

func addSecretVariants(dst map[string]struct{}, secret string) {
	trimmed := strings.TrimSpace(secret)
	if utf8.RuneCountInString(trimmed) < minSecretRunes {
		return
	}
	dst[trimmed] = struct{}{}
	if encoded := url.QueryEscape(trimmed); encoded != trimmed && utf8.RuneCountInString(encoded) >= minSecretRunes {
		dst[encoded] = struct{}{}
	}
}

func buildSortedSecrets(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	list := slices.Collect(maps.Keys(set))
	slices.SortFunc(list, func(a, b string) int {
		la := utf8.RuneCountInString(a)
		lb := utf8.RuneCountInString(b)
		if la != lb {
			return cmp.Compare(lb, la) // longest first
		}
		return cmp.Compare(a, b)
	})
	return list
}

func redactQuotedKV(s string) string {
	return reKVQuoted.ReplaceAllStringFunc(s, func(match string) string {
		sub := reKVQuoted.FindStringSubmatch(match)
		if len(sub) != 4 {
			return match
		}
		val := strings.TrimSpace(sub[2])
		if val == "" || val == Mask {
			return match
		}
		if scheme, _, ok := splitAuthScheme(sub[2]); ok {
			return sub[1] + scheme + Mask + sub[3]
		}
		return sub[1] + Mask + sub[3]
	})
}

func redactUnquotedKV(s string) string {
	return reKVUnquoted.ReplaceAllStringFunc(s, func(match string) string {
		sub := reKVUnquoted.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}
		val := strings.TrimSpace(sub[2])
		if isIgnorableUnquotedVal(val) {
			return match
		}
		if scheme, _, ok := splitAuthScheme(sub[2]); ok {
			return sub[1] + scheme + Mask
		}
		return sub[1] + Mask
	})
}

func splitAuthScheme(val string) (scheme string, rest string, ok bool) {
	lower := strings.ToLower(val)
	switch {
	case strings.HasPrefix(lower, "bearer "):
		return val[:7], val[7:], true
	case strings.HasPrefix(lower, "basic "):
		return val[:6], val[6:], true
	default:
		return "", val, false
	}
}

func isIgnorableUnquotedVal(val string) bool {
	if val == "" || val == Mask {
		return true
	}
	switch strings.ToLower(val) {
	case "null", "nil", "<nil>", "true", "false", `""`, "''":
		return true
	default:
		return false
	}
}

// isSensitiveKey reports whether a structured key (map key or slog attribute key)
// refers to a credential rather than a benign metric like input_tokens or token_count.
func isSensitiveKey(key string) bool {
	norm := strings.ToLower(strings.TrimSpace(key))
	if norm == "" {
		return false
	}
	norm = strings.ReplaceAll(norm, "-", "_")

	// Explicitly exempt common non-secret LLM token counters.
	if strings.HasSuffix(norm, "_tokens") || norm == "tokens" ||
		strings.Contains(norm, "token_count") || strings.Contains(norm, "token_limit") {
		return false
	}

	switch norm {
	case "password", "passwd", "secret", "token", "authorization", "cookie", "set_cookie", "api_key", "apikey":
		return true
	}

	for _, suffix := range []string{
		"_password", "_passwd", "_secret", "_secret_key", "_api_key", "_apikey",
		"_token", "_private_key", "_authorization",
	} {
		if strings.HasSuffix(norm, suffix) {
			return true
		}
	}
	return strings.Contains(norm, "password") || strings.Contains(norm, "secret") || strings.Contains(norm, "api_key")
}
