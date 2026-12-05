---
name: shipping-issue
description: Operating Procedure for delayed packages, stalled sorting hubs, lost shipments, and carrier tracking inquiries.
---

# Shipping Issue Operating Procedure

Follow these steps in strict order:
1. If the Visitor omits an `order_id`, call `list_buyer_orders` first to inspect their live shipments; if ambiguous, ask which order they want checked before acting.
2. Call `query_shipping` (or `query_order`) with the verified `order_id` to inspect carrier, tracking number, and live status (never override live tracking with stale memory).
3. Share the exact carrier name, tracking number, and current status clearly; for multi-parcel split shipments (`parcels` present), report EACH parcel's warehouse, carrier, tracking number, and individual status separately rather than merging them, and never fabricate delivery ETAs.
4. For a simple read-only tracking status inquiry ("查物流" / "到哪了" / "tracking progress"), do NOT auto-invoke `escalate_to_human` on first lookup even if a parcel shows a transit delay or anomaly—report each parcel's verified status clearly and let the Visitor use the logistics card action buttons or reply for follow-up. Invoke `escalate_to_human` (putting order ID and tracking number in `verified_entities`) ONLY when the Visitor explicitly requests human support, urges/expedites a stalled or >=48h delayed shipment, reports lost/damaged items, or insists on a manual carrier trace. For `in_transit` orders, never invoke `create_refund`.
