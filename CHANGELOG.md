# Changelog

All notable changes to **Vera** are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- **Storefront 60-Second Guided Experience (`ShowcaseTourStrip`)**: Added a collapsible, `@vera/ui`-aligned 4-card interactive tour strip below the storefront hero (one-click scenario launch across `ORD-50001` split parcels, `ORD-50002` dispatch check, `ORD-10086` e-invoice confirmation, and `ORD-10087` / `GLB-10086`–`GLB-10087` specialist handoff/review without leaving the customer storefront), backed by stale-closure-safe buyer switching (`tokenOverride` in `useVisitorConversation`) and Playwright E2E coverage in `web/e2e/commerce-v6.spec.ts`.
- **Reproducible Real-LLM Benchmark & Memory Ablation Suite (`scripts/run-benchmark-report.py`)**: Added an automated multi-suite Eval Studio + SSE runner and bilingual engineering benchmark reports ([`docs/benchmarks/v2.1-benchmark-report.md`](docs/benchmarks/v2.1-benchmark-report.md) & `docs-site/05-eval-and-perf/03-benchmark-report.md`) recording live `qwen3.8-flash` + `BAAI/bge-m3` accuracy, memory `off` vs. `on` A/B deltas (`76.5% → 82.4%`), 3-scenario counterfactual memory ablation (`66.7% → 100.0%`), streaming TTFT/TPOT/Goodput metrics, and concrete failure-mode diagnostics.
- **WeKnora + Meituan-Inspired Hybrid RAG & Rerank Hardening (`internal/knowledge`, `internal/assistant`)**: Added read-only filtered-HNSW transaction tuning (`SET LOCAL hnsw.ef_search` + savepoint-guarded `hnsw.iterative_scan = relaxed_order`), Cross-Encoder passage truncation (`fitRerankPassage`), composite scoring (`0.65*model + 0.25*RRF + 0.10*authority`), multi-stage threshold degradation with strict `AllBelowThreshold` abstention (suppressing RRF/bigram fallback so `antiHallucinationNotice` triggers on out-of-scope queries), overlap-aware adjacent chunk stitching with all-chunk `Aliases`/`Scope` propagation (`internal/knowledge/chunk_merge.go`), multi-turn topic-preserving follow-up disambiguation across intervening bare order-ID/ack turns (`TurnContext.RecentUserQueries`), batched `/embeddings` (`EmbedBatch`) with dimension-truncation warnings, and offline/PostgreSQL RAG eval coverage (`internal/knowledge/retrieval_eval_test.go`).

### Changed
- **ADK Router & Guardrail De-Gluing (`internal/adkruntime`, `internal/assistant`)**: Consolidated transient retry, circuit breaking, empty-response handling, and per-turn fallback pinning into `ResilientRouter` (`internal/adkruntime/router.go`) + `RouteOutcome` (deleting `retryingADKModel`, `SlotFast`, manual primary-to-fallback retry in `Engine.RunStream`, and breaker bypass methods); unified read-only tool classification in `IsDefaultReadOnlyTool` (`internal/adkruntime/guardrail_plugin.go`), cached ADK tool adaptation in `MustNewTool` / `ToADKTool`, removed redundant non-error tool output truncation in `encodeToolOutput`, and migrated post-turn memory indexing onto native `memory.AddEventsToMemory` + shared `AppendEventsEnsureSession`.
- **ADK-Go v2 Native Session, Compaction & Official AG-UI SDK Migration (`internal/adkruntime`, `internal/assistant`, `web`, migration `000022`)**: Unified main customer-support turns onto persistent `PGSessionService` (`adk_sessions` / `adk_events`) wrapped by `FencedTurnSessionService` (atomic `runtimefence` `GuardTx` commit of `messages` + `adk_events` + `adk_sessions.state`), ADK native `compaction.Config` (`compaction.NewLLMSummarizer`, `TokenThreshold: 6000`, `EventRetentionSize: 10`), `PGMemoryService` + official `loadmemorytool` (`load_memory`), `InstructionProvider` with `runner.WithStateDelta` (`temp:turn_context`), `conversations.active_adk_session_id` rotation for non-destructive clear-context, preempted/debounced burst coalescing (`loadConversationWindow`), unified `GuardrailPlugin.BeforeRunCallback`, and official AG-UI Go (`github.com/ag-ui-protocol/ag-ui/sdks/community/go`) & TypeScript (`@ag-ui/core`, `@ag-ui/client`) SDKs.
- **Business-Domain Naming Refactor & AST Milestone Guard (`internal/handlers`, `db/queries`, `internal/ecommerce`, `internal/boot`, `internal/arch`)**: Replaced legacy milestone/iteration filenames and symbols (`phase2`/`phase3`/`phase4`/`p0_p1_p2`/`v2`/`v3`/`v6`) with domain names (`desk_ops.go`, `workspace_suite.go`, `workspace_memories.go`, `workspace_admin.go`, `runtime_desk.go`, `fulfillment_invoice.go`, `desk_ops.sql`, `workspace_suite.sql`, `csat_and_cache.sql` + regenerated `sqlc`), added `TestNoMilestoneNaming` AST guard in `internal/arch/arch_test.go`, and updated `AGENTS.md` naming and retrieval rules while keeping historical `db/migrations/` and external protocol versions intact.

### Fixed
- **Workspace Refund Approval Cap, Redteam Plaintext Mode & Snooze Mapping (`internal/ecommerce`, `internal/assistant`, `internal/evalstudio`, `db/queries`)**: Wired `workspace_settings.refund_auto_limit_cny` through `TurnContext.RefundAutoLimitCNY` into `classifyApprovalTierWithLimit`, split `SimulateAdversaryTurn` (`jsonMode=false`) for plaintext attacker turns in `evalstudio/redteam.go`, aligned `SetConversationSnooze` `RETURNING` columns via `sqlc`, and retained `GuardrailPlugin.OnEventCallback` event cloning to avoid `adk/v2` partial-event races.
- **Visitor Stream-to-Persisted Atomic Handoff & Sticky-Bottom Scroll (`web/src/hooks/useTurnStream.ts`, `web/src/hooks/useVisitorConversation.ts`, `web/src/components/visitor/VisitorMessageFeed.tsx`, `web/src/pages/EmbedChannelPage.tsx`)**: Awaited persisted message loading before clearing live stream state so assistant turns transition atomically without a brief height collapse/jump back up, and replaced `rAF + smooth` scrolling with `useLayoutEffect` + `ResizeObserver` bottom pinning (respecting user scroll-up while snapping back to bottom on send/stream/card resize).
- **Per-Mode Vite Dev Cache Isolation (`web/vite.config.ts`)**: Scoped Vite `cacheDir` to `node_modules/.vite-${appMode}` (`visitor` vs. `desk`) so running `vite-visitor` and `vite-desk` concurrently on cold CI runners no longer races on dependency optimization caches (`504 Outdated Optimize Dep`).

### Removed
- **Retired Governed Visitor Memory, Custom Compaction & Internal Notes (`000022_adk_native_runtime_cleanup`)**: Removed `internal/memory/`, `visitor_memories` / `conversation_compaction_checkpoints` tables and governance endpoints/UI, Eval Memory Ablation, `search_visitor_memory`, custom `compactor.go` / `history.go`, and `visibility: "internal"` operator internal notes.

## [2.1.0] - 2026-12-06

### Added
- **Milestone 006 — Realistic Commerce Operations & Audited CRM PII (`sample-commerce`, `internal/ecommerce`, `web`)**:
  - **Composite Payment Breakdown & Multi-Channel Refund Ledger**: Extended `commerce.orders`, `commerce.refunds`, and server-side `FOR UPDATE` refund computation with `subtotal_cny`, `coupon_discount_cny`, `balance_deducted_cny`, `shipping_fee_cny`, and `cash_paid_cny` plus independent refund channel settlement states (`cash_refund_status`, `balance_refund_status`, `coupon_restore_status`), paired with a mandatory policy rule forbidding LLM mental math on refund splits.
  - **Immutable Item Snapshots, Split-Parcel Fulfillment & Check-First Guard**: Added `commerce.order_parcels`, `commerce.shipment_events.parcel_id`, frozen `item_snapshot_json` purchase records, and `fulfillment_state` (`partial_shipped`, `fulfillment_uncertain`, `fulfillment_pending`), showcased via canonical demo orders `ORD-50001` (2-warehouse split shipment + composite payment) and `ORD-50002` (post-payment warehouse timeout enforcing check-first verification before any refund or duplicate checkout).
  - **Electronic Invoice & Red-Flush Lifecycle**: Wired `query_invoice`, `request_invoice`, and `red_flush_invoice` ADK tools backed by `commerce.invoices` red-flush state (`red_status`) and saved `commerce.invoice_profiles` synced with cross-session `Visitor Memory` prefill; updated terminal followup prompts to render dedicated bilingual invoice confirmation & VAT review guidance.
  - **Visitor 6-Tab Order Picker & Audited Desk CRM PII Reveal**: Expanded `GET /api/v1/visitor/orders` and `OrderCard` to support 6 filter tabs (`all`, `pending_shipment`, `in_transit`, `delivered`, `after_sales`, `invoiceable`), Workspace human service-hour hints, composite pay / multi-parcel badges, and expandable checkout snapshots; masked buyer phone numbers (`138****5678`) and street-level addresses by default in Desk CRM with RBAC-gated audited reveal (`POST /api/v1/desk/conversations/{id}/crm/reveal`, `crm.pii_revealed` audit log, 60-second client auto-remask).
  - **Milestone 006 E2E & Trajectory Suite Expansion**: Added `E23`–`E26` offline trajectory cases (`eval/trajectory_eval_test.go`, bringing the deterministic gate to `26/26 × pass^3`) and `web/e2e/commerce-v6.spec.ts`.
- **Multi-User E-Commerce Storefront & Live Concierge Dock**: Editorial Open-Canvas Storefront (`Vera Studio`) at `/` with illustrated product cards, one-click Friend Demo account registration, simulated checkout, 6-tab customer order portal, WeCom KF modal, and floating live concierge dock.
- **Multi-Channel Web Embeds (`embed_channels`)**: Isolated multi-site embed channels managed in Desk Settings with canonical `/vera-widget.js` (`window.Vera` SDK), `/embed/:channelId` iframe entry, dual-token exchange (`vera_em_*` → `vera_ems_*`), CSP `frame-ancestors` policy endpoint, HMAC session signature rotation, per-channel/IP rate limits, dedicated Agent/Skill bindings, and SSRF-checked HMAC-signed webhooks.
- **Operator Desk Embed Mode & Host SSO**: Frameless `/desk?embed=1` view for ERP/CRM embedding backed by single-use 60s SSO tickets (`/api/v1/auth/sso/ticket`, `/api/v1/auth/sso/exchange`), `DESK_SSO_SECRET`, `DESK_FRAME_ANCESTORS` CSP headers, and origin-verified `postMessage` navigation sync.
- **Full Feishu / Lark & WeCom / WeCom KF Integration**: Bidirectional WebSocket long-connection (including interactive in-card approval actions) and HTTP callback modes, `/help`/`/info`/`/clear`/`/stop`/`/human` slash commands, Feishu CardKit v1 streaming updates and thread/DM fallback, WeCom AI Bot WS streaming frames, Redis HA leader election, encrypted media downloads, burst `debounce_ms` preemption, and unified `IMManager` turn execution.
- **Skill-Group Keyword Routing & Employee IM Auto-Dispatch**: Configurable `priority_weight`, `auto_route_keywords`, and fallback WeCom/Feishu assignees per skill group, agent `wecom_userid` / `feishu_open_id` profile binding, and `IMDispatcher` automatic WeCom KF handoff transfers, WeCom DMs, and Feishu interactive handoff cards.
- **Governed Visitor Memory 2.0 & Compaction Checkpoints**: Native PostgreSQL + `pgvector` cross-session customer memory featuring debounced FastModel LLM distillation (`rules_only`/`auto`/`off`), resident-trait + hybrid lexical/`pgvector` RRF situational recall, XML data-isolation injection defense, read-only `search_visitor_memory` tool, pending inference confirmation/rejection with 30-day suppression, superseded history chain, generation-fenced clear-all compliance, workspace/profile/visitor switches, and persistent rolling conversation compaction checkpoints (`conversation_compaction_checkpoints`).
- **AIDE/CARE Governance, 199-Case Bilingual Eval Expansion & Performance Optimization**:
  - Expanded `testdata/evals/` to **8 datasets / 199 cases** adding SOP-Maze (`16`), VitaBench & Meeseeks (`24`), ASAPP ABCD (`24`), and Chinese Real-Human Complaints (`36`), plus Memory Ablation UI (`off` vs `on`), CARE blind Auto-QA, Trusted-AB delta stats, Resolve Memory Flush, and automated RSI evolution loops (`000019`–`000021`).
  - Added `LLM_DISABLE_THINKING` flag, OpenCode Go catalog/routing support, decoupled multimodal paste/drop image upload prior to turn submission, and fast-path rerank skip to cut TTFT.
- **Runtime Guardrails, Knowledge RAG 2.0, Safe Mock Replay & Commercial Ops Loop**:
  - **Runtime Guardrails & Compliance**: Tool-output Spotlighting (`<tool_data_...>` hex-delimited blocks), indirect prompt injection detection + redacted audit logging, refund parameter cap enforcement, customer PII masking executed prior to compliance keyword filtering (`block`/`mask`/`review`), real-time premature-refund claim streaming interception with automatic escalation, and max-tool-iteration exhaustion fallback + handoff.
  - **Knowledge RAG 2.0 & Agentic Retrieval**: Pure-Go MMR diversity deduplication, question-only FAQ indexing with authoritative full-answer hydration, short document chunk neighbor expansion (`±1`), `AgentProfile.KBCategories` scoped retrieval across web/embed/IM channels, workspace-isolated read-only `search_knowledge` & `read_document` tools, and automatic `kb_generation` versioning on KB or prompt edits.
  - **Eval Studio Safe Mock Replay**: `POST /api/v1/desk/evals/replay` re-running historical visitor conversations against candidate prompts/profiles with live read-only lookups while intercepting write/handoff actions in-memory with zero database mutations.
  - **Commercial Ops Loop**: Persistent `csat_surveys` (conditional low-score negative tags & Resolve invite, `GET/POST /api/v1/visitor/conversations/{id}/csat`, Desk Metrics CSAT summary), approval SLA expiration (`expires_at` + background sweeper) and separated `execution_status` with manual retry (`POST /api/v1/desk/approvals/{id}/retry-execution`), 4-field structured wrap-up summary (`background` / `customer_issue` / `progress` / `resolution`), generation-fenced FAQ `semantic_cache_entries`, per-model USD cost estimation + workspace/visitor daily quota gates, and Desk Settings / Approvals / Metrics / Eval Studio UI controls.

### Changed
- **Desk UX Declutter & Flush Runtime Control Plane**:
  - Redesigned `/desk/runtime` Models & Routing tab (`RuntimeModelsTab`) into deduplicated flush list rows with short capability pills, per-slot inline health/latency probing, and a collapsible curated reference catalog; decluttered `SettingsPolicyPanel` by removing the oversized top banner and adding catalog-backed `<datalist>` model hints.
  - Grouped secondary developer tabs inside `DeskSettingsPage`, folded Eval Studio `Replay` & `RSI` under an expandable `Labs` toggle and collapsed advanced run options inside `<details>`, visually separated Knowledge Base authoring vs diagnostic tabs, locked acted terminal card actions, and removed duplicate action buttons on compact widget headers.
- **Single-Source Cleanup & Read-Only Handoff Hardening**: Consolidated standalone embed delivery onto canonical `internal/handlers/widgetsdk` (`/vera-widget.js`), removed redundant `/widget.js` routes and dual JSON response aliases, replaced adapter proxy glue with `channel.ReplySender` + `IMManager.HandleWebhookMessage`, enforced single widget source via `TestSingleWidgetSDKSource`, hardened `escalate_to_human` schema/fallback coercion, and prevented unnecessary auto-escalation on read-only tracking queries.

## [2.0.0] - 2026-12-04

### Added
- **Vera 2.0 ADK-Go v2 Native Runtime & Surfaces**:
  - Migrated the assistant runtime, Copilot (`NewCopilotAgent`), Eval Studio Judge (`NewJudgeAgent`), multi-provider routing (`ResilientRouter` across OpenAI Completions/Responses, Anthropic, and Gemini), and guardrail plugin (`NewGuardrailPlugin`) onto `google.golang.org/adk/v2` (`v2.9.0`), removing `github.com/felinics/twilight` completely.
  - Added PostgreSQL-backed ADK persistence (`PGSessionService`, `PGArtifactService`, `PGMemoryService`) via migration `000015_adk_runtime_and_channel_outbox` and `sqlc` queries, plus `MergedSkillSource` combining embedded and dynamic workspace SOP skills.
  - Added auth-gated ADK REST & AppInfo endpoints (`/api/v1/adk/*`, `GET /api/v1/adk/list-apps`, `GET /api/v1/adk/apps/vera/app-info`), public A2A discovery card (`GET /.well-known/agent-card.json`) & auth-gated A2A JSON-RPC surface (`/api/v1/a2a/*`), and `vera adk` universal CLI subcommand (`console` + `web`).
  - Unified OpenTelemetry tracing & logging onto a single global `adk/v2/telemetry` TracerProvider & LoggerProvider shared by Vera, Langfuse OTLP, and ADK REST debug processors.
  - Added PostgreSQL runtime persistence fences (`internal/runtimefence`) guarding assistant writes against preempted, tombstoned, context-cleared, or deleted conversations.
  - Added centralized runtime secret redaction (`internal/redact`) scrubbing configured credentials from structured `slog` logs and ADK tool outputs.
  - Added curated model catalog (`internal/modelcatalog`, `GET /api/v1/desk/models/catalog`), unified multi-channel webhook adapters with inbound deduplication (`internal/channel` for Feishu, WeCom, WeCom KF, WeChat MP, and Generic Webhook), and durable PostgreSQL outbound outbox with dead-letter retry (`GET /api/v1/desk/channels/outbox`, `POST /api/v1/desk/channels/outbox/{id}/retry`).
  - Added AST architectural boundary and security guard tests (`internal/arch`) mechanically enforcing zero retired runtime imports, single global OTel provider registration, zero shell/syscall execution in customer-facing packages, clean package layering, and zero direct SQL in v2 services.
- **Vera 2.0 Open-Canvas Conversational Workspace & Runtime Control Plane**:
  - Redesigned both Customer Portal and Operator Desk onto an open-canvas conversational workspace (`@vera/ui`) with unboxed prose replies, floating frosted composers (`.composer-glass`), topbar scroll feathering (`.topbar-scroll-fade`), compact `WorkLogRow` execution traces with `.live-tool-shine`, and the refreshed Vera brand icon (`vera-icon.png`).
  - Added the **ADK Runtime & Channels Control Plane** (`/desk/runtime`) to inspect active model catalog & routing slots, ADK/A2A discovery status, and durable channel outbox deliveries with one-click dead-letter retry.
  - Refreshed bilingual documentation (`README.md`, `README_EN.md`, `AGENTS.md`, `packages/ui/DESIGN.md`, and VitePress `docs-site/`), bilingual Vera 2.0 screenshots (including `desk-runtime.png`), and the 1080p Frame-0 promo poster.
- **Preempt-Cancel Follow-Up Messages & External IM Burst Debounce**:
  - Rapid visitor follow-up messages on `/api/v1/visitor/conversations/{id}/messages` now preempt-cancel any in-flight AI run (`superseded_by_new_message`), acquire the conversation lock cleanly, and generate a single coherent reply over the full PostgreSQL message history; `VisitorChatPage` allows typing and sending follow-ups mid-stream without waiting for manual stop.
  - Wired `RunRegistry`, per-conversation lock preemption, human-handling short-circuit (`routed_to_operator`), and optional per-channel `config.debounce_ms` burst coalescing into `/api/v1/channels/{id}/webhook` (ready for Feishu Bot, WeCom, and WeChat MP burst messages).

## [0.2.0] - 2026-11-29

### Added
- **Structured UI Cards & Action Protocol**:
  - Added whitelisted `logistics_timeline` (auto-attached by `query_shipping` with anomaly highlights and one-tap quick actions) and `after_sales_options` (via `present_after_sales_options` tool) structured UI cards rendered in both Mobile H5 Customer Portal (`VisitorChatPage`) and Operator Desk (`DeskWorkbenchPage`).
- **Active AI Run Registry & Instant Cancellation**:
  - Added Redis Pub/Sub `realtime.RunRegistry` (`internal/realtime/run_registry.go`) and `POST /api/v1/visitor/conversations/{id}/cancel`, emitting `RUN_CANCELED` SSE events so visitors can stop in-flight AI generation immediately and operator handoff interrupts active LLM streams cleanly.
- **Event-Driven ACD Smart Queue Auto-Assignment**:
  - Added operator concurrency capacity & skill groups (`operators.max_concurrent_chats`, `operators.skill_groups`), workspace `auto_assign_enabled`, `PATCH /api/v1/desk/profile/capacity`, and `POST /api/v1/desk/acd/drain` for least-loaded automatic routing when conversations enter human queue, operators come online, or slots free up.
- **Desk Efficiency Suite (Macros, Snooze, Tags, Canned Responses & Working Hours)**:
  - Added one-click Desk Macros (`desk_macros`, `/api/v1/desk/macros/*`), Conversation Snooze (`conversations.snoozed_until` with automatic ticker wake-up), persistent conversation tags, `/` slash-triggered Canned Responses (`canned_responses`), Working Hours routing (`workspace_settings.working_hours*`) with off-hours offline leave-message fallback, and declarative `Event → Conditions → Actions` automation rules.
- **Non-Destructive AI Context Clearance Barrier**:
  - Added `conversations.context_cleared_at` and system barrier markers (`metadata.event == "context_cleared"`) via `POST /api/v1/desk/conversations/{id}/clear-context` and `POST /api/v1/visitor/conversations/{id}/clear-context`, letting operators or visitors reset the AI prompt window while preserving full history in PostgreSQL for Desk audit & Auto-QA.
- **Real-Time Visitor Emotion/Intent Insights & Storefront Activity Trail**:
  - Added `visitor_insights` and `visitor_activities` tables, zero-latency deterministic sentiment/intent analysis (`AnalyzeVisitorTurn`), `POST /api/v1/visitor/activities` + `/widget.js` `window.Vera.trackEvent(...)`, `GET /api/v1/desk/conversations/{id}/insights`, AI prompt injection (`<visitor_recent_activity>`), and Desk CRM real-time mood/intent & activity timeline cards.
- **SSRF-Safe Website URL Knowledge Base Import**:
  - Added `internal/knowledge/url_ingest.go` (`ValidatePublicURL` + dial-time & redirect SSRF blocking of private, loopback, CGNAT, and cloud-metadata IP ranges), `POST /api/v1/desk/knowledge/import-url`, and a Desk Knowledge Base **Import from URL** modal.
- **Enterprise 4-Tier RBAC, Team Invitations & Public Sandbox Anti-Abuse**:
  - Added 4-tier hierarchical RBAC (`owner > admin > operator > viewer`), member management, single/multi-use workspace invitation links (`/api/v1/desk/invitations`, `/api/v1/auth/invitations/{token}/accept`), token revocation on password reset/deactivation, and dual-window rate-limited ephemeral demo sandboxes with turn quotas and background cleanup.
- **Two-Stage Input Guardrail, Internal Note Isolation & Governed Visitor Memory**:
  - Added fast prompt-injection / jailbreak pre-checks, strict exclusion of operator private internal notes (`metadata.visibility == "internal"`) from LLM prompts and visitor APIs, and tiered cross-session visitor memory (`stable` vs. `ephemeral` with conflict-key replacement and TTL expiry).
- **Documentation Site, Promo Video & Bilingual Showcase Refresh**:
  - Added VitePress documentation site (`docs-site/` with dark mode, API reference, architecture & eval guides), embedded 1080p audio product walkthrough video, and refreshed all 13 ZH/EN screenshots.

### Changed
- **Assistant Runtime & Multi-Provider Routing**:
  - Replaced legacy agent framework dependency with an explicit Twilight SDK assistant runtime featuring multi-provider routing (`primary` / `fast` / `fallback`), resilient loop guards, and modular domain services.
- **Transactional Ledger Idempotency Hardening**:
  - Hardened `tool_executions` claim path with atomic `ON CONFLICT` locking and detached writeback context so slow upstream responses never drop ledger state updates.
- **Real CJK/EN PDF Ingestion**:
  - Upgraded PDF parser to extract real CJK & English text cleanly (with `pdftotext` support and sample bilingual PDF fixture).

## [0.1.0] - 2026-11-28

### Added
- **Decoupled Multi-Service Architecture**:
  - Pure Go API server (`cmd/vera`, `:8088`) built on `chi/v5`, `pgx/v5`, ParadeDB PG17 + `pgvector`, and Redis 7.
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
  - Dedicated frontend `web/src/i18n/` (`en.json` & `zh.json`) and backend `internal/i18n/` (`en.json` & `zh.json`) with pre-seeded Chinese Flagship (`default`) and English Global (`global-flagship`) stores.
- **Engineering Quality & Release Automation**:
  - Redis-backed resumable SSE stream buffer (`internal/realtime/stream_buffer.go`, `GET /api/v1/visitor/conversations/{id}/stream/resume`, `X-Vera-Run-ID`, `Last-Event-ID`) for reconnect/reload stream recovery.
  - Desensitized bilingual e-commerce evaluation fixtures (`testdata/evals/ecommerce_aftersales_{zh,en}.json` & `testdata/policies/`).
  - Full `sqlc` coverage across core and `sample-commerce` queries guarded by `scripts/check-sqlc-guard.sh`.
  - Dual-stack linting (`golangci-lint` v2 + ESLint 10 + `pnpm check:i18n` + TypeScript strict check), Playwright E2E test suite (`web/e2e/`), version metadata (`--version` & `/healthz`), modular GitHub Actions workflows (`go-lint.yml`, `backend-test.yml`, `frontend.yml`, `release.yml`), and `scripts/release.sh`.

[Unreleased]: https://github.com/9Ashwin/Vera/compare/v2.1.0...HEAD
[2.1.0]: https://github.com/9Ashwin/Vera/compare/v2.0.0...v2.1.0
[2.0.0]: https://github.com/9Ashwin/Vera/compare/v0.2.0...v2.0.0
[0.2.0]: https://github.com/9Ashwin/Vera/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/9Ashwin/Vera/releases/tag/v0.1.0
