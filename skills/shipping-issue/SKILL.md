---
name: shipping-issue
description: Operating Procedure for delayed packages, stalled sorting hubs, lost shipments, and carrier tracking inquiries.
---

# Shipping Issue Operating Procedure

Follow these steps in strict order:
1. If the Visitor omits an `order_id`, call `list_buyer_orders` first to inspect their live shipments; if ambiguous, ask which order they want checked before acting.
2. Call `query_shipping` (or `query_order`) with the verified `order_id` to inspect carrier, tracking number, and live status (never override live tracking with stale memory).
3. Share the exact carrier name, tracking number, and current status clearly; never fabricate delivery ETAs.
4. If the shipment has been stalled for >= 48 hours or shows a lost/damaged exception, explain that a carrier trace is needed and invoke `escalate_to_human` with the tracking number in `verified_entities`. For `in_transit` orders, do not invoke `create_refund`.
