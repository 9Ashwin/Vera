package channel

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/9Ashwin/vera/internal/db/sqlc"
	"github.com/google/uuid"
)

const imSceneParamTTL = 24 * time.Hour

// SetKFSyncClient overrides the KFSyncClient used by TriggerWeComKFSync (primarily for tests).
func (m *IMManager) SetKFSyncClient(client KFSyncClient) {
	if m == nil {
		return
	}
	m.baseMu.Lock()
	m.kfSyncClient = client
	m.baseMu.Unlock()
}

func (m *IMManager) setKFSyncStore(store kfSyncStore) {
	if m == nil {
		return
	}
	m.baseMu.Lock()
	m.kfSyncStore = store
	m.baseMu.Unlock()
}

// TriggerWeComKFSync asynchronously pulls pending WeCom KF messages after kf_msg_or_event
// without blocking the 5-second HTTP webhook response window, caches enter_session scene_param,
// and dispatches pulled messages through IMManager workers (skipping redundant dedup).
func (m *IMManager) TriggerWeComKFSync(ch sqlc.Channel, cfg ChannelConfig, syncToken, openKfID string) {
	if m == nil || m.handler == nil {
		return
	}
	m.baseMu.Lock()
	parentCtx := m.baseCtx
	client := m.kfSyncClient
	store := m.kfSyncStore
	m.baseMu.Unlock()
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if client == nil {
		client = NewHTTPKFSyncClient(nil)
	}
	if store == nil && m.queries != nil {
		store = m.queries
	}
	if store == nil {
		m.logger.Warn("wecom_kf sync skipped: queries store unavailable")
		return
	}

	chID := uuid.UUID(ch.ID.Bytes)
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				m.logger.Error("wecom_kf async sync panicked", "channel_id", chID, "panic", rec)
			}
		}()

		syncCtx, cancel := context.WithTimeout(parentCtx, 90*time.Second)
		defer cancel()

		res, err := newSyncServiceWithStore(store, client).Sync(syncCtx, ch.ID, cfg, syncToken, openKfID)
		if err != nil {
			m.logger.Warn("wecom_kf sync_msg failed", "channel_id", chID, "error", err)
		}

		for _, ev := range res.EnterEvents {
			extUser := strings.TrimSpace(ev.ExternalUserID)
			sp := strings.TrimSpace(ev.SceneParam)
			m.logger.Info("wecom_kf enter_session",
				"channel_id", chID,
				"external_userid", extUser,
				"scene", ev.Scene,
				"has_scene_param", sp != "",
			)
			if extUser != "" && sp != "" {
				m.cacheSceneParam(syncCtx, chID, extUser, sp)
			}
		}

		if len(res.Messages) == 0 {
			return
		}

		kind := cmp.Or(NormalizeChannelType(ch.Kind), TypeWeComKF)
		adapter, _ := m.registry.Get(kind)
		dl, _ := adapter.(FileDownloader)

		for _, msg := range res.Messages {
			if sp := m.lookupSceneParam(syncCtx, chID, msg.ExternalUserID); sp != "" {
				extra := maps.Clone(msg.Extra)
				if extra == nil {
					extra = make(map[string]string, 1)
				}
				extra["scene_param"] = sp
				msg.Extra = extra
			}
			m.enqueueInboundJob(syncCtx, ch, cfg, msg, adapter, nil, dl, true, true)
		}
	}()
}

// EnqueueAsyncWebhookMessage schedules an already-deduplicated webhook message for asynchronous
// AI execution and channel delivery so XML platform callbacks can reply "success" immediately.
func (m *IMManager) EnqueueAsyncWebhookMessage(ctx context.Context, ch sqlc.Channel, cfg ChannelConfig, msg InboundMessage) bool {
	if m == nil || m.handler == nil {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	kind := NormalizeChannelType(ch.Kind)
	adapter, ok := m.registry.Get(kind)
	if !ok {
		adapter, _ = m.registry.Get(ch.Kind)
	}
	dl, _ := adapter.(FileDownloader)
	m.enqueueInboundJob(ctx, ch, cfg, msg, adapter, nil, dl, true, true)
	return true
}

func sceneCacheKey(chID uuid.UUID, extUserID string) string {
	return fmt.Sprintf("vera:im:scene:%s:%s", chID.String(), strings.TrimSpace(extUserID))
}

func (m *IMManager) cacheSceneParam(ctx context.Context, chID uuid.UUID, extUserID, sceneParam string) {
	key := sceneCacheKey(chID, extUserID)
	if m.rdb != nil {
		if err := m.rdb.Set(ctx, key, sceneParam, imSceneParamTTL).Err(); err != nil {
			m.logger.Warn("cache scene_param in redis failed", "channel_id", chID, "error", err)
		}
		return
	}
	m.baseMu.Lock()
	if m.sceneParams == nil {
		m.sceneParams = make(map[string]string)
	} else if len(m.sceneParams) > 1024 {
		clear(m.sceneParams)
	}
	m.sceneParams[key] = sceneParam
	m.baseMu.Unlock()
}

func (m *IMManager) lookupSceneParam(ctx context.Context, chID uuid.UUID, extUserID string) string {
	key := sceneCacheKey(chID, extUserID)
	if m.rdb != nil {
		val, err := m.rdb.Get(ctx, key).Result()
		if err == nil {
			return strings.TrimSpace(val)
		}
		return ""
	}
	m.baseMu.Lock()
	val := m.sceneParams[key]
	m.baseMu.Unlock()
	return strings.TrimSpace(val)
}
