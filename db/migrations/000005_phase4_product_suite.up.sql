-- Phase 4: Complete Product Suite (Multimodal Attachments, Hybrid Knowledge, Settings, Widget, Channels, Memory, Automation, Multi-Workspace)

-- 1. Knowledge category, file type, version history & pgvector cosine index
ALTER TABLE knowledge_docs
    ADD COLUMN IF NOT EXISTS category TEXT NOT NULL DEFAULT '通用政策',
    ADD COLUMN IF NOT EXISTS file_type TEXT NOT NULL DEFAULT 'markdown';

CREATE TABLE IF NOT EXISTS knowledge_doc_revisions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    doc_id UUID NOT NULL REFERENCES knowledge_docs(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    category TEXT NOT NULL DEFAULT '通用政策',
    content TEXT NOT NULL,
    saved_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_knowledge_doc_revisions_doc ON knowledge_doc_revisions (doc_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_knowledge_chunks_embedding
    ON knowledge_chunks
    USING hnsw (embedding vector_cosine_ops);

-- 2. Multimodal attachments (visitor images / claim evidence)
CREATE TABLE IF NOT EXISTS attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations(id) ON DELETE SET NULL,
    uploader_type TEXT NOT NULL CHECK (uploader_type IN ('visitor', 'operator', 'channel')),
    uploader_id TEXT NOT NULL DEFAULT '',
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL DEFAULT 0,
    storage_path TEXT NOT NULL,
    analysis_text TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_attachments_workspace_conv ON attachments (workspace_id, conversation_id, created_at DESC);

-- 3. Visual workspace settings (models, refund threshold, prompt, embed widget, MCP tools)
CREATE TABLE IF NOT EXISTS workspace_settings (
    workspace_id UUID PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    brand_name TEXT NOT NULL DEFAULT 'RelayDesk 智能客服',
    primary_color TEXT NOT NULL DEFAULT '#4F46E5',
    welcome_message TEXT NOT NULL DEFAULT '您好！有什么可以帮您？可以直接查订单、咨询政策或发送商品照片办理售后。',
    quick_prompts JSONB NOT NULL DEFAULT '["退货运费险怎么赔付？","商品破损怎么理赔？","七天无理由退货条件是什么？","如何补开电子发票？"]'::JSONB,
    refund_auto_limit_cny INT NOT NULL DEFAULT 500,
    system_prompt TEXT NOT NULL DEFAULT '',
    primary_model TEXT NOT NULL DEFAULT '',
    vision_model TEXT NOT NULL DEFAULT '',
    embedding_model TEXT NOT NULL DEFAULT '',
    llm_base_url TEXT NOT NULL DEFAULT '',
    llm_api_key TEXT NOT NULL DEFAULT '',
    widget_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    widget_position TEXT NOT NULL DEFAULT 'bottom-right' CHECK (widget_position IN ('bottom-right', 'bottom-left')),
    mcp_servers JSONB NOT NULL DEFAULT '[]'::JSONB,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 4. Multi-channel integrations (embed widget, WeCom, Feishu, WeChat MP, generic webhook)
CREATE TABLE IF NOT EXISTS channels (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('web_widget', 'wecom', 'feishu', 'wechat_mp', 'webhook')),
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused')),
    config JSONB NOT NULL DEFAULT '{}'::JSONB,
    webhook_secret TEXT NOT NULL DEFAULT '',
    last_event_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_channels_workspace ON channels (workspace_id, created_at DESC);

ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS channel_kind TEXT NOT NULL DEFAULT 'web';

-- 5. Cross-session visitor long-term memories
CREATE TABLE IF NOT EXISTS visitor_memories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    visitor_id UUID NOT NULL REFERENCES visitors(id) ON DELETE CASCADE,
    category TEXT NOT NULL DEFAULT 'fact' CHECK (category IN ('preference', 'fact', 'invoice', 'risk')),
    content TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'auto' CHECK (source IN ('auto', 'operator')),
    confidence DOUBLE PRECISION NOT NULL DEFAULT 1.0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_visitor_memories_visitor ON visitor_memories (workspace_id, visitor_id, updated_at DESC);

-- 6. Scheduled automation & proactive rules
CREATE TABLE IF NOT EXISTS automation_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    trigger_kind TEXT NOT NULL CHECK (trigger_kind IN ('ticket_sla_warn', 'idle_conversation_close', 'eval_daily_regression', 'shipping_anomaly_notify')),
    schedule_label TEXT NOT NULL DEFAULT '每 15 分钟',
    interval_minutes INT NOT NULL DEFAULT 15,
    config JSONB NOT NULL DEFAULT '{}'::JSONB,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    last_run_at TIMESTAMPTZ,
    last_status TEXT NOT NULL DEFAULT '',
    last_summary TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_automation_rules_workspace ON automation_rules (workspace_id, created_at ASC);

-- 7. Multi-workspace operator memberships
CREATE TABLE IF NOT EXISTS operator_workspaces (
    operator_id UUID NOT NULL REFERENCES operators(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'operator' CHECK (role IN ('admin', 'operator', 'viewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (operator_id, workspace_id)
);

INSERT INTO operator_workspaces (operator_id, workspace_id, role)
SELECT id, workspace_id, role FROM operators
ON CONFLICT (operator_id, workspace_id) DO NOTHING;
