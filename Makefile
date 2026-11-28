.PHONY: up down sqlc web-build build run dev-api dev-visitor dev-desk test eval

up:
	docker compose up -d

down:
	docker compose down

sqlc:
	sqlc generate

web-build:
	cd web && pnpm typecheck && pnpm build

build: web-build
	go build -o bin/relaydesk ./cmd/relaydesk

run:
	go run ./cmd/relaydesk

# Separated Frontend / Backend Development
dev-api:
	SERVE_EMBEDDED_SPA=false APP_ADDR=:8088 go run ./cmd/relaydesk

dev-visitor:
	cd web && pnpm dev:visitor

dev-desk:
	cd web && pnpm dev:desk

test:
	go vet ./...
	go test -race ./...

eval:
	go test -race -v ./eval/...
