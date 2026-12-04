CREATE SCHEMA IF NOT EXISTS commerce;

CREATE TABLE IF NOT EXISTS commerce.orders (
    order_id TEXT PRIMARY KEY,
    buyer_external_id TEXT NOT NULL,
    sku TEXT NOT NULL DEFAULT '',
    item_name TEXT NOT NULL,
    amount_cny DOUBLE PRECISION NOT NULL,
    status TEXT NOT NULL DEFAULT 'delivered',
    delivered_at TIMESTAMPTZ,
    carrier TEXT NOT NULL DEFAULT '顺丰速运',
    tracking_no TEXT NOT NULL DEFAULT '',
    shipping_address TEXT NOT NULL DEFAULT '',
    shipping_note TEXT NOT NULL DEFAULT '',
    refund_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS commerce.shipment_events (
    id BIGSERIAL PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    location TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    detail TEXT NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_commerce_shipment_events_order
    ON commerce.shipment_events(order_id, occurred_at DESC);

CREATE TABLE IF NOT EXISTS commerce.refunds (
    refund_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    amount_cny DOUBLE PRECISION NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT UNIQUE,
    status TEXT NOT NULL DEFAULT 'refunded',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS commerce.returns (
    return_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    return_address TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'return_requested',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS commerce.inventory (
    sku TEXT PRIMARY KEY,
    item_name TEXT NOT NULL,
    price_cny DOUBLE PRECISION NOT NULL,
    available INT NOT NULL DEFAULT 0,
    warehouse TEXT NOT NULL DEFAULT '华东主仓',
    subtitle TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL DEFAULT 'audio',
    image_url TEXT NOT NULL DEFAULT '',
    specs_json JSONB NOT NULL DEFAULT '[]'::jsonb,
    warranty_policy TEXT NOT NULL DEFAULT '7天无理由退货 · 1年官方质保',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS commerce.customers (
    customer_id TEXT PRIMARY KEY,
    handle TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    phone TEXT NOT NULL DEFAULT '',
    default_address TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS commerce.invoices (
    invoice_id TEXT PRIMARY KEY,
    order_id TEXT NOT NULL UNIQUE REFERENCES commerce.orders(order_id) ON DELETE CASCADE,
    buyer_external_id TEXT NOT NULL,
    title TEXT NOT NULL,
    tax_id TEXT NOT NULL DEFAULT '',
    invoice_type TEXT NOT NULL DEFAULT 'personal_electronic',
    amount_cny DOUBLE PRECISION NOT NULL,
    status TEXT NOT NULL DEFAULT 'issued',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
