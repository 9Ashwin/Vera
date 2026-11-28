.PHONY: up down sqlc build-api build-web build dev-api dev-visitor dev-desk test eval

up:
	docker compose up -d

down:
	docker compose down

sqlc:
	sqlc generate

# Pure Go API Backend (no frontend embed)
build-api:
	go build -o bin/relaydesk ./cmd/relaydesk

# Two decoupled frontend builds (Customer Portal + Operator Desk)
build-web:
	cd web && pnpm typecheck && pnpm build:visitor && pnpm build:desk

build: build-api build-web

# Decoupled Local Development
dev-api:
	APP_ADDR=:8088 go run ./cmd/relaydesk

dev-visitor:
	cd web && pnpm dev:visitor

dev-desk:
	cd web && pnpm dev:desk

test:
	go vet ./...
	go test -race ./...

eval:
	go test -race -v ./eval/...
