-- Restore policy-gated transactional tools to concierge, after-sales, and VIP profiles.
-- pre-sales-advisor remains strictly read-only. Every write tool is enforced deterministically
-- by internal/policy (ownership, preconditions, two-tier Confirmation/Approval, and idempotency ledger).
UPDATE agent_profiles
SET allowed_tools = (
    SELECT jsonb_agg(DISTINCT tool_name)
    FROM (
        SELECT jsonb_array_elements_text(allowed_tools) AS tool_name
        UNION ALL
        SELECT unnest(ARRAY['create_refund', 'create_return', 'request_invoice', 'red_flush_invoice'])
    ) AS merged
)
WHERE slug IN ('default-concierge', 'after-sales-specialist', 'vip-concierge')
  AND jsonb_typeof(allowed_tools) = 'array';
