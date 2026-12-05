-- name: SeedInventoryItem :exec
INSERT INTO commerce.inventory (
    sku, item_name, price_cny, available, warehouse,
    subtitle, description, category, image_url, specs_json, warranty_policy
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (sku) DO NOTHING;

-- name: UpsertInventoryMetadata :exec
UPDATE commerce.inventory
SET subtitle = COALESCE(NULLIF(subtitle, ''), $1),
    description = COALESCE(NULLIF(description, ''), $2),
    category = CASE WHEN category = '' OR (category = 'audio' AND $3::text <> 'audio') THEN $3 ELSE category END,
    image_url = COALESCE(NULLIF(image_url, ''), $4),
    specs_json = CASE WHEN specs_json = '[]'::jsonb THEN $5 ELSE specs_json END,
    warranty_policy = CASE WHEN warranty_policy = '' OR warranty_policy = '7天无理由退货 · 1年官方质保' THEN $6 ELSE warranty_policy END
WHERE sku = $7;

-- name: ListInventory :many
SELECT sku, item_name, price_cny, available, warehouse,
       subtitle, description, category, image_url, specs_json, warranty_policy, updated_at
FROM commerce.inventory
ORDER BY sku ASC;

-- name: GetInventoryBySKU :one
SELECT sku, item_name, price_cny, available, warehouse,
       subtitle, description, category, image_url, specs_json, warranty_policy, updated_at
FROM commerce.inventory
WHERE sku = $1;

-- name: GetInventoryForUpdate :one
SELECT sku, item_name, price_cny, available, warehouse,
       subtitle, description, category, image_url, specs_json, warranty_policy, updated_at
FROM commerce.inventory
WHERE sku = $1
FOR UPDATE;

-- name: DecrementInventoryStock :exec
UPDATE commerce.inventory
SET available = available - $1,
    updated_at = now()
WHERE sku = $2;

-- name: SeedOrder :exec
INSERT INTO commerce.orders (
    order_id, buyer_external_id, sku, item_name, amount_cny,
    subtotal_cny, coupon_discount_cny, balance_deducted_cny, shipping_fee_cny, cash_paid_cny,
    item_snapshot_json, fulfillment_state,
    status, delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
ON CONFLICT (order_id) DO NOTHING;

-- name: BackfillOrderSeedMetadata :exec
UPDATE commerce.orders
SET subtotal_cny = CASE WHEN subtotal_cny = 0 AND cash_paid_cny = 0 AND balance_deducted_cny = 0 THEN $1 ELSE subtotal_cny END,
    coupon_discount_cny = CASE WHEN subtotal_cny = 0 AND cash_paid_cny = 0 AND balance_deducted_cny = 0 THEN $2 ELSE coupon_discount_cny END,
    balance_deducted_cny = CASE WHEN subtotal_cny = 0 AND cash_paid_cny = 0 AND balance_deducted_cny = 0 THEN $3 ELSE balance_deducted_cny END,
    shipping_fee_cny = CASE WHEN subtotal_cny = 0 AND cash_paid_cny = 0 AND balance_deducted_cny = 0 THEN $4 ELSE shipping_fee_cny END,
    cash_paid_cny = CASE WHEN subtotal_cny = 0 AND cash_paid_cny = 0 AND balance_deducted_cny = 0 THEN $5 ELSE cash_paid_cny END,
    item_snapshot_json = CASE WHEN item_snapshot_json = '{}'::jsonb THEN $6 ELSE item_snapshot_json END,
    fulfillment_state = CASE WHEN fulfillment_state = 'normal' AND $7::text <> 'normal' THEN $7 ELSE fulfillment_state END
WHERE order_id = $8;

-- name: CreateOrder :exec
INSERT INTO commerce.orders (
    order_id, buyer_external_id, sku, item_name, amount_cny,
    subtotal_cny, coupon_discount_cny, balance_deducted_cny, shipping_fee_cny, cash_paid_cny,
    item_snapshot_json, fulfillment_state,
    status, delivered_at, carrier, tracking_no, shipping_address, shipping_note
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18);

-- name: ListOrders :many
SELECT order_id, buyer_external_id, sku, item_name, amount_cny,
       subtotal_cny, coupon_discount_cny, balance_deducted_cny, shipping_fee_cny, cash_paid_cny,
       item_snapshot_json, fulfillment_state,
       status, delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
FROM commerce.orders
WHERE ($1::text = '' OR buyer_external_id = $1)
ORDER BY created_at DESC, order_id ASC;

-- name: GetOrder :one
SELECT order_id, buyer_external_id, sku, item_name, amount_cny,
       subtotal_cny, coupon_discount_cny, balance_deducted_cny, shipping_fee_cny, cash_paid_cny,
       item_snapshot_json, fulfillment_state,
       status, delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
FROM commerce.orders
WHERE order_id = $1;

-- name: GetOrderForUpdate :one
SELECT order_id, buyer_external_id, item_name, amount_cny,
       subtotal_cny, coupon_discount_cny, balance_deducted_cny, shipping_fee_cny, cash_paid_cny,
       fulfillment_state, status, delivered_at, refund_id
FROM commerce.orders
WHERE order_id = $1
FOR UPDATE;

-- name: UpdateOrderShipping :execrows
UPDATE commerce.orders
SET status = COALESCE(NULLIF($1::text, ''), status),
    shipping_note = COALESCE(NULLIF($2::text, ''), shipping_note),
    updated_at = now()
WHERE order_id = $3;

-- name: MarkOrderDelivered :exec
UPDATE commerce.orders
SET status = 'delivered',
    delivered_at = now(),
    shipping_note = $1,
    updated_at = now()
WHERE order_id = $2;

-- name: UpdateOrderAddress :exec
UPDATE commerce.orders
SET shipping_address = $1, updated_at = now()
WHERE order_id = $2;

-- name: MarkOrderRefunded :exec
UPDATE commerce.orders
SET status = 'refunded', refund_id = $1, updated_at = now()
WHERE order_id = $2;

-- name: MarkOrderReturnRequested :exec
UPDATE commerce.orders
SET status = 'return_requested', updated_at = now()
WHERE order_id = $1;

-- name: SeedOrderParcel :exec
INSERT INTO commerce.order_parcels (
    parcel_id, order_id, warehouse, carrier, tracking_no,
    items_summary, status, shipping_note, delivered_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (parcel_id) DO NOTHING;

-- name: ListOrderParcelsByOrder :many
SELECT parcel_id, order_id, warehouse, carrier, tracking_no, items_summary, status, shipping_note, delivered_at, created_at
FROM commerce.order_parcels
WHERE order_id = $1
ORDER BY created_at ASC, parcel_id ASC;

-- name: ListOrderParcelsByBuyer :many
SELECT p.parcel_id, p.order_id, p.warehouse, p.carrier, p.tracking_no, p.items_summary, p.status, p.shipping_note, p.delivered_at, p.created_at
FROM commerce.order_parcels p
JOIN commerce.orders o ON o.order_id = p.order_id
WHERE ($1::text = '' OR o.buyer_external_id = $1)
ORDER BY p.created_at ASC, p.parcel_id ASC;

-- name: CountShipmentEvents :one
SELECT count(*)::bigint
FROM commerce.shipment_events;

-- name: CountShipmentEventsByOrder :one
SELECT count(*)::bigint
FROM commerce.shipment_events
WHERE order_id = $1;

-- name: InsertShipmentEvent :exec
INSERT INTO commerce.shipment_events (order_id, parcel_id, location, status, detail, occurred_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListShipmentEventsByOrder :many
SELECT id, order_id, parcel_id, location, status, detail, occurred_at
FROM commerce.shipment_events
WHERE order_id = $1
ORDER BY occurred_at DESC;

-- name: SeedCustomer :exec
INSERT INTO commerce.customers (
    customer_id, handle, display_name, password_hash, phone, default_address
) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT DO NOTHING;

-- name: CreateCustomer :one
INSERT INTO commerce.customers (
    customer_id, handle, display_name, password_hash, phone, default_address
) VALUES ($1, $2, $3, $4, $5, $6)
RETURNING customer_id, handle, display_name, password_hash, phone, default_address, created_at, updated_at;

-- name: GetCustomerByHandle :one
SELECT customer_id, handle, display_name, password_hash, phone, default_address, created_at, updated_at
FROM commerce.customers
WHERE lower(handle) = lower($1);

-- name: GetCustomerByID :one
SELECT customer_id, handle, display_name, password_hash, phone, default_address, created_at, updated_at
FROM commerce.customers
WHERE customer_id = $1;

-- name: UpdateCustomerAddress :one
UPDATE commerce.customers
SET default_address = $1, updated_at = now()
WHERE customer_id = $2
RETURNING customer_id, handle, display_name, password_hash, phone, default_address, created_at, updated_at;

-- name: GetRefundByIdempotencyKey :one
SELECT refund_id, order_id, buyer_external_id, amount_cny, reason, refund_mode, refund_breakdown_json, status, created_at
FROM commerce.refunds
WHERE idempotency_key = $1;

-- name: CreateRefund :exec
INSERT INTO commerce.refunds (refund_id, order_id, buyer_external_id, amount_cny, reason, refund_mode, refund_breakdown_json, idempotency_key, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'refunded');

-- name: GetRefundByID :one
SELECT refund_id, order_id, buyer_external_id, amount_cny, reason, refund_mode, refund_breakdown_json, status, created_at
FROM commerce.refunds
WHERE refund_id = $1;

-- name: ListRefundsByBuyer :many
SELECT refund_id, order_id, buyer_external_id, amount_cny, reason, refund_mode, refund_breakdown_json, status, created_at
FROM commerce.refunds
WHERE ($1::text = '' OR buyer_external_id = $1)
ORDER BY created_at DESC;

-- name: UpsertReturn :exec
INSERT INTO commerce.returns (return_id, order_id, buyer_external_id, reason, return_address, status)
VALUES ($1, $2, $3, $4, $5, 'return_requested')
ON CONFLICT (return_id) DO UPDATE SET reason = EXCLUDED.reason;

-- name: GetReturnByID :one
SELECT return_id, order_id, buyer_external_id, reason, return_address, status, created_at
FROM commerce.returns
WHERE return_id = $1;

-- name: InsertInvoice :exec
INSERT INTO commerce.invoices (invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, email, amount_cny, status, red_status, pdf_url)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11);

-- name: GetActiveInvoiceByOrder :one
SELECT invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, email, amount_cny, status, red_status, pdf_url, created_at, updated_at
FROM commerce.invoices
WHERE order_id = $1 AND status <> 'voided'
ORDER BY created_at DESC
LIMIT 1;

-- name: GetLatestInvoiceByOrder :one
SELECT invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, email, amount_cny, status, red_status, pdf_url, created_at, updated_at
FROM commerce.invoices
WHERE order_id = $1
ORDER BY created_at DESC
LIMIT 1;

-- name: VoidActiveInvoiceByOrder :exec
UPDATE commerce.invoices
SET status = 'voided',
    red_status = 'red_issued',
    updated_at = now()
WHERE order_id = $1 AND status <> 'voided';

-- name: ListActiveInvoicesByBuyer :many
SELECT invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, email, amount_cny, status, red_status, pdf_url, created_at, updated_at
FROM commerce.invoices
WHERE ($1::text = '' OR buyer_external_id = $1) AND status <> 'voided'
ORDER BY created_at DESC;

-- name: ClearDefaultInvoiceProfiles :exec
UPDATE commerce.invoice_profiles
SET is_default = false
WHERE buyer_external_id = $1;

-- name: UpsertInvoiceProfile :exec
INSERT INTO commerce.invoice_profiles (profile_id, buyer_external_id, title_type, title, tax_id, email, is_default)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (profile_id) DO UPDATE
SET title_type = EXCLUDED.title_type,
    title = EXCLUDED.title,
    tax_id = EXCLUDED.tax_id,
    email = EXCLUDED.email,
    is_default = EXCLUDED.is_default;

-- name: ListInvoiceProfilesByBuyer :many
SELECT profile_id, buyer_external_id, title_type, title, tax_id, email, is_default, created_at
FROM commerce.invoice_profiles
WHERE buyer_external_id = $1
ORDER BY is_default DESC, created_at DESC;

-- name: UpgradeStagnantOrderEventNote :exec
UPDATE commerce.shipment_events
SET detail = $1
WHERE order_id = $2 AND detail LIKE '%预计明日派送%';
