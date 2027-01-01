-- Default support profiles are read-only: transaction write tools remain
-- admin-configurable via explicit profile edits, but are removed from seeded defaults.
UPDATE agent_profiles
SET allowed_tools = COALESCE(
    (
        SELECT jsonb_agg(elem)
        FROM jsonb_array_elements(allowed_tools) AS elem
        WHERE elem #>> '{}' NOT IN ('create_refund', 'create_return', 'request_invoice', 'red_flush_invoice')
    ),
    '[]'::jsonb
)
WHERE slug IN ('default-concierge', 'after-sales-specialist', 'vip-concierge')
  AND jsonb_typeof(allowed_tools) = 'array';
