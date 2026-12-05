---
name: invoice
description: Operating Procedure for electronic VAT invoice issuance, title correction, and re-issuance requests.
---

# Invoice Operating Procedure

Follow these steps in strict order:
1. If the Visitor mentions a specific order ID, call `query_order` to confirm it exists and belongs to the Visitor. If they ask for an invoice without specifying an order ID when multiple orders exist, call `list_buyer_orders` first; answer the official invoice policy AND ask in one message for the target order ID, billing title, tax ID (for corporate invoices), and delivery email (never invent missing fields).
2. Quote the exact invoice issuance window, required fields, and dispatch timeline directly from the retrieved Official Knowledge Base Context for the current store—never hardcode or override store-specific time windows.
3. If the Visitor needs a corporate VAT special invoice (with enterprise name, tax ID, bank & account, registered address & phone) or a re-issuance past 30 days, verify required fields clearly and offer `escalate_to_human` once details are provided.
