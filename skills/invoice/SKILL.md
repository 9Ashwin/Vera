---
name: invoice
description: Operating Procedure for electronic VAT invoice issuance, title correction, and re-issuance requests.
---

# Invoice Operating Procedure

Follow these steps in strict order:
1. If the Visitor mentions a specific order ID, call `query_order` to confirm the order exists and belongs to the Visitor. If they ask a general invoice policy question without an order ID, answer the policy first and ask for their order ID, billing title, tax ID (for corporate invoices), and delivery email.
2. Quote the exact invoice issuance window, required fields (order number, billing title, tax ID, delivery email), and dispatch timeline directly from the retrieved Official Knowledge Base Context for the current store—never hardcode or override store-specific time windows.
3. If the Visitor needs a corporate VAT special invoice or an invoice re-issued past the self-service window, explain the required details clearly and offer `escalate_to_human` with the order ID and billing details.
