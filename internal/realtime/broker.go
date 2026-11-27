package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Event is a real-time Pub/Sub event fanned out over SSE to Visitor or Operator Desk streams.
type Event struct {
	Type           string         `json:"type"`
	WorkspaceID    string         `json:"workspace_id,omitempty"`
	ConversationID string         `json:"conversation_id,omitempty"`
	Payload        map[string]any `json:"payload,omitempty"`
	Timestamp      int64          `json:"timestamp"`
}

// Broker provides Redis-backed Pub/Sub fan-out, per-conversation execution locks, and burst message coalescing.
type Broker struct {
	rdb *redis.Client
}

func NewBroker(rdb *redis.Client) *Broker {
	return &Broker{rdb: rdb}
}

func convChannel(convID uuid.UUID) string { return "relaydesk:conv:" + convID.String() }
func wsChannel(wsID uuid.UUID) string     { return "relaydesk:ws:" + wsID.String() }
func lockKey(convID uuid.UUID) string     { return "conv:lock:" + convID.String() }
func burstKey(convID uuid.UUID) string    { return "conv:burst:" + convID.String() }

// PublishConversation broadcasts an event to the Visitor SSE stream for convID.
func (b *Broker) PublishConversation(ctx context.Context, convID uuid.UUID, evt Event) error {
	if evt.Timestamp == 0 {
		evt.Timestamp = time.Now().UnixMilli()
	}
	evt.ConversationID = convID.String()
	raw, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	return b.rdb.Publish(ctx, convChannel(convID), raw).Err()
}

// PublishWorkspace broadcasts an event to the Operator Desk SSE stream for wsID.
func (b *Broker) PublishWorkspace(ctx context.Context, wsID uuid.UUID, evt Event) error {
	if evt.Timestamp == 0 {
		evt.Timestamp = time.Now().UnixMilli()
	}
	evt.WorkspaceID = wsID.String()
	raw, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	return b.rdb.Publish(ctx, wsChannel(wsID), raw).Err()
}

// SubscribeConversation opens a Redis Pub/Sub subscription for a Visitor conversation.
func (b *Broker) SubscribeConversation(ctx context.Context, convID uuid.UUID) *redis.PubSub {
	return b.rdb.Subscribe(ctx, convChannel(convID))
}

// SubscribeWorkspace opens a Redis Pub/Sub subscription for a Workspace Operator Desk.
func (b *Broker) SubscribeWorkspace(ctx context.Context, wsID uuid.UUID) *redis.PubSub {
	return b.rdb.Subscribe(ctx, wsChannel(wsID))
}

// AcquireConvLock tries to acquire the per-conversation Assistant execution lock.
func (b *Broker) AcquireConvLock(ctx context.Context, convID uuid.UUID, ownerToken string, ttl time.Duration) (bool, error) {
	return b.rdb.SetNX(ctx, lockKey(convID), ownerToken, ttl).Result()
}

var releaseLockScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`)

// ReleaseConvLock releases the lock only if still held by ownerToken.
func (b *Broker) ReleaseConvLock(ctx context.Context, convID uuid.UUID, ownerToken string) error {
	return releaseLockScript.Run(ctx, b.rdb, []string{lockKey(convID)}, ownerToken).Err()
}

// EnqueueBurst appends a Visitor message to the conversation's pending burst queue.
func (b *Broker) EnqueueBurst(ctx context.Context, convID uuid.UUID, text string) error {
	pipe := b.rdb.Pipeline()
	pipe.RPush(ctx, burstKey(convID), text)
	pipe.Expire(ctx, burstKey(convID), 5*time.Minute)
	_, err := pipe.Exec(ctx)
	return err
}

var drainBurstScript = redis.NewScript(`
local items = redis.call("LRANGE", KEYS[1], 0, -1)
redis.call("DEL", KEYS[1])
return items
`)

// DrainBurst atomically pops all queued burst messages for convID.
func (b *Broker) DrainBurst(ctx context.Context, convID uuid.UUID) ([]string, error) {
	res, err := drainBurstScript.Run(ctx, b.rdb, []string{burstKey(convID)}).StringSlice()
	if err != nil {
		return nil, fmt.Errorf("drain burst queue: %w", err)
	}
	return res, nil
}
