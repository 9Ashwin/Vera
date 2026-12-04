-- Rollback Migration 000016: Embed Channels, Operator/Skill-Group IM Routing, and IM Thread Sessions

DROP INDEX IF EXISTS idx_im_channel_sessions_conv;
DROP INDEX IF EXISTS idx_im_channel_sessions_active;
DROP TABLE IF EXISTS im_channel_sessions;

DROP INDEX IF EXISTS idx_conversations_embed_channel;
ALTER TABLE conversations DROP COLUMN IF EXISTS embed_channel_id;

DROP INDEX IF EXISTS idx_embed_channels_workspace;
DROP INDEX IF EXISTS idx_embed_channels_publish_token;
DROP TABLE IF EXISTS embed_channels;

ALTER TABLE channels DROP CONSTRAINT IF EXISTS channels_kind_check;
ALTER TABLE channels
    ADD CONSTRAINT channels_kind_check
    CHECK (kind IN ('web_widget', 'wecom', 'wecom_kf', 'feishu', 'wechat_mp', 'webhook'));

ALTER TABLE skill_groups
    DROP COLUMN IF EXISTS default_feishu_open_id,
    DROP COLUMN IF EXISTS default_wecom_userid;

ALTER TABLE operators
    DROP COLUMN IF EXISTS feishu_open_id,
    DROP COLUMN IF EXISTS wecom_userid;
