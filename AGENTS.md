# Vera

AI-first transactional customer support desk powered by a native **ADK-Go v2** backend (`cmd/vera`), an independent reference commerce microservice (`sample-commerce`), a Mobile H5 / Embed Widget customer portal, and an open-canvas 3-column Operator Desk.

## Architecture & Boundaries

| Layer | Path | Port | Ownership |
| --- | --- | --- | --- |
| **Pure Go API** | `cmd/vera`, `internal/` | `:8088` | REST/AG-UI SSE API, **ADK-Go v2 (`google.golang.org/adk/v2`) native runtime** (`internal/adkruntime`: PG `session`/`artifact`/`memory` services, `ResilientRouter`, `GuardrailPlugin`, `MergedSkillSource`), single-provider OTel/Langfuse telemetry (`internal/telemetry`), runtime secret redaction (`internal/redact`), curated model catalog (`internal/modelcatalog`), PostgreSQL persistence fence (`internal/runtimefence`), omnichannel adapters & durable PG outbox (`internal/channel`), A2A v1 (`/.well-known/agent-card.json`, `/api/v1/a2a/*`) & auth-gated `/api/v1/adk/*` REST surfaces, `vera adk` CLI (`console` + `web`), declarative Agent Profiles & editable workspace SOP playbooks, ParadeDB BM25 + `pgvector` hybrid retrieval, Redis locks/pub-sub, `/vera-widget.js` canonical SDK (`internal/handlers/widgetsdk`), multimodal uploads, background automations |
| **Reference Commerce API** | `cmd/sample-commerce`, `examples/sample-commerce/` | `:8090` | Standalone PostgreSQL-backed reference OMS/after-sales service (`model/`, `middleware/`, `store/`, `orders/`, `aftersales/`, `catalog/`, `db/`, `sqlc/`) called strictly over HMAC-SHA256 signed HTTP |
| **Customer Portal** | `web/` (`VITE_APP_MODE=visitor`) | `:5173` | Open-canvas Mobile H5 customer chat (`/`), frameless iframe embed (`/embed`), floating frosted composer, compact `WorkLogRow` traces, storefront widget demo. **No Desk links or internal jargon.** |
| **Operator Desk** | `web/` (`VITE_APP_MODE=desk`) | `:5174` | Open-canvas 3-column workbench (`WorkLogRow` traces, frosted composer, human handoff), **ADK Runtime & Channels Control Plane (`/desk/runtime`)**, SLA tickets, two-tier approvals, hybrid KB & editable SOP playbooks, eval studio, Auto-QA metrics, declarative Agent Profiles, settings & channel center |
| **UI Design System** | `packages/ui/` (`@vera/ui`) | Shared | Shared CSS token system (`src/tokens.css`), frosted glass utilities (`.surface-glass`, `.composer-glass`, `.topbar-scroll-fade`, `.live-tool-shine`), `vera-icon.png`, reusable React primitives, hooks, and [`DESIGN.md`](packages/ui/DESIGN.md) |
| **Database & SQL** | `db/migrations/`, `db/queries/` | PG `:5433` | `golang-migrate` SQL migrations + `sqlc` generated types in `internal/db/sqlc/` and `examples/sample-commerce/sqlc/` (**never hand-edit generated files**) |
| **Bilingual Templates** | `internal/i18n/locales/`, `web/src/i18n/locales/` | Shared | Backend seed/runtime templates (`en.json`, `zh.json`) and frontend UI catalogs (`en.json`, `zh.json`) |
| **Test & Eval Fixtures** | `testdata/` | Shared | Desensitized bilingual e-commerce policy handbooks (`testdata/policies/`) and Eval Studio regression datasets (`testdata/evals/*.json`) |
| **Embedded Seed Playbooks** | `skills/` | Embedded | Default SOP playbooks seeded idempotently into editable `workspace_skills` per workspace |

> **Strict Separation Rule**: Never re-introduce `//go:embed` of `web/dist` into the Go binary. Keep both Go binaries and both frontends independently buildable and deployable.

## Commands

```bash
make up            # Start ParadeDB PG17 (:5433) + Redis 7 (:6380)
make sqlc          # Regenerate internal/db/sqlc & examples/sample-commerce/sqlc
make lint          # Full Go + Web static gates (golangci-lint, sqlc guard, ESLint, i18n parity, tsc)
make lint-go       # golangci-lint run ./... + ./scripts/check-sqlc-guard.sh
make lint-web      # cd web && pnpm lint && pnpm check:i18n && pnpm typecheck
make dev-api       # Pure Go API server on :8088
make dev-commerce  # Independent reference commerce microservice on :8090
make dev-visitor   # Mobile H5 & embed widget frontend on :5173
make dev-desk      # Operator Desk console on :5174
make build         # Build versioned Go binaries + dist-visitor + dist-desk
make test          # go vet ./... && go test -race ./... (includes internal/arch AST guards)
make eval          # 26-scenario (E01-E26) deterministic agent trajectory eval suite
make release       # Package cross-platform release tarballs + SHA256SUMS.txt
```

## Engineering Conventions

- **Go Style (Go 1.26)**: Keep packages shallow and cohesive (`internal/<domain>` and domain subpackages under `examples/sample-commerce/`). Use `cmp.Or`, `slices`, `wg.Go`, `min`/`max`, `errors.AsType`. Always pass `context.Background()` (never request ctx) to async post-response hooks. Avoid throwaway `demo-*` names in public binaries or package paths.
- **Domain Naming (No Milestone/Phase Labels)**: Name Go files, `db/queries/*.sql` files, Go types/handlers/tests, and comments strictly by business domain or responsibility (e.g., `desk_ops.go`, `workspace_suite.go`, `runtime_desk.go`, `fulfillment_invoice.go`), never by development phases, sprint numbers, priority buckets, or internal iteration version tags (`phase2`, `phase4`, `p0_p1_p2`, `v2`, `v3`, `v6`). Genuine external protocol versions (e.g., Feishu webhook v2, `/api/v1/`, Go module major versions) and historical `db/migrations/` filenames stay preserved; internal code and query naming is enforced mechanically by `TestNoMilestoneNaming` in `internal/arch`.
- **Single Source of Truth & Zero Glue / Zero Unsolicited Back-Compat**: Never leave parallel legacy/new endpoints or scripts, duplicate implementations, dummy interface-fitting proxy structs, or dual JSON field aliases (`id` + `conversation_id`, `token` + `session_token`) unless explicitly requested. Delete superseded code and align docs/examples in the same change.
- **ADK-Go v2 Session Boundary & Upgrade Guard**: Main customer-support turns, `/api/v1/adk/*`, `/api/v1/a2a/invoke`, and `vera adk` CLI all share persistent `PGSessionService` (`adk_sessions` / `adk_events`) + `PGMemoryService` (`adk_memories`, surfaced via ADK `loadmemorytool` `load_memory`). Main support turns wrap `PGSessionService` with `adkruntime.FencedTurnSessionService` for atomic `internal/runtimefence` `GuardTx` commits, use ADK native `compaction.Config` (`compaction.NewLLMSummarizer`), rotate `conversations.active_adk_session_id` on non-destructive clear-context, and stream over official AG-UI Go/TS SDKs (`github.com/ag-ui-protocol/ag-ui/sdks/community/go`, `@ag-ui/core`, `@ag-ui/client`). Before bumping `google.golang.org/adk/v2`, run the upgrade regression suite in `internal/adkruntime/adk_upgrade_regression_test.go` (`RunSingleTurnAgent`, `IsTransientModelError`, `StreamHygieneModel`, `skilltoolset`) alongside `TestPGSessionService_ADKConformanceSuite`.
- **SQL, `sqlc` & Immutable Migrations**:
  - Define every application query in `db/queries/*.sql` (or `examples/sample-commerce/db/queries/*.sql`) and run `make sqlc`. Never write raw `SELECT`/`INSERT`/`UPDATE`/`DELETE` strings in Go service packages (only extension operators that `sqlc` cannot parse, such as ParadeDB `|||` / `pdb.score`, may be exempted with `// sqlc:ignore <reason>`).
  - Append new columns at the end of `SELECT`/`RETURNING` lists in exact table column order so `sqlc` reuses table structs cleanly.
  - **Never modify already-released migrations** (`000001_`..`000021_`). Always add a new numbered `.up.sql` / `.down.sql` pair.
- **Transactional Safety, Runtime Fence, Secret Redaction & Zero Code/Shell Sandbox (Non-Negotiable)**:
  - Customer-facing support agents run strictly on declarative **Agent Profiles** (`agent_profiles`) with an explicit safe tool allowlist (`read_only` + `approval_guarded` + `handoff`), whitelisted structured UI cards (`order`, `logistics_timeline`, `after_sales_options`), and editable **Workspace SOP Playbooks** (`workspace_skills`). **Never add arbitrary shell/code execution sandboxes to the support core** (enforced mechanically by `internal/arch`).
  - All monetary/state write tools (`create_refund`, `create_return`) MUST pass through buyer ownership verification, PostgreSQL double-key `tool_executions` idempotency ledger (`uncertain` strictly blocks auto-retry), and two-tier write gates (`<= ¥500` Visitor Confirmation vs. `> ¥500` Operator Approval).
  - Assistant persistence writes MUST honor `internal/runtimefence` (guarding against preempted, tombstoned, context-cleared, or deleted runs), and all configured credentials MUST stay registered with `internal/redact` so structured `slog` logs and ADK tool outputs never leak secrets.
  - Global OpenTelemetry TracerProvider / LoggerProvider registration MUST happen exclusively via `adk/v2/telemetry`'s `SetGlobalOtelProviders()` (enforced mechanically by `internal/arch`).
  - Website URL knowledge imports (`POST /api/v1/desk/knowledge/import-url`) MUST preserve `ValidatePublicURL` + dial-time/redirect SSRF blocking of private, loopback, CGNAT, and cloud-metadata IP ranges.
  - Non-destructive context clearance rotates `conversations.active_adk_session_id` alongside the timeline marker (`metadata.event == "context_cleared"`) so archived `messages` remain visible while subsequent AI turns start a fresh ADK session; active AI streams MUST register with `realtime.RunRegistry` so visitor stop, rapid follow-up preemption, or human handoff cancels in-flight runs immediately.
- **Bilingual i18n (Backend + Frontend)**:
  - Never hardcode Chinese-only seed text in Go services; add bilingual templates to `internal/i18n/locales/{en,zh}.json` and select via workspace locale.
  - Keep `web/src/i18n/locales/en.json` and `zh.json` in exact 1:1 key & placeholder parity. New Desk views and migrated pages must have zero hardcoded CJK strings outside locale files.
- **Knowledge Retrieval**: Keep ParadeDB `pdb.jieba` BM25 filtering (`>= 6.0`), `pgvector` cosine threshold (`>= 0.48`) inside read-only HNSW `ef_search` + `iterative_scan = relaxed_order` transactions, Cross-Encoder composite reranking with hard `AllBelowThreshold` rejection (skipping RRF/bigram fallbacks so `antiHallucinationNotice` triggers on out-of-scope queries), overlap-aware adjacent chunk merging with all-chunk metadata propagation, and multi-turn topic-aware follow-up disambiguation calibrated.
- **Multimodal Vision & Reasoning Models**: Leave sufficient token budget (`max_tokens >= 1500`, `reasoning_effort: "low"`) when calling reasoning-capable models for structured JSON or image summaries so reasoning tokens never starve `content`.
- **UI Design Contract & Product Copy**: Read [`packages/ui/DESIGN.md`](packages/ui/DESIGN.md) before editing `web/src/pages/` or `packages/ui/src/`. Follow Vera's open-canvas layout, `@vera/ui` semantic token contract, floating frosted-glass composer (`.composer-glass`), compact `WorkLogRow` execution traces, hairline dividers, single primary CTA per view, and **never leak internal infrastructure terms** (`ParadeDB`, `BM25`, `jieba`, `pgvector`, `OTLP`, `Redis`, `Badcase`, `Hard Gate`, `Slug`) into customer-facing copy.
- **Branching, Releases & Changelog Discipline**:
  - Develop directly on `main` unless a separate feature branch is explicitly requested.
  - Every user-facing feature batch pushed to `main` MUST update `CHANGELOG.md` (either under `## [Unreleased]` while iterating, or under a dated `## [X.Y.Z] - YYYY-MM-DD` section when cutting a release — never push multiple feature commits while leaving `[Unreleased]` blank/stale).
  - When completing a milestone batch, cut (or propose cutting) the next SemVer annotated tag `vX.Y.Z`, synchronizing `CHANGELOG.md` (including bottom compare links), `docs/releases/vX.Y.Z.md`, `docs-site/07-releases/vX.Y.Z.md`, `docs-site/.vitepress/config.mts`, and `README.md` / `README_EN.md` release badges before pushing `main` and `vX.Y.Z` so `.github/workflows/release.yml` publishes the GitHub Release automatically.
  - Build binaries via `make build` / `scripts/release.sh` so `internal/version` embeds tag, commit SHA, and build time into `--version` and `/healthz`.
- **Secrets**: Keep `.env`, API keys, and `data/uploads/` strictly gitignored; never commit credentials or private customer data.

## Mandatory Runtime & Visual Verification

For any change affecting API behavior, UI, or localization:
1. Rebuild and restart the affected local services (`bin/vera`, `bin/sample-commerce`, Vite dev servers) and verify `/healthz` reports the current build commit.
2. Open the running UI in Chromium in **both English (`global-flagship`) and Chinese (`default`)** modes, exercise the changed flow, and confirm zero console/page errors and zero stray untranslated copy.
3. Capture and visually inspect fresh screenshots whenever updating README visuals or fixing UI defects.

## Rules & Mechanical Enforcement

| Rule | Enforced By |
| --- | --- |
| Go formatting, vet, staticcheck, errcheck, unused & ineffassign | `make lint-go` (`golangci-lint run ./...` via [`.golangci.yml`](.golangci.yml)) + CI |
| Zero hand-written SQL in Go services (all DML/SELECT via `sqlc`) | `make lint-go` ([`scripts/check-sqlc-guard.sh`](scripts/check-sqlc-guard.sh)) + `internal/arch` + CI |
| AST architecture boundaries, single OTel provider, canonical single-source widget SDK (`TestSingleWidgetSDKSource`), domain naming (`TestNoMilestoneNaming`), direct-SQL prevention (`TestNoDirectSQLInRuntimeServicePackages`), zero retired runtime imports & zero shell/syscall in support core | `go test -race ./internal/arch/...` ([`internal/arch/arch_test.go`](internal/arch/arch_test.go)) via `make test` + CI |
| Frontend ESLint (React Hooks purity, unused vars, TS rules) | `make lint-web` (`pnpm lint` via [`web/eslint.config.js`](web/eslint.config.js)) + CI |
| Frontend i18n key/placeholder parity & zero CJK regressions in locked pages | `make lint-web` (`pnpm check:i18n` via [`web/scripts/check-i18n.mjs`](web/scripts/check-i18n.mjs)) + CI |
| Backend bilingual templates completeness (`en.json` & `zh.json`) | `go test -race ./internal/i18n/...` (`make test`) |
| Safe Agent Profile allowlist (rejects shell/code tools) & deterministic handoff | `TestAgentProfiles_CRUD_ToolWhitelistAndHandoffTrigger` (`make test`) |
| Redis resumable SSE stream buffer (`Last-Event-ID` & `/stream/resume`) | `TestBroker_StreamBuffer_AppendAndOffsetResume` (`make test`) + `web/e2e/visitor-portal.spec.ts` |
| End-to-end browser flows (Customer Portal & Operator Desk) | `cd web && pnpm test:e2e` ([`web/e2e/`](web/e2e/)) |
| Transactional safety, IDOR block, approval gates & anti-hallucination | `make test` + `make eval` (26 trajectory scenarios, `E01`–`E26`) |
| Decoupled builds & version metadata injection | `make build` (`bin/vera --version`, `bin/sample-commerce --version`, `dist-visitor`, `dist-desk`) |

## Verification Checklist Before Pushing

1. `make sqlc` (if any SQL migration or query changed)
2. `make lint` (`golangci-lint`, `check-sqlc-guard.sh`, `pnpm lint`, `pnpm check:i18n`, `pnpm typecheck`)
3. `make test` (`go vet ./...` + `go test -race ./...`)
4. `make eval` (all 26 trajectory scenarios `E01`–`E26` pass, 0 unauthorized refunds)
5. `make build` (pure Go binaries + `dist-visitor` + `dist-desk`)
6. Real browser verification in both EN and ZH modes with zero console/page errors.
