# Changelog

All notable changes to **Vera** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-11-28

### Added
- **Decoupled Multi-Service Architecture**:
  - Pure Go API server (`cmd/vera`, `:8088`) built on `chi/v5`, `pgx/v5`, ParadeDB PG17 + `pgvector`, Redis 7, and Microsoft Agent Framework for Go (MAF).
  - Independent PostgreSQL-backed reference commerce microservice (`cmd/sample-commerce` & modular `examples/sample-commerce/`, `:8090`) communicating strictly over 5-minute anti-replay `HMAC-SHA256` signed HTTP.
  - Decoupled React 19 + Tailwind CSS v4 frontends (`VITE_APP_MODE=visitor` on `:5173` and `VITE_APP_MODE=desk` on `:5174`) sharing `@vera/ui` (`packages/ui/`).
- **Transactional Safety & Two-Tier Approval Ledger**:
  - Double-key PostgreSQL `tool_executions` idempotency ledger (`uncertain` strictly blocks automatic retry).
  - Two-tier write gates: Visitor Confirmation (`<= ¥500`) vs. Operator Approval (`> ¥500`) with real-time SSE synchronization and buyer ownership checks.
- **Declarative Agent Profiles & Editable Workspace SOP Playbooks**:
  - Store- and skill-group-scoped Agent Profiles (`agent_profiles`) with explicit safe tool allowlists (`read_only` + `approval_guarded` + `handoff`), custom persona prompts, deterministic handoff trigger keywords, and max-turn escalation limits — intentionally excluding arbitrary code/shell sandboxes from customer-facing support.
  - Database-backed editable SOP playbooks (`workspace_skills`) hot-injected into runtime turns and manageable directly in **Knowledge Base → SOP Playbooks**.
- **Hybrid Knowledge Base & Knowledge Mining**:
  - Multi-format document ingestion (`.pdf`, `.docx`, `.xlsx`, `.csv`, `.md`, `.txt`), split live Markdown editor, per-chunk editing, historical revision rollback, ParadeDB BM25 + `pgvector` RRF hybrid search, and one-click Knowledge Mining adoption.
- **Operator Desk & Customer Portal UX**:
  - Three-column Operator Workbench with left-edge fisheye Timeline Minimap, clickable policy citations, cross-session Visitor Memory, AI Copilot read-only drafts, `⌘K` Command Palette, SLA Tickets with preset templates, Online Auto-QA (4-dimension scoring + promise-fulfillment verification), and Eval Studio (dual-layer Hard Gate + LLM-as-a-Judge + A/B diff + Langfuse OTLP sync).
  - Mobile H5 Customer Portal with streaming Markdown, collapsible AI progress stepper, order picker, multimodal image evidence upload, embeddable `/widget.js` SDK, and 5-star CSAT rating.
- **Full Bilingual i18n & Dual-Flagship Multi-Workspace Support**:
  - Dedicated frontend `web/src/i18n/` (`en.json` & `zh.json`, 666 parity-verified keys) and backend `internal/i18n/` (`en.json` & `zh.json`) with pre-seeded Chinese Flagship (`default`) and English Global (`global-flagship`) stores.
- **Engineering Quality & Release Automation**:
  - Redis-backed resumable SSE stream buffer (`internal/realtime/stream_buffer.go`, `GET /api/v1/visitor/conversations/{id}/stream/resume`, `X-Vera-Run-ID`, `Last-Event-ID`) for reconnect/reload stream recovery.
  - Desensitized bilingual e-commerce evaluation fixtures (`testdata/evals/ecommerce_aftersales_{zh,en}.json` & `testdata/policies/`).
  - Full `sqlc` coverage across core and `sample-commerce` queries guarded by `scripts/check-sqlc-guard.sh`.
  - Dual-stack linting (`golangci-lint` v2 + ESLint 10 + `pnpm check:i18n` + TypeScript strict check), Playwright E2E test suite (`web/e2e/`), version metadata (`--version` & `/healthz`), modular GitHub Actions workflows (`go-lint.yml`, `backend-test.yml`, `frontend.yml`, `release.yml`), and `scripts/release.sh`.

[Unreleased]: https://github.com/9Ashwin/Vera/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/9Ashwin/Vera/releases/tag/v0.1.0
