CREATE TABLE IF NOT EXISTS skill_groups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    priority_weight INT NOT NULL DEFAULT 10,
    auto_route_keywords JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, slug)
);

ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS skill_group_slug TEXT NOT NULL DEFAULT 'general';

CREATE TABLE IF NOT EXISTS conversation_qa_reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    overall_score INT NOT NULL CHECK (overall_score BETWEEN 0 AND 100),
    policy_score INT NOT NULL DEFAULT 100 CHECK (policy_score BETWEEN 0 AND 100),
    safety_score INT NOT NULL DEFAULT 100 CHECK (safety_score BETWEEN 0 AND 100),
    etiquette_score INT NOT NULL DEFAULT 100 CHECK (etiquette_score BETWEEN 0 AND 100),
    resolution_score INT NOT NULL DEFAULT 100 CHECK (resolution_score BETWEEN 0 AND 100),
    promise_fulfilled BOOLEAN NOT NULL DEFAULT TRUE,
    risk_flags JSONB NOT NULL DEFAULT '[]'::jsonb,
    summary TEXT NOT NULL DEFAULT '',
    coaching_tip TEXT NOT NULL DEFAULT '',
    reviewer_status TEXT NOT NULL DEFAULT 'auto' CHECK (reviewer_status IN ('auto', 'flagged', 'reviewed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, conversation_id)
);

CREATE INDEX IF NOT EXISTS idx_qa_reports_ws_created
    ON conversation_qa_reports(workspace_id, created_at DESC);

CREATE TABLE IF NOT EXISTS knowledge_mining_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    question TEXT NOT NULL,
    source_kind TEXT NOT NULL DEFAULT 'thumbs_down' CHECK (source_kind IN ('thumbs_down', 'deflection', 'handoff_gap')),
    sample_reply TEXT NOT NULL DEFAULT '',
    ask_count INT NOT NULL DEFAULT 1,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'adopted', 'ignored')),
    adopted_doc_id UUID REFERENCES knowledge_docs(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workspace_id, question)
);

CREATE INDEX IF NOT EXISTS idx_knowledge_mining_ws_status
    ON knowledge_mining_items(workspace_id, status, ask_count DESC);

CREATE TABLE IF NOT EXISTS api_tool_groups (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    base_url TEXT NOT NULL,
    auth_kind TEXT NOT NULL DEFAULT 'none' CHECK (auth_kind IN ('none', 'bearer', 'hmac_sha256')),
    auth_header TEXT NOT NULL DEFAULT 'Authorization',
    auth_secret TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_api_tool_groups_ws
    ON api_tool_groups(workspace_id, created_at DESC);
