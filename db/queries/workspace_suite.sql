-- Workspace suite: Attachments, Settings, Channels, Visitor Memories, Automation Rules, Workspaces

-- name: CreateAttachment :one
INSERT INTO attachments (
    workspace_id, conversation_id, uploader_type, uploader_id,
    filename, mime_type, size_bytes, storage_path, analysis_text
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, workspace_id, conversation_id, uploader_type, uploader_id,
          filename, mime_type, size_bytes, storage_path, analysis_text, created_at;

-- name: GetAttachmentByID :one
SELECT id, workspace_id, conversation_id, uploader_type, uploader_id,
       filename, mime_type, size_bytes, storage_path, analysis_text, created_at
FROM attachments
WHERE id = $1;

-- name: UpdateAttachmentAnalysis :exec
UPDATE attachments
SET analysis_text = $2
WHERE id = $1 AND workspace_id = $3;

-- name: UpsertWorkspaceSettings :one
INSERT INTO workspace_settings (
    workspace_id, brand_name, primary_color, welcome_message, quick_prompts,
    refund_auto_limit_cny, system_prompt, primary_model, vision_model, embedding_model,
    llm_base_url, llm_api_key, widget_enabled, widget_position, mcp_servers, bot_avatar_url,
    working_hours_enabled, working_timezone, working_hours, off_hours_message, auto_assign_enabled,
    memory_mode, memory_extract_delay_seconds, memory_vector_recall, memory_instructions,
    pii_masking_enabled, sensitive_words, approval_timeout_minutes, semantic_cache_enabled,
    daily_token_quota, visitor_daily_turn_quota, updated_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16,
    $17, $18, $19, $20, $21, $22, $23, $24, $25, $26, $27, $28, $29, $30, $31, NOW()
)
ON CONFLICT (workspace_id) DO UPDATE SET
    brand_name = EXCLUDED.brand_name,
    primary_color = EXCLUDED.primary_color,
    welcome_message = EXCLUDED.welcome_message,
    quick_prompts = EXCLUDED.quick_prompts,
    refund_auto_limit_cny = EXCLUDED.refund_auto_limit_cny,
    system_prompt = EXCLUDED.system_prompt,
    primary_model = EXCLUDED.primary_model,
    vision_model = EXCLUDED.vision_model,
    embedding_model = EXCLUDED.embedding_model,
    llm_base_url = EXCLUDED.llm_base_url,
    llm_api_key = CASE WHEN EXCLUDED.llm_api_key = '' THEN workspace_settings.llm_api_key ELSE EXCLUDED.llm_api_key END,
    widget_enabled = EXCLUDED.widget_enabled,
    widget_position = EXCLUDED.widget_position,
    mcp_servers = EXCLUDED.mcp_servers,
    bot_avatar_url = EXCLUDED.bot_avatar_url,
    working_hours_enabled = EXCLUDED.working_hours_enabled,
    working_timezone = EXCLUDED.working_timezone,
    working_hours = EXCLUDED.working_hours,
    off_hours_message = EXCLUDED.off_hours_message,
    auto_assign_enabled = EXCLUDED.auto_assign_enabled,
    memory_mode = EXCLUDED.memory_mode,
    memory_extract_delay_seconds = EXCLUDED.memory_extract_delay_seconds,
    memory_vector_recall = EXCLUDED.memory_vector_recall,
    memory_instructions = EXCLUDED.memory_instructions,
    pii_masking_enabled = EXCLUDED.pii_masking_enabled,
    sensitive_words = EXCLUDED.sensitive_words,
    approval_timeout_minutes = EXCLUDED.approval_timeout_minutes,
    semantic_cache_enabled = EXCLUDED.semantic_cache_enabled,
    daily_token_quota = EXCLUDED.daily_token_quota,
    visitor_daily_turn_quota = EXCLUDED.visitor_daily_turn_quota,
    updated_at = NOW()
RETURNING workspace_id, brand_name, primary_color, welcome_message, quick_prompts,
          refund_auto_limit_cny, system_prompt, primary_model, vision_model, embedding_model,
          llm_base_url, llm_api_key, widget_enabled, widget_position, mcp_servers, updated_at, bot_avatar_url,
          working_hours_enabled, working_timezone, working_hours, off_hours_message, auto_assign_enabled,
          memory_mode, memory_extract_delay_seconds, memory_vector_recall, memory_instructions,
          pii_masking_enabled, sensitive_words, approval_timeout_minutes, semantic_cache_enabled,
          kb_generation, daily_token_quota, visitor_daily_turn_quota;

-- name: GetWorkspaceSettings :one
SELECT workspace_id, brand_name, primary_color, welcome_message, quick_prompts,
       refund_auto_limit_cny, system_prompt, primary_model, vision_model, embedding_model,
       llm_base_url, llm_api_key, widget_enabled, widget_position, mcp_servers, updated_at, bot_avatar_url,
       working_hours_enabled, working_timezone, working_hours, off_hours_message, auto_assign_enabled,
       memory_mode, memory_extract_delay_seconds, memory_vector_recall, memory_instructions,
       pii_masking_enabled, sensitive_words, approval_timeout_minutes, semantic_cache_enabled,
       kb_generation, daily_token_quota, visitor_daily_turn_quota
FROM workspace_settings
WHERE workspace_id = $1;

-- name: BumpWorkspaceKBGeneration :one
UPDATE workspace_settings
SET kb_generation = kb_generation + 1,
    updated_at = NOW()
WHERE workspace_id = $1
RETURNING kb_generation;

-- name: GetOperatorProfile :one
SELECT id, workspace_id, email, name, role, avatar_url, status, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id
FROM operators
WHERE id = $1;

-- name: UpdateOperatorProfile :one
UPDATE operators
SET name = $2, avatar_url = $3, status = $4, updated_at = NOW()
WHERE id = $1
RETURNING id, workspace_id, email, name, role, avatar_url, status, max_concurrent_chats, skill_groups, wecom_userid, feishu_open_id;

-- name: CreateChannel :one
INSERT INTO channels (workspace_id, kind, name, status, config, webhook_secret)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at;

-- name: ListChannelsByWorkspace :many
SELECT id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at
FROM channels
WHERE workspace_id = $1
ORDER BY created_at DESC;

-- name: GetChannelByID :one
SELECT id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at
FROM channels
WHERE id = $1;

-- name: UpdateChannel :one
UPDATE channels
SET name = $3, status = $4, config = $5, updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, kind, name, status, config, webhook_secret, last_event_at, created_at, updated_at;

-- name: TouchChannelEvent :exec
UPDATE channels SET last_event_at = NOW(), updated_at = NOW() WHERE id = $1;

-- name: DeleteChannel :execrows
DELETE FROM channels WHERE id = $1 AND workspace_id = $2;

-- name: UpdateConversationChannelKind :exec
UPDATE conversations SET channel_kind = $2, updated_at = NOW() WHERE id = $1;

-- name: ListAutomationRules :many
SELECT id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
       enabled, last_run_at, last_status, last_summary, created_at, updated_at,
       event_trigger, conditions, actions
FROM automation_rules
WHERE workspace_id = $1
ORDER BY created_at ASC;

-- name: ListAllEnabledAutomationRules :many
SELECT id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
       enabled, last_run_at, last_status, last_summary, created_at, updated_at,
       event_trigger, conditions, actions
FROM automation_rules
WHERE enabled = TRUE
  AND trigger_kind <> 'event_rule'
ORDER BY created_at ASC;

-- name: UpsertAutomationRule :one
INSERT INTO automation_rules (workspace_id, name, trigger_kind, schedule_label, interval_minutes, config, enabled, event_trigger, conditions, actions)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
          enabled, last_run_at, last_status, last_summary, created_at, updated_at,
          event_trigger, conditions, actions;

-- name: ToggleAutomationRule :one
UPDATE automation_rules
SET enabled = $3, updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
          enabled, last_run_at, last_status, last_summary, created_at, updated_at,
          event_trigger, conditions, actions;

-- name: RecordAutomationRun :one
UPDATE automation_rules
SET last_run_at = NOW(), last_status = $3, last_summary = $4, updated_at = NOW()
WHERE id = $1 AND workspace_id = $2
RETURNING id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
          enabled, last_run_at, last_status, last_summary, created_at, updated_at,
          event_trigger, conditions, actions;

-- name: GetAutomationRuleByID :one
SELECT id, workspace_id, name, trigger_kind, schedule_label, interval_minutes, config,
       enabled, last_run_at, last_status, last_summary, created_at, updated_at,
       event_trigger, conditions, actions
FROM automation_rules
WHERE id = $1 AND workspace_id = $2;

-- name: ListWorkspacesForOperator :many
SELECT w.id, w.slug, w.name, ow.role, w.created_at
FROM workspaces w
JOIN operator_workspaces ow ON ow.workspace_id = w.id
WHERE ow.operator_id = $1
ORDER BY w.created_at ASC;

-- name: AddOperatorWorkspace :exec
INSERT INTO operator_workspaces (operator_id, workspace_id, role)
VALUES ($1, $2, $3)
ON CONFLICT (operator_id, workspace_id) DO UPDATE SET role = EXCLUDED.role;

-- name: GetOperatorWorkspaceRole :one
SELECT role FROM operator_workspaces
WHERE operator_id = $1 AND workspace_id = $2;

-- name: GetWorkspaceByID :one
SELECT id, slug, name, created_at, updated_at
FROM workspaces
WHERE id = $1;

-- name: ListAllWorkspaces :many
SELECT id, slug, name, created_at, updated_at
FROM workspaces
ORDER BY created_at ASC;

-- name: CountTicketSLAScan :one
SELECT
    COUNT(*) FILTER (WHERE status IN ('open', 'in_progress'))::bigint AS open_count,
    COUNT(*) FILTER (WHERE status IN ('open', 'in_progress') AND sla_due_at < NOW() + INTERVAL '30 minutes')::bigint AS urgent_count
FROM tickets
WHERE workspace_id = $1;

-- name: EscalateNearBreachTickets :exec
UPDATE tickets
SET priority = 'urgent', updated_at = NOW()
WHERE workspace_id = $1
  AND status IN ('open', 'in_progress')
  AND sla_due_at < NOW() + INTERVAL '30 minutes';

-- name: ResolveIdleAIConversations :execrows
UPDATE conversations
SET status = 'resolved', updated_at = NOW()
WHERE workspace_id = $1
  AND status = 'ai_handling'
  AND updated_at < NOW() - INTERVAL '24 hours';
