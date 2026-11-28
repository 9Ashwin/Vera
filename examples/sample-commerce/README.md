# Vera Sample Commerce Service

An independent, PostgreSQL-backed reference e-commerce microservice (`chi/v5` + `pgxpool` + `sqlc`) decoupled from Vera Core. Vera talks to this service exclusively over signed HTTP (`COMMERCE_API_URL` + `COMMERCE_HMAC_SECRET`), matching how real enterprise merchants integrate their own OMS/WMS/ERP backends.

## Directory Layout

```
examples/sample-commerce/
├── server.go          # Public entrypoint (NewServer + chi/v5 Router wiring)
├── db/
│   ├── schema.sql     # PostgreSQL commerce.* DDL (embedded)
│   └── queries/
│       └── commerce.sql  # sqlc source queries
├── sqlc/              # sqlc-generated typed pgx/v5 queries (package commercesqlc)
├── model/             # Shared domain models & typed errors
├── middleware/        # Anti-replay HMAC-SHA256 verification & JSON helpers
├── store/             # Schema bootstrap, idempotent seeders & shared repository helpers
├── orders/            # Order queries/creation, shipment timeline, pre-dispatch address changes
├── aftersales/        # Idempotent refunds (X-Idempotency-Key), returns (RMA), e-invoices
└── catalog/           # SKU catalog & warehouse stock availability
```

## HTTP API (`/v1/*`, HMAC-SHA256 Signed)

- `GET /healthz`, `GET /readyz`
- `GET /v1/orders`, `POST /v1/orders`, `GET /v1/orders/{id}`
- `GET /v1/orders/{id}/shipping`, `PATCH /v1/orders/{id}/shipping`, `PATCH /v1/orders/{id}/address`
- `POST /v1/refunds`, `GET /v1/refunds/{id}`
- `POST /v1/returns`, `GET /v1/returns/{id}`
- `POST /v1/invoices`, `GET /v1/invoices/{orderID}`
- `GET /v1/inventory`, `GET /v1/inventory/{sku}`

## Running Locally

```bash
make sqlc
make build-commerce
COMMERCE_ADDR=:8090 ./bin/sample-commerce
```
