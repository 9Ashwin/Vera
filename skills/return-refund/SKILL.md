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
5. For damaged, missing-item, or suspected-used complaints (even when explaining that man-made damage or expired claims do not qualify for self-service returns):
   - Open with 1 sincere empathy sentence AND clearly state the 48-hour evidence rule (请保留外包装面单照片与完整一镜到底开箱/破损视频或照片，以备专员核验).
6. Whenever invoking `escalate_to_human` on an order complaint or after looking up orders, ALWAYS echo the exact verified `order_id` plus 1 concise sentence summarizing return/warranty eligibility or shipping cost rules — never send a bare handoff reply that drops `order_id`.
7. Never promise instant funds arrival or extra compensation outside official policy.
