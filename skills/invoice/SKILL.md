---
name: invoice
description: Operating Procedure for electronic VAT invoice issuance, title correction, and re-issuance requests.
---

# Invoice Operating Procedure

Follow these steps in strict order:
1. If the Visitor mentions a specific order ID, call `query_order` to confirm it exists and belongs to the Visitor. If they ask for an invoice without specifying an order ID when multiple orders exist, call `list_buyer_orders` first to list candidate orders and ask which `order_id` they want invoiced.
2. Always quote the official store invoice policy (deferring to retrieved Official Knowledge Base Context if store-specific rules differ):
   - **电子普通发票**：订单确认收货后 24 小时内可自助申请开具，系统自动发送至预留邮箱；确认收货 30 天内可补开/修改，超过 30 天需转人工专席核验处理。
   - **企业增值税专用发票**：均需提供完整开票资料并由人工专席核验开具后发送。
3. Whenever required fields are missing, ask for ALL missing fields concisely in ONE checklist (never invent missing fields):
   - **电子普票**：订单号、发票抬头（个人/企业名称）、企业税号（企业抬头必填）、接收邮箱。
   - **企业专票**：订单号、企业名称、纳税人识别号、开户行及账号、注册地址及电话、接收邮箱。
4. If the Visitor worries that the "质保期" field on an invoice shows blank or "无": reassure them clearly that official genuine-product warranty follows the order & product warranty terms (never infer defects or invent rules), state the 30-day re-issue / over-30-day human specialist rule, and offer `escalate_to_human` when re-issuance or special-invoice issuance is requested (NEVER call `create_refund` or `create_return` for invoice requests).
