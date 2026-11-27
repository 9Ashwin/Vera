# RelayDesk

Production-grade, AI-first customer support desk built with **Go 1.26**, **Microsoft Agent Framework for Go (MAF)**, **PostgreSQL 17 (ParadeDB: `pg_search` BM25 + `pgvector`)**, **Redis 7**, and **React 19 + Tailwind CSS v4**.

## Key Capabilities

- **Modular Monolith**: Single Go binary with embedded React 19 UI (`/chat` Visitor experience + `/desk/*` Operator 3-column workbench).
- **Enterprise Auth & Isolation**: `Workspace` scoping, Operator JWT + revocable Refresh Tokens + RBAC (`admin`, `operator`, `viewer`), Visitor signed Embed Tokens with Redis rate limiting, hashed Workspace API Keys, and `audit_logs`.
- **MAF Assistant Engine**: PostgreSQL `HistoryProvider` (`RequirePerServiceCallHistoryPersistence`), `primary`/`fast`/`fallback` Model Router with circuit-breaker failover, and AG-UI SSE streaming.
- **Deterministic Guardrails & Ledger**: Ownership sequencing middleware, PostgreSQL double-key `tool_executions` idempotency ledger (`uncertain` strictly bars auto-retry), and two-tier write interruption (`Confirmation` ≤ ¥500 vs Operator `Approval` > ¥500).
- **First-Class Human Handoff**: Immediate first-ask human escalation, structured `Handoff Package`, Redis per-conversation lock with burst coalescing, live Operator takeover (public replies vs amber private internal notes), bidirectional return-to-AI, and 1-click CSAT.
- **BM25-First Knowledge Base & SOPs**: ParadeDB `pg_search` BM25 retrieval (zero embedding API dependency, nullable `embedding vector(1536)` column reserved for future hybrid RRF) + anti-hallucination guardrail + MAF `fsskills` `Operating Procedure` playbooks.
- **Observability & Trajectory Eval**: MAF `otelprovider` + `otelpgx` tracing, PostgreSQL `agent_runs` metrics dashboard, and 22-scenario `go test ./eval/...` offline trajectory suite.

## Quick Start

```bash
cp .env.example .env
make up
make web-build
make run
```

Open:
- Visitor Chat Demo: `http://localhost:8080/chat`
- Operator Desk: `http://localhost:8080/desk/login` (`admin@relaydesk.local` / `relaydesk-admin-123`)

## Verification

```bash
make test
make eval
```
