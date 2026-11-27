CREATE TABLE tickets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    visitor_id UUID REFERENCES visitors(id) ON DELETE SET NULL,
    unique_key TEXT,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'general'
        CHECK (category IN ('refund', 'shipping', 'invoice', 'complaint', 'general')),
    priority TEXT NOT NULL DEFAULT 'normal'
        CHECK (priority IN ('low', 'normal', 'urgent', 'critical')),
    status TEXT NOT NULL DEFAULT 'open'
        CHECK (status IN ('submitted', 'open', 'in_progress', 'on_hold', 'resolved')),
    assignee_id UUID REFERENCES operators(id) ON DELETE SET NULL,
    created_by_operator_id UUID REFERENCES operators(id) ON DELETE SET NULL,
    sla_due_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    urge_count INT NOT NULL DEFAULT 0,
    last_urged_at TIMESTAMPTZ,
    custom_fields JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    resolved_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX idx_tickets_workspace_unique_key
    ON tickets (workspace_id, unique_key)
    WHERE unique_key IS NOT NULL AND unique_key <> '';
CREATE INDEX idx_tickets_workspace_status ON tickets (workspace_id, status, priority, created_at DESC);
CREATE INDEX idx_tickets_conversation ON tickets (conversation_id) WHERE conversation_id IS NOT NULL;

CREATE TABLE ticket_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('operator', 'visitor', 'assistant', 'system')),
    actor_id TEXT NOT NULL DEFAULT '',
    event_type TEXT NOT NULL
        CHECK (event_type IN ('created', 'claimed', 'transferred', 'replied', 'status_changed', 'urged', 'resolved')),
    body TEXT NOT NULL DEFAULT '',
    metadata JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_ticket_events_ticket_created ON ticket_events (ticket_id, created_at ASC);

CREATE TABLE fallback_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    match_mode TEXT NOT NULL DEFAULT 'part' CHECK (match_mode IN ('all', 'part')),
    keywords TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    response_text TEXT NOT NULL,
    menu_options JSONB NOT NULL DEFAULT '[]'::JSONB,
    escalate_to_human BOOLEAN NOT NULL DEFAULT FALSE,
    priority INT NOT NULL DEFAULT 100,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    hit_count BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, name)
);
CREATE INDEX idx_fallback_rules_workspace_priority ON fallback_rules (workspace_id, enabled, priority ASC);

CREATE TABLE message_feedback (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    message_id UUID NOT NULL REFERENCES messages(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    rating TEXT NOT NULL CHECK (rating IN ('up', 'down')),
    reason TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'reviewed', 'resolved')),
    reviewed_by UUID REFERENCES operators(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (message_id)
);
CREATE INDEX idx_message_feedback_workspace_rating ON message_feedback (workspace_id, rating, status, created_at DESC);
