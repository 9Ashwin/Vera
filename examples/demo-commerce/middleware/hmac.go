package middleware

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxReplayWindowSeconds = 300

// VerifyHMAC enforces anti-replay HMAC-SHA256 request signing when secret is non-empty.
func VerifyHMAC(secret string) func(http.Handler) http.Handler {
	secret = strings.TrimSpace(secret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if secret == "" {
				next.ServeHTTP(w, r)
				return
			}
			tsStr := strings.TrimSpace(r.Header.Get("X-Vera-Timestamp"))
			sig := strings.TrimSpace(r.Header.Get("X-Vera-Signature"))
			ts, err := strconv.ParseInt(tsStr, 10, 64)
			if err != nil || sig == "" {
				WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing hmac signature"})
				return
			}
			if math.Abs(float64(time.Now().Unix()-ts)) > maxReplayWindowSeconds {
				WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "expired signature timestamp"})
				return
			}
			var body []byte
			if r.Body != nil {
				body, _ = io.ReadAll(io.LimitReader(r.Body, 1<<20))
				r.Body = io.NopCloser(bytes.NewReader(body))
			}
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(tsStr))
			mac.Write([]byte("\n"))
			mac.Write(body)
			expected := hex.EncodeToString(mac.Sum(nil))
			if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expected)) {
				WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid hmac signature"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WriteJSON encodes payload with UTF-8 JSON content type.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
