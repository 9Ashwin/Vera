-- Restore transaction write tools on the seeded default profiles for rollback.
UPDATE agent_profiles
SET allowed_tools = allowed_tools || '["create_refund", "create_return", "request_invoice", "red_flush_invoice"]'::jsonb
WHERE slug IN ('default-concierge', 'after-sales-specialist', 'vip-concierge')
  AND jsonb_typeof(allowed_tools) = 'array'
  AND NOT (allowed_tools @> '["create_refund"]'::jsonb);
