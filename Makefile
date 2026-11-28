.PHONY: up down sqlc build-api build-commerce build-web build dev-api dev-commerce dev-visitor dev-desk test eval

up:
	docker compose up -d

down:
	docker compose down

sqlc:
	sqlc generate

# Pure Go API Backend (no frontend embed)
build-api:
	go build -o bin/vera ./cmd/vera

# Independent Persistent Demo Commerce Microservice (real Postgres + HMAC-SHA256)
build-commerce:
	go build -o bin/demo-commerce ./cmd/demo-commerce

# Two decoupled frontend builds (Customer Portal + Operator Desk)
build-web:
	cd web && pnpm check:i18n && pnpm typecheck && pnpm build:visitor && pnpm build:desk

build: build-api build-commerce build-web

# Decoupled Local Development
dev-api:
	APP_ADDR=:8088 go run ./cmd/vera

dev-commerce:
	COMMERCE_ADDR=:8090 go run ./cmd/demo-commerce

dev-visitor:
	cd web && pnpm dev:visitor

dev-desk:
	cd web && pnpm dev:desk

test:
	go vet ./...
	go test -race ./...

eval:
	go test -race -v ./eval/...
