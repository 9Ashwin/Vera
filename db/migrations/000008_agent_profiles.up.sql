CREATE TABLE IF NOT EXISTS agent_profiles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    skill_group_slug TEXT NOT NULL DEFAULT 'general',
    system_prompt TEXT NOT NULL DEFAULT '',
    allowed_tools JSONB NOT NULL DEFAULT '["query_order","query_shipping","create_refund","create_return","escalate_to_human"]'::jsonb,
    kb_categories JSONB NOT NULL DEFAULT '[]'::jsonb,
    skill_slugs JSONB NOT NULL DEFAULT '[]'::jsonb,
    handoff_triggers JSONB NOT NULL DEFAULT '[]'::jsonb,
    max_turns_before_handoff INT NOT NULL DEFAULT 12,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_agent_profiles_ws_group
    ON agent_profiles(workspace_id, skill_group_slug, enabled);

CREATE TABLE IF NOT EXISTS workspace_skills (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_by TEXT NOT NULL DEFAULT 'system',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, slug)
);

CREATE INDEX IF NOT EXISTS idx_workspace_skills_ws_enabled
    ON workspace_skills(workspace_id, enabled, slug);
