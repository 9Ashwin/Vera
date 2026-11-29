-- Rollback Migration 000014

DROP INDEX IF EXISTS idx_visitor_activities_ws_visitor;
DROP TABLE IF EXISTS visitor_activities;
DROP TABLE IF EXISTS visitor_insights;

ALTER TABLE conversations
    DROP COLUMN IF EXISTS context_cleared_at;
