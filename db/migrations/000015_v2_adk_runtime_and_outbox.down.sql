-- Rollback Migration 000015: Vera 2.0 ADK-Native Runtime & Channel Outbox

DROP TABLE IF EXISTS channel_sync_cursors;

DROP INDEX IF EXISTS idx_channel_inbound_dedup_received_at;
DROP TABLE IF EXISTS channel_inbound_dedup;

DROP INDEX IF EXISTS idx_channel_message_outbox_workspace_status;
DROP INDEX IF EXISTS idx_channel_message_outbox_dispatch;
DROP TABLE IF EXISTS channel_message_outbox;

ALTER TABLE channels
    DROP CONSTRAINT IF EXISTS channels_kind_check;

ALTER TABLE channels
    ADD CONSTRAINT channels_kind_check
    CHECK (kind IN ('web_widget', 'wecom', 'feishu', 'wechat_mp', 'webhook'));

DROP TABLE IF EXISTS adk_runtime_fences;

DROP INDEX IF EXISTS idx_adk_memories_event_dedup;
DROP INDEX IF EXISTS idx_adk_memories_app_user_ts;
DROP TABLE IF EXISTS adk_memories;

DROP TABLE IF EXISTS adk_artifacts;

DROP TABLE IF EXISTS adk_user_states;
DROP TABLE IF EXISTS adk_app_states;

DROP INDEX IF EXISTS idx_adk_events_session_ts_seq;
DROP TABLE IF EXISTS adk_events;

DROP INDEX IF EXISTS idx_adk_sessions_conversation;
DROP INDEX IF EXISTS idx_adk_sessions_app_user_updated;
DROP TABLE IF EXISTS adk_sessions;
