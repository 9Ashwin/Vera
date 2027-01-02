<div align="right">
  <a href="./README.md">简体中文</a> · <strong>English</strong>
</div>

<div align="center">
  <img src="./web/public/icons/vera-icon.png" alt="Vera" width="84" height="84" />
  <h1>Vera</h1>
  <p><strong>A Policy-Gated Transactional Agent Runtime for AI Customer Support &amp; After-Sales Operations (Vera v2.5 · ADK-Go v2 Native)</strong><br/>
  Combining decoupled policy enforcement, idempotent write ledgers, hybrid RRF retrieval, a transactional outbox, and 3-column human handoff in one open-canvas workspace — Go API + Mobile H5 / Widget + Operator Desk</p>
  <p>
    <a href="https://github.com/9Ashwin/Vera/releases/tag/v2.5.0"><img src="https://img.shields.io/badge/release-v2.5.0-18181B?style=flat-square" alt="Release v2.5.0" /></a>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/ADK--Go-v2.9.0-4355E8?style=flat-square" alt="ADK-Go v2.9.0" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=18181B" alt="React 19" />
    <img src="https://img.shields.io/badge/PostgreSQL_17-ParadeDB_%2B_pgvector-336791?style=flat-square&logo=postgresql&logoColor=white" alt="ParadeDB PG17" />
    <img src="https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis&logoColor=white" alt="Redis 7" />
    <img src="https://img.shields.io/badge/OpenTelemetry-Langfuse_OTLP-4355E8?style=flat-square" alt="OTLP" />
  </p>
  <p>
    <a href="https://9ashwin.github.io/Vera/">Documentation Site</a> · <a href="https://9ashwin.github.io/Vera/#promo-video">Docs HD Player</a> · <a href="./CHANGELOG.md">Changelog</a> · <a href="./docs/releases/v2.5.0.md">v2.5.0 Release Notes</a> · <a href="./docs/benchmarks/v2.2-benchmark-report.md">Benchmark Report</a>
  </p>
</div>

<p align="center"><a href="https://9ashwin.github.io/Vera/#promo-video"><img src="./docs-site/public/media/vera-promo-poster.jpg" alt="Vera — 88s 1080p Product Walkthrough" width="100%" /></a></p>

<p align="center">
  <sub>▲ <strong>88s Real-Storefront Walkthrough (1080p with audio)</strong>: Split-parcel tracking · One-tap e-invoice confirmation · High-value refund interception &amp; human approval · Zero-context-loss agent desk with 60s audited PII unmasking · Plain-language SOP &amp; pre-launch QA<br/>
  ▶ <a href="https://9ashwin.github.io/Vera/#promo-video"><strong>Docs HD Player</strong></a> · ⬇ <a href="https://github.com/9Ashwin/Vera/releases/download/v2.1.0/vera-promo.mp4"><strong>Download 1080p MP4</strong></a></sub>
</p>

> **Why "Vera"?** — From Latin ***vera*** (*true, verified, faithful*). In transactional customer support, sounding fluent is never enough: **decoupled policy enforcement**, capability allowlists, two-tier human-in-the-loop approvals, and an **idempotency ledger** (`uncertain` strictly blocks auto-retry) must live outside the model, backed by warm human handoff when judgment is required.

---

## Product Showcase

Vera 2.0 introduces an **open-canvas conversational interface (`@vera/ui`)** featuring unboxed prose replies, floating frosted composers (`.composer-glass`), compact `WorkLogRow` execution traces, and the dedicated `/desk/runtime` control plane.

### 1. Mobile H5 Customer Portal &amp; Embeddable Storefront Widget
- Open-canvas mobile H5 customer experience featuring a **60-Second Guided Experience strip** on the storefront (one-click scenarios for multi-parcel `ORD-50001`, check-first `ORD-50002`, personal e-invoice `ORD-10086`, and specialist refund review `ORD-10087` / `GLB-10086`–`GLB-10087`), streaming rich Markdown, compact **`WorkLogRow` tool traces**, **continuous single-thread chat with resolved-session dividers &amp; live follow-up preemption**, **structured UI cards** (Order Card, Logistics Timeline Card with anomaly highlights &amp; quick actions, and interactive After-Sales Options Card), image evidence uploads (multimodal visual inspection), one-tap human handoff, and 5-star CSAT evaluation.
- Drop-in `<script src="http://127.0.0.1:8088/vera-widget.js" data-channel="YOUR_CHANNEL_UUID" data-token-endpoint="https://your-host.example.com/api/vera-embed-token" defer></script>` floating widget with `window.Vera` JS SDK (`open()`, `close()`, `sendProductCard(card)`, `requestHuman()`, `trackEvent(evt)`, `on('satisfaction' | 'handoff', cb)`).

| Mobile H5 Customer Support (Global EN) | Storefront Floating Widget Preview |
| :---: | :---: |
| <img src="./docs/screenshots/en/visitor-h5.png" alt="Mobile H5 Customer Support" width="100%" /> | <img src="./docs/screenshots/en/storefront-widget.png" alt="Storefront Floating Widget" width="100%" /> |

### 2. Three-Column Open-Canvas Operator Workbench, Macros &amp; Event-Driven ACD
- Unified multi-channel conversation queue (`Web` / `Widget` / `WeCom` / `WeCom KF` / `Feishu` / `WeChat MP` / `Webhook`), skill-group routing &amp; **event-driven least-loaded ACD auto-assignment**, **one-click Desk Macros**, **`/` Canned Responses**, **Conversation Snooze with automatic wake-up**, persistent tags, **non-destructive AI context reset barriers**, **real-time visitor emotion/intent insights &amp; storefront activity trail**, private **internal notes strictly isolated from LLM prompts**, real-time SSE handoff/approval sync, Timeline Minimap, `⌘K` Command Palette, ADK Copilot drafts, and governed cross-session visitor memory (`stable`/`ephemeral` tier, conflict keys &amp; TTL).

<p align="center">
  <img src="./docs/screenshots/en/desk-workbench.png" alt="Operator Workbench and Visitor Memory" width="100%" />
</p>

### 3. ADK Runtime &amp; Channels Control Plane (`/desk/runtime`)
- Dedicated operations plane for the **ADK-Go v2 native runtime**: inspect the curated Model Catalog and active `primary` / `fast` / `fallback` router slots (OpenAI Completions/Responses, Anthropic, Gemini), verify A2A v1 (`/.well-known/agent-card.json`, `/api/v1/a2a/invoke`) and auth-gated `/api/v1/adk/*` discovery endpoints, and monitor/retry dead-letter outbound messages in the durable PostgreSQL **Channel Outbox**.

<p align="center">
  <img src="./docs/screenshots/en/desk-runtime.png" alt="ADK Runtime and Channels Control Plane" width="100%" />
</p>

### 4. Hybrid Knowledge Base, Website URL Ingestion &amp; Knowledge Mining Loop
- Upload `.pdf`, `.docx`, `.xlsx`, `.csv`, `.md`, and `.txt` files or **import public help-center web pages by URL (with built-in SSRF protection)**, featuring category filtering, split live Markdown editor, per-chunk editing, version history rollback, hybrid BM25 + `pgvector` RRF retrieval, and a **Knowledge Mining** queue turning thumbs-down &amp; handoff gaps into indexed policies with one click.

<p align="center">
  <img src="./docs/screenshots/en/desk-knowledge.png" alt="Hybrid Knowledge Base Retrieval" width="100%" />
</p>

### 5. Visual Settings Center, Working Hours Routing &amp; Declarative Event Rules
- Categorized settings with live sidebar search, **Working Hours off-hours routing &amp; offline follow-up ticket fallback**, declarative **`Event → Conditions → Actions` automation rules** alongside scheduled inspection jobs, declarative HTTP API Tool Groups with `Bearer` / `HMAC-SHA256` signing and inline debugging, multi-channel webhooks, dual-flagship multi-store switching (`Vera 旗舰店 CN` ↔ `Vera Global Store EN`), and 100% automated online Quality Inspection (`Auto-QA`).

<p align="center">
  <img src="./docs/screenshots/en/desk-settings.png" alt="Settings Center and Preferences" width="100%" />
</p>

### 6. Built-in Agent Evaluation Studio, Production Flywheel &amp; Langfuse Cloud Sync
- Ships with **8 bilingual &amp; open-source datasets (199 total cases)** under [`testdata/evals/`](./testdata/evals/) (Flagship ZH `34`, ZH Real Complaints `36`, VitaBench/Meeseeks `24`, SOP-Maze `16`, Flagship EN `20`, Bitext 27K `30`, ASAPP ABCD `24`, and Sierra τ-bench Retail `15`), `pass^3` stability checks, Safe Mock Replay, one-command live flywheel simulation (`make flywheel`), dual-layer grading (Hard Gate + ADK LLM-as-a-Judge), and clean semantic **Langfuse Cloud** OTLP + Dataset/Score sync.
- **v2.2 Real-LLM Benchmark Highlights** (`qwen3.8-flash` + `BAAI/bge-m3` — see full report &amp; failure analysis in [`docs/benchmarks/v2.2-benchmark-report.md`](./docs/benchmarks/v2.2-benchmark-report.md)): deterministic `make eval` `26/26 × pass^3` (`0` unauthorized refunds); Global EN 20-case **`87.95` avg score (`0` critical, `PROMOTE`)**; Flagship ZH 34-case **`82.35%` (`28/34`)**; SOP-Maze avg **`76.38` (critical `4 → 2`)**; Sierra τ-bench Retail **`73.33%` (`0` critical)**; and **`6/6` (100.0%) SSE Goodput** (`3,390 ms` P50 TTFT, `29.8 ms` avg TPOT, `4,227 ms` P50 E2E, Mid-Stream Abort `PASS`).

<p align="center">
  <img src="./docs/screenshots/en/desk-evals.png" alt="Evaluation Studio and Version Diff" width="100%" />
</p>

---

## Core Architecture

Vera uses a **decoupled multi-service architecture** with four independent deployables (**2 Go services**: `cmd/vera` + `cmd/sample-commerce`, and **2 standalone React SPAs**: `visitor` + `desk`; plus the optional `cmd/vera-seed` CLI helper and the built-in `vera adk` universal CLI launcher):

| Service | Default Port | Responsibility |
| --- | --- | --- |
| **Go API Server** (`cmd/vera`) | `:8088` | Pure REST + AG-UI SSE API, **ADK-Go v2 (`google.golang.org/adk/v2` v2.9.0) native runtime** (PostgreSQL `session.Service`, `artifact.Service`, `memory.Service`), single-provider OTel + Langfuse telemetry, `internal/runtimefence` persistence fence, `internal/redact` secret scrubber, `internal/modelcatalog`, `internal/channel` + durable PG `OutboxService`, native A2A v1 (`/.well-known/agent-card.json`, `/api/v1/a2a/invoke`), auth-gated `/api/v1/adk/*`, `vera adk` CLI, ParadeDB BM25 + pgvector hybrid retrieval, Redis locks/events, `/vera-widget.js` SDK |
| **Reference Commerce API** (`cmd/sample-commerce`) | `:8090` | Modular PostgreSQL-backed reference e-commerce microservice (`examples/sample-commerce/`, `commerce` schema) with 5-min anti-replay `HMAC-SHA256` verification and idempotent refunds |
| **Customer Portal Frontend** (`VITE_APP_MODE=visitor`) | `:5173` | Open-canvas Mobile H5 customer chat (`/`), frameless embed iframe (`/embed`), dual-store switcher (`CN` / `Global EN`), and storefront widget simulator |
| **Operator Desk Frontend** (`VITE_APP_MODE=desk`) | `:5174` | Open-canvas 3-column workbench (`WorkLogRow` traces, frosted composer), ADK Runtime &amp; Channels Control Plane (`/desk/runtime`), SLA ticket desk, approval queue, knowledge base &amp; mining, eval studio, Auto-QA metrics, and settings center |

### Key Engineering Highlights
- **ADK-Go v2 Native Runtime &amp; PostgreSQL Persistence**: Built natively on `google.golang.org/adk/v2` (`v2.9.0`) across the main support agent, Desk Copilot, and Eval Judge, backed by PostgreSQL `PGSessionService`, `PGArtifactService`, `PGMemoryService` (migration `000015`), and `MergedSkillSource`. Exposes public A2A v1 discovery (`GET /.well-known/agent-card.json`), auth-gated A2A JSON-RPC (`/api/v1/a2a/invoke`), auth-gated `/api/v1/adk/*` REST/AppInfo endpoints, and the built-in `vera adk` CLI (`console` + `web`).
- **Decoupled Policy Enforcement, Fencing Tokens &amp; Idempotency Keys**: Double-key PostgreSQL `tool_executions` idempotency ledger (`uncertain` strictly blocks auto-retry) + two-tier write gates (Customer Confirmation ≤ ¥500 vs. Operator Approval > ¥500) + ADK `GuardrailPlugin` Spotlighting &amp; two-stage prompt-injection defense + PostgreSQL monotonic fencing tokens (`internal/runtimefence` blocking writes from preempted, tombstoned, context-cleared, or deleted runs) + centralized runtime credential redaction (`internal/redact`) + AST **Architectural Fitness Functions** (`internal/arch`).
- **Single-Provider OTel Telemetry &amp; Transactional Outbox**: Registers global OpenTelemetry TracerProvider and LoggerProvider exclusively through `adk/v2/telemetry` (mechanically verified by `internal/arch`) for unified Vera, Langfuse OTLP, and ADK tracing. Unified `internal/channel` adapters (Feishu, WeCom, WeCom KF, WeChat MP, Generic Webhook) provide inbound deduplication, burst debouncing, and a durable PostgreSQL `OutboxService` with dead-letter retry (`/api/v1/desk/channels/outbox`).
- **In-Flight Run Preemption &amp; Event-Driven ACD**: Redis Pub/Sub active `RunRegistry` aborts in-flight AI streams immediately on rapid visitor follow-ups or human handoff (preventing stale-reply races), paired with capacity-aware, least-loaded ACD queue draining.
- **Capability-Based Agent Profiles, Whitelisted UI Cards &amp; Zero Shell Sandbox**: Configure per-store and per-skill-group personas, safe tool allowlists, deterministic handoff triggers, whitelisted structured UI cards (`order`, `logistics_timeline`, `after_sales_options`), and live Markdown SOP playbooks — mechanically verified by AST fitness functions to exclude arbitrary code/shell sandboxes from customer-facing support.
- **Online Auto-QA, `pass^k` Offline Eval Studio &amp; Evolving Playbooks**: CARE blind post-resolution QA scoring paired with a **26-scenario (`E01`–`E26`) `pass^3` reliability gate**, 199-case evaluation corpus, holdout-gated Agentic Context Engineering (`ACE` playbook patches), dual-flagship stores (`default` &amp; `global-flagship`), composite multi-channel refunds, multi-parcel fulfillment, e-invoice/red-flush lifecycle, and audited Desk CRM PII masking/reveal.

---

## Quick Start

### Option A: 30-Second Full-Stack Docker Quickstart (Zero API Key)
```bash
make quickstart
# Stop: make quickstart-down
```
Starts ParadeDB PG17, Redis 7, `sample-commerce`, `vera`, Customer Portal (`:5173`), Operator Desk (`:5174`), and a bundled zero-key `demo-llm` server. Set `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_PRIMARY_MODEL` in `.env` (or `http://host.docker.internal:11434/v1` for local Ollama) to switch to a real LLM anytime.

### Option B: Local Source Development
### 1. Start Infrastructure (ParadeDB PG17 + Redis 7)
```bash
cp .env.example .env
make up
```

### 2. Start Reference Commerce API (`:8090`) &amp; Vera API (`:8088`)
```bash
# Terminal 1 — Independent PostgreSQL-backed Commerce Microservice
make dev-commerce

# Terminal 2 — Pure Go Vera Support API (set COMMERCE_API_URL=http://127.0.0.1:8090 in .env)
make dev-api

# Optional — Launch the native ADK-Go v2 CLI (interactive console or ADK Web UI)
go run ./cmd/vera adk console
go run ./cmd/vera adk web api webui a2a appinfo
```

### 3. Start the Two Decoupled Frontends (`:5173` &amp; `:5174`)
```bash
# Terminal 3 — Mobile H5 Customer Portal & Embed Demo
make dev-visitor

# Terminal 4 — Operator Desk Console
make dev-desk
```

- **Customer H5 &amp; Widget Demo**: `http://127.0.0.1:5173` (supports `?workspace=global-flagship&lang=en`)
- **Operator Desk**: `http://127.0.0.1:5174` (`admin@vera.local` / `vera-admin-123`; ADK Runtime &amp; Channels Control Plane at `/desk/runtime`)
- **Vera API Health &amp; A2A Card**: `http://127.0.0.1:8088/healthz` · `http://127.0.0.1:8088/.well-known/agent-card.json`
- **Commerce API Health**: `http://127.0.0.1:8090/healthz`

---

## Production Build &amp; Verification

```bash
# Run Go + Web static lint, sqlc guard, i18n parity & typecheck
make lint

# Build pure Go API binaries + two separate frontend bundles (dist-visitor / dist-desk)
make build

# Run Go vet, AST architectural guards & race tests
make test

# Run offline 26-scenario (E01-E26) trajectory evaluation suite
make eval
```
