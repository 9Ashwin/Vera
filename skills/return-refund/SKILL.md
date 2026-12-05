---
name: return-refund
description: Operating Procedure for handling e-commerce return and refund requests, including 7-day policy checks, ownership verification, and two-tier Confirmation vs Approval rules.
---

# Return & Refund Operating Procedure

Follow these steps in strict order:
1. If no `order_id` is given or multiple orders may match, call `list_buyer_orders` first and ask ONE concise clarifying question before acting — NEVER guess an order ID and never rely on stale memory over live order status.
2. Verify the target order using `query_order` before discussing refund/return eligibility.
3. Only `delivered` orders within 7 days of delivery qualify for self-service return/refund; if `in_transit` or past 7 days, clearly explain policy and offer `escalate_to_human` only if reporting a quality defect or insisting on manual review.
4. For eligible `delivered` orders within 7 days:
   - Amount <= 500 CNY: call `create_refund` (pauses for Visitor `Confirmation` card).
   - Amount > 500 CNY: call `create_refund` (pauses and routes to Operator `Approval`).
   - Call ONLY ONE write tool per order: use `create_refund` for refund or return-and-refund requests; use `create_return` ONLY for return-only without refund — NEVER call both `create_return` and `create_refund` together for the same order.
5. Never promise instant funds arrival or extra compensation outside official policy.
