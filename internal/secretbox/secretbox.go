// Package secretbox provides AES-256-GCM envelope encryption for tenant secrets persisted in PostgreSQL
// while transparently reading legacy plaintext values so existing deployments upgrade without downtime.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
)

var defaultBox atomic.Pointer[Box]

// SetDefault configures the process-wide secretbox used by OpenDefault.
func SetDefault(b *Box) {
	defaultBox.Store(b)
}

// Default returns the process-wide secretbox (may be nil before boot initializes it).
func Default() *Box {
	return defaultBox.Load()
}

// OpenDefault decrypts stored using the process-wide Box when configured.
// Legacy plaintext and empty values pass through unchanged.
func OpenDefault(stored string) (string, error) {
	b := defaultBox.Load()
	if b == nil || stored == "" || !IsSealed(stored) {
		return stored, nil
	}
	return b.Open(stored)
}

// Prefix marks ciphertext produced by Box.Seal.
const Prefix = "enc:gcm:"

// ErrInvalidCiphertext indicates a prefixed payload failed decoding or authentication.
var ErrInvalidCiphertext = errors.New("secretbox: invalid or corrupted ciphertext")

// Box seals and opens string secrets using AES-256-GCM.
type Box struct {
	aead cipher.AEAD
}

// New derives a 256-bit key via SHA-256 from keyMaterial and returns a ready Box.
// Callers must pass a non-empty secret (typically VERA_MASTER_KEY falling back to JWT_SECRET).
func New(keyMaterial string) *Box {
	sum := sha256.Sum256([]byte(keyMaterial))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		panic(fmt.Sprintf("secretbox: aes.NewCipher: %v", err))
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(fmt.Sprintf("secretbox: cipher.NewGCM: %v", err))
	}
	return &Box{aead: aead}
}

// IsSealed reports whether value already carries the authenticated ciphertext prefix.
func IsSealed(value string) bool {
	return strings.HasPrefix(value, Prefix)
}

// Seal encrypts plaintext and returns "enc:gcm:<base64url(nonce||ciphertext)>".
// Empty strings and already-sealed values are returned unchanged (idempotent).
func (b *Box) Seal(plaintext string) (string, error) {
	if plaintext == "" || IsSealed(plaintext) || b == nil {
		return plaintext, nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("secretbox: generate nonce: %w", err)
	}
	ciphertext := b.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return Prefix + base64.RawURLEncoding.EncodeToString(ciphertext), nil
}

// Open decrypts a prefixed ciphertext value.
// Empty strings and unprefixed legacy plaintext values are returned unchanged.
func (b *Box) Open(stored string) (string, error) {
	if stored == "" || !IsSealed(stored) || b == nil {
		return stored, nil
	}
	encoded := strings.TrimPrefix(stored, Prefix)
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("%w: base64 decode: %v", ErrInvalidCiphertext, err)
	}
	nonceSize := b.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", fmt.Errorf("%w: truncated payload", ErrInvalidCiphertext)
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := b.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("%w: authenticate: %v", ErrInvalidCiphertext, err)
	}
	return string(plain), nil
}

// SealJSONSensitiveKeys encrypts string values for known secret keys inside a shallow JSON object map.
// Mutates a cloned map and leaves non-secret values untouched.
func (b *Box) SealJSONSensitiveKeys(m map[string]any) (map[string]any, error) {
	if m == nil || b == nil {
		return m, nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok && s != "" && IsSensitiveConfigKey(k) {
			sealed, err := b.Seal(s)
			if err != nil {
				return nil, err
			}
			out[k] = sealed
			continue
		}
		out[k] = v
	}
	return out, nil
}

// OpenJSONSensitiveKeys decrypts string values for known secret keys inside a JSON object map
// and calls register (when non-nil) for each decrypted non-empty secret.
func (b *Box) OpenJSONSensitiveKeys(m map[string]any, register func(string)) (map[string]any, error) {
	if m == nil || b == nil {
		return m, nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok && s != "" && IsSensitiveConfigKey(k) {
			plain, err := b.Open(s)
			if err != nil {
				return nil, err
			}
			if register != nil && plain != "" {
				register(plain)
			}
			out[k] = plain
			continue
		}
		out[k] = v
	}
	return out, nil
}

// IsSensitiveConfigKey identifies channel/tool config JSON fields that store credentials.
func IsSensitiveConfigKey(key string) bool {
	lower := strings.ToLower(strings.TrimSpace(key))
	switch lower {
	case "app_secret", "secret", "token", "access_token", "api_key", "auth_header",
		"aes_key", "encoding_aes_key", "verification_token", "encrypt_key",
		"webhook_secret", "client_secret", "signing_secret":
		return true
	}
	return strings.HasSuffix(lower, "_secret") ||
		strings.HasSuffix(lower, "_token") ||
		strings.HasSuffix(lower, "_api_key") ||
		strings.HasSuffix(lower, "_aes_key")
}
