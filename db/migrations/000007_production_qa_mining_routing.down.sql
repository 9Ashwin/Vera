DROP TABLE IF EXISTS api_tool_groups;
DROP TABLE IF EXISTS knowledge_mining_items;
DROP TABLE IF EXISTS conversation_qa_reports;
ALTER TABLE conversations DROP COLUMN IF EXISTS skill_group_slug;
DROP TABLE IF EXISTS skill_groups;
