-- name: SeedAgentProfile :exec
INSERT INTO agent_profiles (
    workspace_id, slug, name, description, skill_group_slug, system_prompt,
    allowed_tools, kb_categories, skill_slugs, handoff_triggers,
    max_turns_before_handoff, is_default, enabled, memory_enabled
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
ON CONFLICT (workspace_id, slug) DO NOTHING;

-- name: ListAgentProfiles :many
SELECT id, workspace_id, slug, name, description, skill_group_slug, system_prompt,
       allowed_tools, kb_categories, skill_slugs, handoff_triggers,
       max_turns_before_handoff, is_default, enabled, created_at, updated_at, memory_enabled
FROM agent_profiles
WHERE workspace_id = $1
ORDER BY is_default DESC, slug ASC;

-- name: GetAgentProfileByID :one
SELECT id, workspace_id, slug, name, description, skill_group_slug, system_prompt,
       allowed_tools, kb_categories, skill_slugs, handoff_triggers,
       max_turns_before_handoff, is_default, enabled, created_at, updated_at, memory_enabled
FROM agent_profiles
WHERE id = $1 AND workspace_id = $2;

-- name: ResolveAgentProfileBySkillGroup :one
SELECT id, workspace_id, slug, name, description, skill_group_slug, system_prompt,
       allowed_tools, kb_categories, skill_slugs, handoff_triggers,
       max_turns_before_handoff, is_default, enabled, created_at, updated_at, memory_enabled
FROM agent_profiles
WHERE workspace_id = $1 AND enabled = TRUE
  AND (skill_group_slug = $2 OR is_default = TRUE)
ORDER BY (skill_group_slug = $2) DESC, is_default DESC, updated_at DESC
LIMIT 1;

-- name: UpsertAgentProfile :one
INSERT INTO agent_profiles (
    workspace_id, slug, name, description, skill_group_slug, system_prompt,
    allowed_tools, kb_categories, skill_slugs, handoff_triggers,
    max_turns_before_handoff, is_default, enabled, updated_at, memory_enabled
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,now(),$14)
ON CONFLICT (workspace_id, slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    skill_group_slug = EXCLUDED.skill_group_slug,
    system_prompt = EXCLUDED.system_prompt,
    allowed_tools = EXCLUDED.allowed_tools,
    kb_categories = EXCLUDED.kb_categories,
    skill_slugs = EXCLUDED.skill_slugs,
    handoff_triggers = EXCLUDED.handoff_triggers,
    max_turns_before_handoff = EXCLUDED.max_turns_before_handoff,
    is_default = EXCLUDED.is_default,
    enabled = EXCLUDED.enabled,
    updated_at = now(),
    memory_enabled = EXCLUDED.memory_enabled
RETURNING id, workspace_id, slug, name, description, skill_group_slug, system_prompt,
          allowed_tools, kb_categories, skill_slugs, handoff_triggers,
          max_turns_before_handoff, is_default, enabled, created_at, updated_at, memory_enabled;

-- name: DeleteAgentProfile :execrows
DELETE FROM agent_profiles
WHERE id = $1 AND workspace_id = $2 AND is_default = FALSE;

-- name: SeedWorkspaceSkill :exec
INSERT INTO workspace_skills (workspace_id, slug, name, description, content, enabled, updated_by)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (workspace_id, slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    content = EXCLUDED.content,
    updated_at = now()
WHERE workspace_skills.updated_by = 'system';

-- name: ListWorkspaceSkills :many
SELECT id, workspace_id, slug, name, description, content, enabled, updated_by, created_at, updated_at
FROM workspace_skills
WHERE workspace_id = $1
ORDER BY slug ASC;

-- name: UpsertWorkspaceSkill :one
INSERT INTO workspace_skills (workspace_id, slug, name, description, content, enabled, updated_by, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,now())
ON CONFLICT (workspace_id, slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    content = EXCLUDED.content,
    enabled = EXCLUDED.enabled,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING id, workspace_id, slug, name, description, content, enabled, updated_by, created_at, updated_at;

-- name: DeleteWorkspaceSkill :execrows
DELETE FROM workspace_skills
WHERE id = $1 AND workspace_id = $2;
