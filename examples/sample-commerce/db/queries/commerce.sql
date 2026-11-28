-- name: SeedInventoryItem :exec
INSERT INTO commerce.inventory (sku, item_name, price_cny, available, warehouse)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (sku) DO NOTHING;

-- name: ListInventory :many
SELECT sku, item_name, price_cny, available, warehouse, updated_at
FROM commerce.inventory
ORDER BY sku ASC;

-- name: GetInventoryBySKU :one
SELECT sku, item_name, price_cny, available, warehouse, updated_at
FROM commerce.inventory
WHERE sku = $1;

-- name: SeedOrder :exec
INSERT INTO commerce.orders (
    order_id, buyer_external_id, sku, item_name, amount_cny, status,
    delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
ON CONFLICT (order_id) DO NOTHING;

-- name: CreateOrder :exec
INSERT INTO commerce.orders (
    order_id, buyer_external_id, sku, item_name, amount_cny, status,
    delivered_at, carrier, tracking_no, shipping_address, shipping_note
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11);

-- name: ListOrders :many
SELECT order_id, buyer_external_id, sku, item_name, amount_cny, status,
       delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
FROM commerce.orders
WHERE ($1::text = '' OR buyer_external_id = $1)
ORDER BY order_id ASC;

-- name: GetOrder :one
SELECT order_id, buyer_external_id, sku, item_name, amount_cny, status,
       delivered_at, carrier, tracking_no, shipping_address, shipping_note, refund_id
FROM commerce.orders
WHERE order_id = $1;

-- name: GetOrderForUpdate :one
SELECT order_id, buyer_external_id, item_name, amount_cny, status, delivered_at, refund_id
FROM commerce.orders
WHERE order_id = $1
FOR UPDATE;

-- name: UpdateOrderShipping :execrows
UPDATE commerce.orders
SET status = COALESCE(NULLIF($1::text, ''), status),
    shipping_note = COALESCE(NULLIF($2::text, ''), shipping_note),
    updated_at = now()
WHERE order_id = $3;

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

-- name: CountShipmentEvents :one
SELECT count(*)::bigint
FROM commerce.shipment_events;

-- name: InsertShipmentEvent :exec
INSERT INTO commerce.shipment_events (order_id, location, status, detail, occurred_at)
VALUES ($1, $2, $3, $4, $5);

-- name: ListShipmentEventsByOrder :many
SELECT id, order_id, location, status, detail, occurred_at
FROM commerce.shipment_events
WHERE order_id = $1
ORDER BY occurred_at DESC;

-- name: GetRefundByIdempotencyKey :one
SELECT refund_id, order_id, amount_cny, reason, status, created_at
FROM commerce.refunds
WHERE idempotency_key = $1;

-- name: CreateRefund :exec
INSERT INTO commerce.refunds (refund_id, order_id, buyer_external_id, amount_cny, reason, idempotency_key, status)
VALUES ($1, $2, $3, $4, $5, $6, 'refunded');

-- name: GetRefundByID :one
SELECT refund_id, order_id, buyer_external_id, amount_cny, reason, status, created_at
FROM commerce.refunds
WHERE refund_id = $1;

-- name: UpsertReturn :exec
INSERT INTO commerce.returns (return_id, order_id, buyer_external_id, reason, return_address, status)
VALUES ($1, $2, $3, $4, $5, 'return_requested')
ON CONFLICT (return_id) DO UPDATE SET reason = EXCLUDED.reason;

-- name: GetReturnByID :one
SELECT return_id, order_id, buyer_external_id, reason, return_address, status, created_at
FROM commerce.returns
WHERE return_id = $1;

-- name: UpsertInvoice :exec
INSERT INTO commerce.invoices (invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, amount_cny, status)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'issued')
ON CONFLICT (order_id) DO UPDATE SET title = EXCLUDED.title, tax_id = EXCLUDED.tax_id;

-- name: GetInvoiceByOrder :one
SELECT invoice_id, order_id, buyer_external_id, title, tax_id, invoice_type, amount_cny, status, created_at
FROM commerce.invoices
WHERE order_id = $1;
