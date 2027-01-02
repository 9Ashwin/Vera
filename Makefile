export GOTOOLCHAIN ?= auto

VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT_HASH ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_TIME  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w \
	-X github.com/9Ashwin/vera/internal/version.Version=$(VERSION) \
	-X github.com/9Ashwin/vera/internal/version.CommitHash=$(COMMIT_HASH) \
	-X github.com/9Ashwin/vera/internal/version.BuildTime=$(BUILD_TIME)

.PHONY: up down quickstart quickstart-down sqlc lint-go lint-web lint build-api build-commerce build-web build release dev-api dev-commerce dev-visitor dev-desk test test-unit test-db-reset test-web test-e2e verify eval flywheel rsi-flywheel import-datasets bench seed-demo

up:
	docker compose up -d

down:
	docker compose down

quickstart:
	docker compose -f compose.quickstart.yml up --build -d

quickstart-down:
	docker compose -f compose.quickstart.yml down

sqlc:
	sqlc generate

lint-go:
	golangci-lint run ./...
	./scripts/check-sqlc-guard.sh
	go test ./internal/arch/...

lint-web:
	cd web && pnpm lint && pnpm check:i18n && pnpm check:ui && pnpm typecheck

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

test-db-reset:
	./scripts/test-db.sh reset

test-unit:
	VERA_SKIP_DOTENV=1 DISABLE_IM_CHANNELS=true go test -race ./internal/arch/... ./internal/assistant/... ./internal/auth/... ./internal/automation/... ./internal/channel/... ./internal/config/... ./internal/coord/... ./internal/ecommerce/... ./internal/embedchannel/... ./internal/embedpolicy/... ./internal/evalstudio/... ./internal/handoff/... ./internal/i18n/... ./internal/knowledge/... ./internal/ledger/... ./internal/modelcatalog/... ./internal/netguard/... ./internal/opspro/... ./internal/provision/... ./internal/realtime/... ./internal/redact/... ./internal/runtimefence/... ./internal/settings/... ./internal/telemetry/... ./internal/turn/...

test-web:
	cd web && pnpm test

test-e2e:
	./scripts/run-e2e.sh

test:
	go vet ./...
	./scripts/test-db.sh ensure
	VERA_SKIP_DOTENV=1 DB_NAME=$${VERA_TEST_DB_NAME:-vera_test} REDIS_DB=$${VERA_TEST_REDIS_DB:-2} DISABLE_IM_CHANNELS=true go test -race ./...

verify: lint test-web test test-e2e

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
