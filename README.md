<div align="center">
  <img src="./web/public/icons/chat.svg" alt="RelayDesk" width="76" height="76" />
  <h1>RelayDesk</h1>
  <p><strong>AI-First Transactional Customer Support Desk &amp; Human Handoff Platform</strong><br/>
  Decoupled Go API Backend + Mobile H5 Customer App / Embeddable Widget + 3-Column Operator Workbench</p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=18181B" alt="React 19" />
    <img src="https://img.shields.io/badge/PostgreSQL_17-ParadeDB_%2B_pgvector-336791?style=flat-square&logo=postgresql&logoColor=white" alt="ParadeDB PG17" />
    <img src="https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis&logoColor=white" alt="Redis 7" />
    <img src="https://img.shields.io/badge/OpenTelemetry-Langfuse_OTLP-4F46E5?style=flat-square" alt="OTLP" />
  </p>
</div>

---

## Product Showcase

### 1. Mobile H5 Customer Portal &amp; Embeddable Storefront Widget
- Native mobile H5 customer experience with streaming rich Markdown, order cards, image evidence uploads (multimodal visual inspection), one-tap human handoff, and 5-star CSAT evaluation.
- Drop-in `<script src="http://127.0.0.1:8088/widget.js?workspace=default" async></script>` floating widget with `window.RelayDesk` JS SDK (`open()`, `close()`, `sendProductCard(card)`, `requestHuman()`, `on('satisfaction' | 'handoff', cb)`).

| Mobile H5 Customer Support | Storefront Floating Widget Preview |
| :---: | :---: |
| <img src="./docs/screenshots/visitor-h5.png" alt="Mobile H5 Customer Support" width="100%" /> | <img src="./docs/screenshots/storefront-widget.png" alt="Storefront Floating Widget" width="100%" /> |

### 2. Three-Column Operator Workbench &amp; Cross-Session Long-Term Memory
- Unified multi-channel conversation queue (`网页` / `网站挂件` / `企微` / `飞书` / `公众号`), seamless AI-to-human takeover, public replies vs. amber private internal notes, read-only AI reply assistant, and cross-session visitor memory cards (auto-extracted invoice info, shipping preferences, and operator notes).

<p align="center">
  <img src="./docs/screenshots/desk-workbench.png" alt="Operator Workbench and Visitor Memory" width="100%" />
</p>

### 3. Hybrid Knowledge Base (Multi-Format Upload, Chunk Tuning &amp; Revision Rollback)
- Upload `.pdf`, `.docx`, `.xlsx`, `.csv`, `.md`, and `.txt` documents directly with category filtering, split live Markdown editor, per-chunk editing, version history rollback, and hybrid retrieval combining Chinese BM25 (`pg_search` `pdb.jieba`) + `pgvector` cosine similarity via Reciprocal Rank Fusion (RRF).

<p align="center">
  <img src="./docs/screenshots/desk-knowledge.png" alt="Hybrid Knowledge Base Retrieval" width="100%" />
</p>

### 4. Visual Settings Center, Multi-Channel Adapters &amp; Scheduled Automations
- Configure models, vision inspection, refund auto-confirmation limits, custom support policies, embed widget theme/snippet, external tool connectors, multi-channel webhooks, multi-store workspace switching, and scheduled background inspections (SLA ticket escalation, idle session closing, shipping anomaly alerts, and regression checks).

| Embed Widget &amp; Multi-Channel Center | Scheduled Automations &amp; Inspections |
| :---: | :---: |
| <img src="./docs/screenshots/desk-channels-widget.png" alt="Channels and Embed Widget Settings" width="100%" /> | <img src="./docs/screenshots/desk-automations.png" alt="Scheduled Automations" width="100%" /> |

---

## Core Architecture

RelayDesk uses a **decoupled frontend/backend architecture** with three independent deployables:

| Service | Default Port | Responsibility |
| --- | --- | --- |
| **Go API Server** (`cmd/relaydesk`) | `:8088` | Pure REST + SSE API, MAF Go assistant runtime, ParadeDB BM25 + pgvector hybrid retrieval, Redis locks/events, `/widget.js` SDK, multimodal attachment storage, background automation scheduler |
| **Customer Portal Frontend** (`VITE_APP_MODE=visitor`) | `:5173` | Mobile H5 customer chat (`/`), frameless embed iframe (`/embed`), and storefront widget simulator |
| **Operator Desk Frontend** (`VITE_APP_MODE=desk`) | `:5174` | 3-column workbench, SLA ticket desk, approval queue, knowledge base, eval studio, metrics, and visual settings center |

### Key Engineering Highlights
- **Transactional Safety**: Double-key PostgreSQL `tool_executions` idempotency ledger (`uncertain` strictly blocks auto-retry) + two-tier write gates (Customer Confirmation ≤ ¥500 vs. Operator Approval > ¥500).
- **Resilient AI Runtime**: Built on **Microsoft Agent Framework for Go (MAF)** with PostgreSQL history persistence, `primary`/`fast`/`fallback` model router, deterministic degradation chain (`keyword -> menu -> human handoff`), and OpenTelemetry / Langfuse OTLP semantic tracing.
- **Built-in Quality Evaluation**: Versioned datasets, negative-feedback promotion, dual-layer grading (deterministic hard gate + rubric judge), A/B run comparison, and release promotion gates.
- **Multi-Workspace Isolation**: Store/workspace switcher with per-workspace RBAC (`admin`, `operator`, `viewer`), isolated knowledge bases, settings, channels, tickets, and audit logs.

---

## Quick Start

### 1. Start Infrastructure (ParadeDB PG17 + Redis 7)
```bash
cp .env.example .env
make up
```

### 2. Start Pure Go API Backend (`:8088`)
```bash
make dev-api
```

### 3. Start the Two Decoupled Frontends (`:5173` &amp; `:5174`)
```bash
# Terminal 2 — Mobile H5 Customer Portal & Embed Demo
make dev-visitor

# Terminal 3 — Operator Desk Console
make dev-desk
```

- **Customer H5 &amp; Widget Demo**: `http://127.0.0.1:5173`
- **Operator Desk**: `http://127.0.0.1:5174` (`admin@relaydesk.local` / `relaydesk-admin-123`)
- **Pure API Health**: `http://127.0.0.1:8088/healthz`

---

## Production Build &amp; Verification

```bash
# Build pure Go API binary + two separate frontend bundles (dist-visitor / dist-desk)
make build

# Run Go vet & race tests
make test

# Run offline 22-scenario trajectory evaluation suite
make eval
```
