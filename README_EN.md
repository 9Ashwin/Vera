<div align="right">
  <a href="./README.md">简体中文</a> · <strong>English</strong>
</div>

<div align="center">
  <img src="./web/public/icons/vera-mascot.svg" alt="Vera" width="84" height="84" />
  <h1>Vera</h1>
  <p><strong>An open-source AI customer support desk &amp; after-sales workflow framework</strong><br/>
  Bringing policy retrieval, order lookup, approval guardrails, and human handoff into one workspace — Go API + Mobile H5 / Widget + 3-Column Operator Desk</p>
  <p>
    <a href="https://github.com/9Ashwin/Vera/releases/tag/v0.2.0"><img src="https://img.shields.io/badge/release-v0.2.0-18181B?style=flat-square" alt="Release v0.2.0" /></a>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=18181B" alt="React 19" />
    <img src="https://img.shields.io/badge/PostgreSQL_17-ParadeDB_%2B_pgvector-336791?style=flat-square&logo=postgresql&logoColor=white" alt="ParadeDB PG17" />
    <img src="https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis&logoColor=white" alt="Redis 7" />
    <img src="https://img.shields.io/badge/OpenTelemetry-Langfuse_OTLP-4F46E5?style=flat-square" alt="OTLP" />
  </p>
  <p>
    <a href="https://9ashwin.github.io/Vera/">Documentation Site</a> · <a href="https://9ashwin.github.io/Vera/#promo-video">Docs HD Player</a> · <a href="./CHANGELOG.md">Changelog</a> · <a href="./docs/releases/v0.2.0.md">v0.2.0 Release Notes</a>
  </p>
</div>

https://github.com/user-attachments/assets/6aa91cf2-ff10-49ce-89a8-6cd885f41f47

<p align="center">
  <sub>▲ <strong>48s Live Full-Stack Walkthrough (1080p with audio)</strong>: Hybrid RAG streaming &amp; citations · Order tool verification &amp; two-tier refund guardrails · 3-column human takeover &amp; live return-to-AI sync · Knowledge Base / 91-case Eval Studio / 4-tier RBAC</sub>
</p>

> **Why "Vera"?** — From Latin ***vera*** (*true, verified, faithful*). In customer support, sounding fluent is not enough: every answer must stay grounded in **verified store policies and real-time order state**, and every monetary action must pass through a **deterministic approval &amp; idempotency ledger** with seamless human handoff when judgment is required.

---

## Product Showcase

### 1. Mobile H5 Customer Portal &amp; Embeddable Storefront Widget
- Native mobile H5 customer experience with streaming rich Markdown, **instant Stop-Generating cancellation**, **structured UI cards** (Order Card, Logistics Timeline Card with anomaly highlights &amp; quick actions, and interactive After-Sales Options Card), image evidence uploads (multimodal visual inspection), one-tap human handoff, and 5-star CSAT evaluation.
- Drop-in `<script src="http://127.0.0.1:8088/widget.js?workspace=default" async></script>` floating widget with `window.Vera` JS SDK (`open()`, `close()`, `sendProductCard(card)`, `requestHuman()`, `trackEvent(evt)`, `on('satisfaction' | 'handoff', cb)`).

| Mobile H5 Customer Support (Global EN) | Storefront Floating Widget Preview |
| :---: | :---: |
| <img src="./docs/screenshots/en/visitor-h5.png" alt="Mobile H5 Customer Support" width="100%" /> | <img src="./docs/screenshots/en/storefront-widget.png" alt="Storefront Floating Widget" width="100%" /> |

### 2. Three-Column Operator Workbench, One-Click Macros &amp; Event-Driven ACD
- Unified multi-channel conversation queue (`Web` / `Widget` / `WeCom` / `Feishu` / `WeChat`), skill-group routing &amp; **event-driven least-loaded ACD auto-assignment**, **one-click Desk Macros**, **`/` Canned Responses**, **Conversation Snooze with automatic wake-up**, persistent tags, **non-destructive AI context reset barriers**, **real-time visitor emotion/intent insights &amp; storefront activity trail**, private **internal notes strictly isolated from LLM prompts**, real-time SSE handoff/approval sync, Timeline Minimap, `⌘K` Command Palette, and governed cross-session visitor memory (`stable`/`ephemeral` tier, conflict keys &amp; TTL).

<p align="center">
  <img src="./docs/screenshots/en/desk-workbench.png" alt="Operator Workbench and Visitor Memory" width="100%" />
</p>

### 3. Hybrid Knowledge Base, Website URL Ingestion &amp; Knowledge Mining Loop
- Upload `.pdf`, `.docx`, `.xlsx`, `.csv`, `.md`, and `.txt` files or **import public help-center web pages by URL (with built-in SSRF protection)**, featuring category filtering, split live Markdown editor, per-chunk editing, version history rollback, hybrid BM25 + `pgvector` RRF retrieval, and a **Knowledge Mining** queue turning thumbs-down &amp; handoff gaps into indexed policies with one click.

<p align="center">
  <img src="./docs/screenshots/en/desk-knowledge.png" alt="Hybrid Knowledge Base Retrieval" width="100%" />
</p>

### 4. Visual Settings Center, Working Hours Routing &amp; Declarative Event Rules
- Categorized settings with live sidebar search, **Working Hours off-hours routing &amp; offline follow-up ticket fallback**, declarative **`Event → Conditions → Actions` automation rules** alongside scheduled inspection jobs, declarative HTTP API Tool Groups with `Bearer` / `HMAC-SHA256` signing and inline debugging, multi-channel webhooks, dual-flagship multi-store switching (`Vera 旗舰店 CN` ↔ `Vera Global Store EN`), and 100% automated online Quality Inspection (`Auto-QA`).

<p align="center">
  <img src="./docs/screenshots/en/desk-settings.png" alt="Settings Center and Preferences" width="100%" />
</p>

### 5. Built-in Agent Evaluation Studio, Production Flywheel &amp; Langfuse Cloud Sync
- Ships with desensitized bilingual regression suites under [`testdata/evals/`](./testdata/evals/) (20 ZH + 16 EN cases combining flagship policies, Bitext-adapted colloquial intents, τ-bench-style order/tool state assertions, and red-team hard gates), `pass^3` consistency verification, one-command live flywheel simulation (`make flywheel`), dual-layer grading (Hard Gate + LLM-as-a-Judge), A/B version diffing, and clean semantic **Langfuse Cloud** OTLP + Dataset/Score sync.

<p align="center">
  <img src="./docs/screenshots/en/desk-evals.png" alt="Evaluation Studio and Version Diff" width="100%" />
</p>

---

## Core Architecture

Vera uses a **decoupled multi-service architecture** with four independent deployables (**2 Go services**: `cmd/vera` + `cmd/sample-commerce`, and **2 standalone React SPAs**: `visitor` + `desk`; plus the optional `cmd/vera-seed` CLI helper):

| Service | Default Port | Responsibility |
| --- | --- | --- |
| **Go API Server** (`cmd/vera`) | `:8088` | Pure REST + SSE API, Twilight SDK explicit multi-step assistant runtime, ParadeDB BM25 + pgvector hybrid retrieval, Redis locks/events, Online Auto-QA, Knowledge Mining, `/widget.js` SDK, scheduled automations |
| **Reference Commerce API** (`cmd/sample-commerce`) | `:8090` | Modular PostgreSQL-backed reference e-commerce microservice (`examples/sample-commerce/`, `commerce` schema) with 5-min anti-replay `HMAC-SHA256` verification and idempotent refunds |
| **Customer Portal Frontend** (`VITE_APP_MODE=visitor`) | `:5173` | Mobile H5 customer chat (`/`), frameless embed iframe (`/embed`), dual-store switcher (`CN` / `Global EN`), and storefront widget simulator |
| **Operator Desk Frontend** (`VITE_APP_MODE=desk`) | `:5174` | 3-column workbench, SLA ticket desk with preset templates, approval queue, knowledge base &amp; mining, eval studio, Auto-QA metrics, and settings center |

### Key Engineering Highlights
- **Transactional Safety &amp; Two-Stage Guardrail**: Double-key PostgreSQL `tool_executions` idempotency ledger (`uncertain` strictly blocks auto-retry) + two-tier write gates (Customer Confirmation ≤ ¥500 vs. Operator Approval > ¥500) + two-stage prompt-injection guardrail (deterministic canonicalized check + suspicious-only fast-model semantic classifier) + signed HTTP commerce adapter.
- **In-Flight Run Cancellation &amp; Event-Driven ACD**: Redis Pub/Sub active `RunRegistry` aborts in-flight AI streams immediately on Stop Generating or human handoff (preventing stale-reply races), paired with capacity-aware, least-loaded ACD queue draining on handoff, operator login, and chat resolution.
- **Declarative Agent Profiles, Whitelisted UI Cards &amp; Editable SOP Playbooks**: Configure per-store and per-skill-group personas, safe tool allowlists, deterministic handoff triggers, whitelisted structured UI cards (`order`, `logistics_timeline`, `after_sales_options`), and live Markdown SOP playbooks — intentionally excluding arbitrary code/shell sandboxes from customer-facing support.
- **Resilient AI Runtime**: Built on **Twilight SDK (`github.com/felinics/twilight`)** with an explicit multi-step Go agent loop, verbatim reasoning/tool step replay, internal-note context isolation, PostgreSQL history persistence, `primary`/`fast`/`fallback` model router, and OpenTelemetry / Langfuse OTLP semantic tracing.
- **Online Auto-QA &amp; Offline Eval Studio**: 100% post-resolution QA scoring (policy accuracy, safety, etiquette, promise-fulfillment check) paired with a 22-case offline regression gate.
- **Dual-Flagship Multi-Workspace Isolation**: Pre-seeded Chinese Flagship Store (`default`) and English Global Store (`global-flagship`) with isolated knowledge bases, settings, tickets, channels, RBAC, and synced bilingual UX.

---

## Quick Start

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
```

### 3. Start the Two Decoupled Frontends (`:5173` &amp; `:5174`)
```bash
# Terminal 3 — Mobile H5 Customer Portal & Embed Demo
make dev-visitor

# Terminal 4 — Operator Desk Console
make dev-desk
```

- **Customer H5 &amp; Widget Demo**: `http://127.0.0.1:5173` (supports `?workspace=global-flagship&lang=en`)
- **Operator Desk**: `http://127.0.0.1:5174` (`admin@vera.local` / `vera-admin-123`)
- **Vera API Health**: `http://127.0.0.1:8088/healthz`
- **Commerce API Health**: `http://127.0.0.1:8090/healthz`

---

## Production Build &amp; Verification

```bash
# Run Go + Web static lint, sqlc guard, i18n parity & typecheck
make lint

# Build pure Go API binaries + two separate frontend bundles (dist-visitor / dist-desk)
make build

# Run Go vet & race tests
make test

# Run offline 22-scenario trajectory evaluation suite
make eval
```
