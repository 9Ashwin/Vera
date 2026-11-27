---
name: shipping-issue
description: Operating Procedure for delayed packages, stalled sorting hubs, lost shipments, and carrier tracking inquiries.
---

# Shipping Issue Operating Procedure

Follow these steps in strict order:
1. Call `query_shipping` with the Visitor's order_id to inspect carrier, tracking number, and exception notes.
2. Share the exact carrier name, tracking number, and current status clearly.
3. If the shipment has been stalled for >= 48 hours or shows a lost/damaged exception, explain that a carrier trace is needed and invoke `escalate_to_human` with the tracking number in `verified_entities`.
4. Never fabricate delivery dates or promise shipping fee refunds unless covered by official policy.
