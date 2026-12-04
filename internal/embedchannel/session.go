package embedchannel

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	PublishTokenPrefix = "vera_em_"
	SessionTokenPrefix = "vera_ems_"
	SessionTokenTTL    = 30 * time.Minute
	redisSessionPrefix = "vera:embed:session:"
)

type memorySessionEntry struct {
	channelID uuid.UUID
	expiresAt time.Time
}

// SessionStore mints and resolves 30-minute ems_ browser tokens backed by Redis (with in-memory fallback).
type SessionStore struct {
	rdb *redis.Client
	ttl time.Duration

	mu     sync.Mutex
	memory map[string]memorySessionEntry
}

// NewSessionStore constructs an embed session token store.
func NewSessionStore(rdb *redis.Client) *SessionStore {
	return &SessionStore{
		rdb:    rdb,
		ttl:    SessionTokenTTL,
		memory: make(map[string]memorySessionEntry),
	}
}

// IsPublishToken reports whether tok carries the publish token prefix.
func IsPublishToken(tok string) bool {
	return strings.HasPrefix(strings.TrimSpace(tok), PublishTokenPrefix)
}

// IsSessionToken reports whether tok carries the short-lived session token prefix.
func IsSessionToken(tok string) bool {
	return strings.HasPrefix(strings.TrimSpace(tok), SessionTokenPrefix)
}

// GeneratePublishToken creates a fresh long-lived publish token (vera_em_...).
func GeneratePublishToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return PublishTokenPrefix + hex.EncodeToString(b), nil
}

// IssueSessionToken mints a short-lived vera_ems_ token bound to channelID.
func (s *SessionStore) IssueSessionToken(ctx context.Context, channelID uuid.UUID) (string, int, error) {
	if channelID == uuid.Nil {
		return "", 0, errors.New("channelID is required")
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", 0, err
	}
	raw := SessionTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	keyHash := sha256Hex(raw)

	if s.rdb != nil {
		if err := s.rdb.Set(ctx, redisSessionPrefix+keyHash, channelID.String(), s.ttl).Err(); err != nil {
			return "", 0, err
		}
		return raw, int(s.ttl.Seconds()), nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, v := range s.memory {
		if now.After(v.expiresAt) {
			delete(s.memory, k)
		}
	}
	s.memory[keyHash] = memorySessionEntry{
		channelID: channelID,
		expiresAt: now.Add(s.ttl),
	}
	return raw, int(s.ttl.Seconds()), nil
}

// ResolveSessionToken returns the bound channel ID if raw is a live session token.
func (s *SessionStore) ResolveSessionToken(ctx context.Context, raw string) (uuid.UUID, bool, error) {
	raw = strings.TrimSpace(raw)
	if !IsSessionToken(raw) {
		return uuid.Nil, false, nil
	}
	keyHash := sha256Hex(raw)

	if s.rdb != nil {
		val, err := s.rdb.Get(ctx, redisSessionPrefix+keyHash).Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				return uuid.Nil, false, nil
			}
			return uuid.Nil, false, err
		}
		parsed, err := uuid.Parse(strings.TrimSpace(val))
		if err != nil {
			return uuid.Nil, false, nil
		}
		return parsed, true, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.memory[keyHash]
	if !ok {
		return uuid.Nil, false, nil
	}
	if time.Now().After(entry.expiresAt) {
		delete(s.memory, keyHash)
		return uuid.Nil, false, nil
	}
	return entry.channelID, true, nil
}

// SignSession produces a deterministic HMAC-SHA256 proof binding (channelID, convID) to the channel's publishToken.
// Rotating publishToken automatically invalidates all previously signed session handles.
func SignSession(publishToken string, channelID, convID uuid.UUID) string {
	mac := hmac.New(sha256.New, []byte(publishToken))
	_, _ = fmt.Fprintf(mac, "%s|%s", channelID.String(), convID.String())
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifySessionSig performs constant-time validation of X-Embed-Session against the current publishToken.
func VerifySessionSig(publishToken string, channelID, convID uuid.UUID, provided string) bool {
	provided = strings.TrimSpace(provided)
	if provided == "" || publishToken == "" || channelID == uuid.Nil || convID == uuid.Nil {
		return false
	}
	expected := SignSession(publishToken, channelID, convID)
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

func sha256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
