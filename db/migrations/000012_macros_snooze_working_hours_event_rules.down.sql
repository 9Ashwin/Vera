-- Rollback Migration 000012

DROP INDEX IF EXISTS idx_automation_rules_event;
ALTER TABLE automation_rules
    DROP COLUMN IF EXISTS actions,
    DROP COLUMN IF EXISTS conditions,
    DROP COLUMN IF EXISTS event_trigger;

DELETE FROM automation_rules WHERE trigger_kind = 'event_rule';
ALTER TABLE automation_rules
    DROP CONSTRAINT IF EXISTS automation_rules_trigger_kind_check;
ALTER TABLE automation_rules
    ADD CONSTRAINT automation_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'ticket_sla_warn',
        'idle_conversation_close',
        'eval_daily_regression',
        'shipping_anomaly_notify'
    ));

ALTER TABLE workspace_settings
    DROP COLUMN IF EXISTS off_hours_message,
    DROP COLUMN IF EXISTS working_hours,
    DROP COLUMN IF EXISTS working_timezone,
    DROP COLUMN IF EXISTS working_hours_enabled;

DROP INDEX IF EXISTS idx_conversations_snoozed_until;
ALTER TABLE conversations
    DROP COLUMN IF EXISTS tags,
    DROP COLUMN IF EXISTS snoozed_until;

DROP INDEX IF EXISTS idx_desk_macros_ws;
DROP TABLE IF EXISTS desk_macros;
