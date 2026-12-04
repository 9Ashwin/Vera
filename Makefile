export GOTOOLCHAIN ?= auto

VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT_HASH ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w \
	-X github.com/9Ashwin/vera/internal/version.Version=$(VERSION) \
	-X github.com/9Ashwin/vera/internal/version.CommitHash=$(COMMIT_HASH) \
	-X github.com/9Ashwin/vera/internal/version.BuildTime=$(BUILD_TIME)

.PHONY: up down sqlc lint-go lint-web lint build-api build-commerce build-web build release dev-api dev-commerce dev-visitor dev-desk test eval flywheel rsi-flywheel import-datasets bench seed-demo

up:
	docker compose up -d

down:
	docker compose down

sqlc:
	sqlc generate

lint-go:
	golangci-lint run ./...
	./scripts/check-sqlc-guard.sh
	go test ./internal/arch/...

lint-web:
	cd web && pnpm lint && pnpm check:i18n && pnpm typecheck

lint: lint-go lint-web

# Pure Go API Backend (no frontend embed)
build-api:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/vera ./cmd/vera

# Independent Reference Commerce Microservice (real Postgres + HMAC-SHA256)
build-commerce:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/sample-commerce ./cmd/sample-commerce

# Two decoupled frontend builds (Customer Portal + Operator Desk)
build-web:
	cd web && pnpm lint && pnpm check:i18n && pnpm typecheck && pnpm build:visitor && pnpm build:desk

build: build-api build-commerce build-web

release:
	VERSION=$(VERSION) ./scripts/release.sh

# Decoupled Local Development
dev-api:
	APP_ADDR=:8088 go run ./cmd/vera

dev-commerce:
	COMMERCE_ADDR=:8090 go run ./cmd/sample-commerce

dev-visitor:
	cd web && pnpm dev:visitor

dev-desk:
	cd web && pnpm dev:desk

test:
	go vet ./...
	go test -race ./...

eval:
	go test -race -v ./eval/...

flywheel:
	python3 ./scripts/run-eval-flywheel.py

rsi-flywheel:
	python3 ./scripts/run-rsi-flywheel.py

import-datasets:
	python3 ./scripts/import-opensource-evals.py

bench:
	python3 ./scripts/bench-sse.py

seed-demo:
	go run ./cmd/vera-seed
