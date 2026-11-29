-- Desk Macros (one-click action sequences), Conversation Snooze & Tags,
-- Workspace Working Hours routing, and Declarative Event Automation Rules.

-- 1. Desk Macros (reusable ordered action sequences for Operators)
CREATE TABLE IF NOT EXISTS desk_macros (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    actions JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_desk_macros_ws
    ON desk_macros (workspace_id, slug);

-- 2. Conversation Snooze & Persistent Tags
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS snoozed_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS tags TEXT[] NOT NULL DEFAULT '{}'::text[];

CREATE INDEX IF NOT EXISTS idx_conversations_snoozed_until
    ON conversations (snoozed_until)
    WHERE snoozed_until IS NOT NULL;

-- 3. Workspace Working Hours configuration for off-hours routing
ALTER TABLE workspace_settings
    ADD COLUMN IF NOT EXISTS working_hours_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS working_timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    ADD COLUMN IF NOT EXISTS working_hours JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS off_hours_message TEXT NOT NULL DEFAULT '';

-- 4. Declarative Event Automation Rules (Event -> Conditions -> Actions)
ALTER TABLE automation_rules
    DROP CONSTRAINT IF EXISTS automation_rules_trigger_kind_check;

ALTER TABLE automation_rules
    ADD CONSTRAINT automation_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'ticket_sla_warn',
        'idle_conversation_close',
        'eval_daily_regression',
        'shipping_anomaly_notify',
        'event_rule'
    ));

ALTER TABLE automation_rules
    ADD COLUMN IF NOT EXISTS event_trigger TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS conditions JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS actions JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE INDEX IF NOT EXISTS idx_automation_rules_event
    ON automation_rules (workspace_id, event_trigger)
    WHERE enabled = TRUE AND trigger_kind = 'event_rule';
