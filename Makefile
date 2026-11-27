.PHONY: up down sqlc web-build build run test eval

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

test:
	go vet ./...
	go test -race ./...

eval:
	go test -race -v ./eval/...
