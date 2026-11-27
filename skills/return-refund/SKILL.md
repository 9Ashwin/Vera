---
name: return-refund
description: Operating Procedure for handling e-commerce return and refund requests, including 7-day policy checks, ownership verification, and two-tier Confirmation vs Approval rules.
---

# Return & Refund Operating Procedure

Follow these steps in strict order:
1. Verify the order using `query_order` before discussing refund eligibility.
2. Confirm the order status is `delivered` and within 7 days of delivery (unless damaged on arrival, which requires Operator escalation).
3. If the order is past the 7-day no-reason window, politely explain the policy and offer `escalate_to_human` only if the Visitor reports a quality defect or insists on manual review.
4. For eligible refunds:
   - Amount <= 500 CNY: call `create_refund` (the system will pause for Visitor `Confirmation` card).
   - Amount > 500 CNY: call `create_refund` (the system will pause and route to Operator `Approval`).
5. Never promise instant funds arrival or extra compensation outside official policy.
