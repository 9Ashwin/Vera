-- Migration 000016: Embed Channels, Operator/Skill-Group IM Routing, and IM Thread Sessions

-- 1. Operator IM account bindings (for automatic WeCom & Feishu employee dispatch)
ALTER TABLE operators
    ADD COLUMN IF NOT EXISTS wecom_userid TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS feishu_open_id TEXT NOT NULL DEFAULT '';

-- 2. Skill-group default IM assignee fallback (used when no online Desk operator matches)
ALTER TABLE skill_groups
    ADD COLUMN IF NOT EXISTS default_wecom_userid TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS default_feishu_open_id TEXT NOT NULL DEFAULT '';

-- 3. Expand channels.kind constraint to include lark alongside wecom_kf and feishu
ALTER TABLE channels
    DROP CONSTRAINT IF EXISTS channels_kind_check;

ALTER TABLE channels
    ADD CONSTRAINT channels_kind_check
    CHECK (kind IN ('web_widget', 'wecom', 'wecom_kf', 'feishu', 'lark', 'wechat_mp', 'webhook'));

-- 4. Multi-channel Embed Channels (origin allowlist, dual tokens, rate limits, outbound webhooks)
CREATE TABLE IF NOT EXISTS embed_channels (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    agent_profile_id UUID REFERENCES agent_profiles(id) ON DELETE SET NULL,
    default_skill_group_slug TEXT NOT NULL DEFAULT 'general',
    publish_token TEXT NOT NULL,
    allowed_origins JSONB NOT NULL DEFAULT '[]'::jsonb,
    welcome_message TEXT NOT NULL DEFAULT '',
    primary_color TEXT NOT NULL DEFAULT '#4355E8',
    page_title TEXT NOT NULL DEFAULT '',
    widget_position TEXT NOT NULL DEFAULT 'bottom-right'
        CHECK (widget_position IN ('bottom-right', 'bottom-left', 'top-right', 'top-left')),
    rate_limit_per_minute INT NOT NULL DEFAULT 30 CHECK (rate_limit_per_minute >= 1 AND rate_limit_per_minute <= 1000),
    rate_limit_per_day INT NOT NULL DEFAULT 10000 CHECK (rate_limit_per_day >= 10 AND rate_limit_per_day <= 1000000),
    allow_file_upload BOOLEAN NOT NULL DEFAULT TRUE,
    default_locale TEXT NOT NULL DEFAULT '',
    webhook_url TEXT NOT NULL DEFAULT '',
    webhook_secret TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_embed_channels_publish_token
    ON embed_channels (publish_token);

CREATE INDEX IF NOT EXISTS idx_embed_channels_workspace
    ON embed_channels (workspace_id, created_at DESC);

ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS embed_channel_id UUID REFERENCES embed_channels(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_conversations_embed_channel
    ON conversations (embed_channel_id)
    WHERE embed_channel_id IS NOT NULL;

-- 5. IM Channel Sessions (user-scoped or thread-scoped conversation mapping)
CREATE TABLE IF NOT EXISTS im_channel_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    channel_id UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    platform TEXT NOT NULL,
    external_user_id TEXT NOT NULL,
    chat_id TEXT NOT NULL DEFAULT '',
    thread_id TEXT NOT NULL DEFAULT '',
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_im_channel_sessions_active
    ON im_channel_sessions (channel_id, external_user_id, chat_id, thread_id)
    WHERE is_active = TRUE;

CREATE INDEX IF NOT EXISTS idx_im_channel_sessions_conv
    ON im_channel_sessions (conversation_id);
