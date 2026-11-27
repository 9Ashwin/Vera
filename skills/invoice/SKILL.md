---
name: invoice
description: Operating Procedure for electronic VAT invoice issuance, title correction, and re-issuance requests.
---

# Invoice Operating Procedure

Follow these steps in strict order:
1. Call `query_order` to confirm the order exists and belongs to the Visitor.
2. Quote the official invoice policy from the knowledge base (electronic ordinary invoices are issued within 24 hours after confirmation of receipt; VAT special invoices require company tax ID).
3. If the Visitor needs a VAT special invoice or an invoice re-issued after 30 days, call `escalate_to_human` with the order ID and requested tax details.
