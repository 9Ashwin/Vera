package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	streamEventsTTL = time.Hour
	streamLiveTTL   = 10 * time.Minute
)

func streamEventsKey(convID uuid.UUID, runID string) string {
	return fmt.Sprintf("vera:stream:events:%s:%s", convID.String(), runID)
}

func streamLatestKey(convID uuid.UUID) string {
	return "vera:stream:latest:" + convID.String()
}

func streamLiveKey(convID uuid.UUID, runID string) string {
	return fmt.Sprintf("vera:stream:live:%s:%s", convID.String(), runID)
}

func streamNotifyChannel(convID uuid.UUID, runID string) string {
	return fmt.Sprintf("vera:stream:notify:%s:%s", convID.String(), runID)
}

// StartStreamRun marks a new resumable SSE run as active in Redis and records it as the conversation's latest run.
func (b *Broker) StartStreamRun(ctx context.Context, convID uuid.UUID, runID string) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	pipe := b.rdb.Pipeline()
	pipe.Set(ctx, streamLatestKey(convID), runID, streamEventsTTL)
	pipe.Set(ctx, streamLiveKey(convID, runID), "1", streamLiveTTL)
	_, err := pipe.Exec(ctx)
	return err
}

// AppendStreamEvent appends a serialized AG-UI event JSON payload to the Redis stream list and returns its 1-based offset.
func (b *Broker) AppendStreamEvent(ctx context.Context, convID uuid.UUID, runID string, payload []byte) (int64, error) {
	if b == nil || b.rdb == nil {
		return 0, nil
	}
	key := streamEventsKey(convID, runID)
	length, err := b.rdb.RPush(ctx, key, payload).Result()
	if err != nil {
		return 0, fmt.Errorf("append stream event: %w", err)
	}
	pipe := b.rdb.Pipeline()
	pipe.Expire(ctx, key, streamEventsTTL)
	pipe.Expire(ctx, streamLatestKey(convID), streamEventsTTL)
	pipe.Expire(ctx, streamLiveKey(convID, runID), streamLiveTTL)
	pipe.Publish(ctx, streamNotifyChannel(convID, runID), fmt.Sprintf("%d", length))
	_, _ = pipe.Exec(ctx)
	return length, nil
}

// FinishStreamRun clears the live-run marker while keeping the buffered event list available for reconnect replay.
func (b *Broker) FinishStreamRun(ctx context.Context, convID uuid.UUID, runID string) error {
	if b == nil || b.rdb == nil {
		return nil
	}
	pipe := b.rdb.Pipeline()
	pipe.Del(ctx, streamLiveKey(convID, runID))
	pipe.Publish(ctx, streamNotifyChannel(convID, runID), "done")
	_, err := pipe.Exec(ctx)
	return err
}

// GetLatestStreamRun returns the latest run ID for a conversation and whether it is still actively streaming.
func (b *Broker) GetLatestStreamRun(ctx context.Context, convID uuid.UUID) (string, bool, error) {
	if b == nil || b.rdb == nil {
		return "", false, nil
	}
	runID, err := b.rdb.Get(ctx, streamLatestKey(convID)).Result()
	if errors.Is(err, redis.Nil) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	liveCount, err := b.rdb.Exists(ctx, streamLiveKey(convID, runID)).Result()
	if err != nil {
		return runID, false, err
	}
	return runID, liveCount > 0, nil
}

// GetStreamEvents reads buffered stream events starting at 0-based fromOffset and returns the next offset and live state.
func (b *Broker) GetStreamEvents(ctx context.Context, convID uuid.UUID, runID string, fromOffset int64) ([]json.RawMessage, int64, bool, error) {
	if b == nil || b.rdb == nil || runID == "" {
		return nil, fromOffset, false, nil
	}
	if fromOffset < 0 {
		fromOffset = 0
	}
	rawList, err := b.rdb.LRange(ctx, streamEventsKey(convID, runID), fromOffset, -1).Result()
	if err != nil {
		return nil, fromOffset, false, fmt.Errorf("read stream events: %w", err)
	}
	events := make([]json.RawMessage, 0, len(rawList))
	for _, item := range rawList {
		events = append(events, json.RawMessage(item))
	}
	nextOffset := fromOffset + int64(len(events))
	liveCount, _ := b.rdb.Exists(ctx, streamLiveKey(convID, runID)).Result()
	return events, nextOffset, liveCount > 0, nil
}

// SubscribeStreamRun opens a Redis Pub/Sub channel notifying resume listeners whenever new chunks or completion arrive.
func (b *Broker) SubscribeStreamRun(ctx context.Context, convID uuid.UUID, runID string) *redis.PubSub {
	return b.rdb.Subscribe(ctx, streamNotifyChannel(convID, runID))
}
