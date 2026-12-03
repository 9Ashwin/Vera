-- Vera 2.0 ADK-Native Runtime Persistence (Sessions, Events, States, Artifacts, Memories, Runtime Fences)
-- and Durable Channel Delivery Outbox, Inbound Deduplication, & Sync Cursors.

-- 1. ADK Sessions
CREATE TABLE IF NOT EXISTS adk_sessions (
    app_name TEXT NOT NULL,
    user_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    state JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (app_name, user_id, session_id)
);

CREATE INDEX IF NOT EXISTS idx_adk_sessions_app_user_updated
    ON adk_sessions (app_name, user_id, updated_at, session_id);

CREATE INDEX IF NOT EXISTS idx_adk_sessions_conversation
    ON adk_sessions (conversation_id)
    WHERE conversation_id IS NOT NULL;

-- 2. ADK Events
CREATE TABLE IF NOT EXISTS adk_events (
    app_name TEXT NOT NULL,
    user_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    event_id TEXT NOT NULL,
    author TEXT NOT NULL DEFAULT '',
    invocation_id TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    event_timestamp TIMESTAMPTZ NOT NULL,
    payload JSONB NOT NULL,
    seq BIGSERIAL NOT NULL,
    PRIMARY KEY (app_name, user_id, session_id, event_id),
    FOREIGN KEY (app_name, user_id, session_id)
        REFERENCES adk_sessions (app_name, user_id, session_id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_adk_events_session_ts_seq
    ON adk_events (app_name, user_id, session_id, event_timestamp, seq);

-- 3. ADK App & User Scoped States
CREATE TABLE IF NOT EXISTS adk_app_states (
    app_name TEXT PRIMARY KEY,
    state JSONB NOT NULL DEFAULT '{}'::JSONB,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS adk_user_states (
    app_name TEXT NOT NULL,
    user_id TEXT NOT NULL,
    state JSONB NOT NULL DEFAULT '{}'::JSONB,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (app_name, user_id)
);

-- 4. ADK Artifacts (session_id = '' stores user-scoped artifacts shared across sessions)
CREATE TABLE IF NOT EXISTS adk_artifacts (
    app_name TEXT NOT NULL,
    user_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    filename TEXT NOT NULL,
    version BIGINT NOT NULL,
    mime_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    payload BYTEA NOT NULL,
    custom_metadata JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (app_name, user_id, session_id, filename, version)
);

-- 5. ADK Long-Term Memories
CREATE TABLE IF NOT EXISTS adk_memories (
    id BIGSERIAL PRIMARY KEY,
    app_name TEXT NOT NULL,
    user_id TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    author TEXT NOT NULL DEFAULT '',
    event_timestamp TIMESTAMPTZ NOT NULL,
    content_text TEXT NOT NULL,
    content_json JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    event_id TEXT NOT NULL DEFAULT '',
    custom_metadata JSONB NOT NULL DEFAULT '{}'::JSONB
);

CREATE INDEX IF NOT EXISTS idx_adk_memories_app_user_ts
    ON adk_memories (app_name, user_id, event_timestamp DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_adk_memories_event_dedup
    ON adk_memories (app_name, user_id, session_id, event_id)
    WHERE event_id <> '';

-- 6. ADK Runtime Persistence Fences (prevents stale/superseded/tombstoned/cleared runs from committing output)
CREATE TABLE IF NOT EXISTS adk_runtime_fences (
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    generation_id BIGINT NOT NULL DEFAULT 1,
    run_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'tombstoned')),
    context_cleared_watermark TIMESTAMPTZ,
    tombstoned_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (workspace_id, conversation_id)
);

-- 7. Extend channels.kind constraint to support WeCom KF alongside existing channel types
ALTER TABLE channels
    DROP CONSTRAINT IF EXISTS channels_kind_check;

ALTER TABLE channels
    ADD CONSTRAINT channels_kind_check
    CHECK (kind IN ('web_widget', 'wecom', 'wecom_kf', 'feishu', 'wechat_mp', 'webhook'));

-- 8. Durable Channel Outbox (idempotent delivery, SKIP LOCKED worker claim, exponential backoff, dead-letter)
CREATE TABLE IF NOT EXISTS channel_message_outbox (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    channel_id UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    message_id UUID REFERENCES messages(id) ON DELETE SET NULL,
    channel_type TEXT NOT NULL,
    external_user_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL UNIQUE,
    payload JSONB NOT NULL DEFAULT '{}'::JSONB,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'sent', 'dead')),
    attempts INT NOT NULL DEFAULT 0,
    max_attempts INT NOT NULL DEFAULT 5,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    sent_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_channel_message_outbox_dispatch
    ON channel_message_outbox (status, next_attempt_at);

CREATE INDEX IF NOT EXISTS idx_channel_message_outbox_workspace_status
    ON channel_message_outbox (workspace_id, status, created_at DESC);

-- 9. Channel Inbound Event Deduplication
CREATE TABLE IF NOT EXISTS channel_inbound_dedup (
    channel_id UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    external_event_id TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (channel_id, external_event_id)
);

CREATE INDEX IF NOT EXISTS idx_channel_inbound_dedup_received_at
    ON channel_inbound_dedup (received_at);

-- 10. Channel Sync Cursors (e.g., WeCom KF sync_msg cursor)
CREATE TABLE IF NOT EXISTS channel_sync_cursors (
    channel_id UUID PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE,
    cursor_value TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
