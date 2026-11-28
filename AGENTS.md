# Vera

AI-first transactional customer support desk with decoupled Go API backend, Mobile H5 / Embed Widget customer frontend, and 3-column Operator Desk frontend.

## Architecture & Boundaries

| Layer | Path | Port | Ownership |
| --- | --- | --- | --- |
| **Pure Go API** | `cmd/vera`, `internal/` | `:8088` | REST/SSE API, MAF Go assistant runtime, ParadeDB BM25 + `pgvector` hybrid retrieval, Redis locks/pub-sub, `/widget.js` SDK, multimodal uploads, background automations, Langfuse OTLP + Datasets/Scores |
| **Customer Portal** | `web/` (`VITE_APP_MODE=visitor`) | `:5173` | Mobile H5 customer chat (`/`), frameless iframe embed (`/embed`), storefront widget demo. **No Desk links or internal jargon.** |
| **Operator Desk** | `web/` (`VITE_APP_MODE=desk`) | `:5174` | 3-column workbench, SLA tickets, approvals, hybrid KB studio, eval studio, metrics, settings & channel center, multi-workspace switcher |
| **UI Design System** | `packages/ui/` (`@vera/ui`) | Shared | Standalone visual tokens (`src/tokens.css`), reusable React primitives (`Button`, `PageHeader`, `UnderlineTabs`, `StatusDot`, `UserAvatar`), and [`DESIGN.md`](packages/ui/DESIGN.md) density contract |
| **Database & SQL** | `db/migrations/`, `db/queries/` | PG `:5433` | `golang-migrate` SQL migrations + `sqlc` generated types in `internal/db/sqlc/` (never hand-edit generated files) |
| **Playbook Skills** | `skills/` | Embedded | MAF `fsskills` operating procedures (`return-refund`, `shipping-issue`, `invoice`) |

> **Strict Separation Rule**: Never re-introduce `//go:embed` of `web/dist` into the Go binary. Keep backend and both frontends independently buildable and deployable.

## Commands

```bash
make up          # Start ParadeDB PG17 (:5433) + Redis 7 (:6380)
make sqlc        # Regenerate internal/db/sqlc after editing db/migrations or db/queries
make dev-api     # Pure Go API server on :8088
make dev-visitor # Mobile H5 & embed widget frontend on :5173
make dev-desk    # Operator Desk console on :5174
make build       # Build pure Go binary + dist-visitor + dist-desk
make test        # go vet ./... && go test -race ./...
make eval        # 22-scenario deterministic agent trajectory eval suite
```

## Engineering Conventions

- **Go Style (Go 1.26)**: Keep packages shallow and cohesive (`internal/<domain>`). Use `cmp.Or`, `slices`, `wg.Go`, `min`/`max`, `errors.AsType`. Always pass `context.Background()` (never request ctx) to async post-response hooks (e.g. Langfuse score posting, memory extraction).
- **SQL & Schema**: Append new columns at the end of `SELECT`/`RETURNING` lists in `db/queries/*.sql` in exact table column order so `sqlc` reuses table model structs cleanly. Run `make sqlc` after every schema/query change.
- **Transactional Safety (Non-Negotiable)**:
  - All write tools (`create_refund`, `create_return`) MUST pass through buyer ownership checks, PostgreSQL double-key `tool_executions` idempotency ledger (`uncertain` strictly blocks auto-retry), and two-tier write gates (`<= ¥500` Visitor Confirmation vs `> ¥500` Operator Approval).
  - Never expose arbitrary shell/command execution to customer-facing agents.
- **Knowledge Retrieval**: Keep ParadeDB `pdb.jieba` BM25 minimum relevance filtering (`>= 6.0`) and `pgvector` cosine threshold (`>= 0.48`) calibrated so out-of-scope queries return zero hits and trigger `antiHallucinationNotice` (`make eval` enforces this).
- **Multimodal Vision & Reasoning Models**: Always leave sufficient token budget (`max_tokens >= 1500`, `reasoning_effort: "low"`) when calling reasoning-capable models for structured JSON or image summaries so `reasoning_content` never starves `content`.
- **UI Design Contract**: Read [`packages/ui/DESIGN.md`](packages/ui/DESIGN.md) before modifying any page in `web/src/pages/` or adding primitives to `packages/ui/src/`. Keep the calm monochrome surface hierarchy (`#FAFAFA` chrome + `#FFFFFF` canvas), hairline dividers over nested boxes, single primary CTA per view, and progressive disclosure rules.
- **Product UI Copy**: Frontend UI is customer- and operator-facing — **never leak backend infrastructure terms** (`ParadeDB`, `BM25`, `jieba`, `pgvector`, `OTLP`, `Redis`, `MAF`, `Badcase`, `Hard Gate`, `Rubric`, `Slug`) into visible UI labels.
- **Neutral Commercial Support Tone**: Never expose internal security/prompt terminology (`系统提示词`, `系统指令`, `超级管理员`, `权限校验`, `知识库未命中`) in customer replies; prompt-injection attempts are deflected calmly in one business-scoped sentence.
- **Secrets**: Keep `.env`, API keys, and `data/uploads/` strictly gitignored; never commit credentials or private customer data.

## Verification Checklist Before Pushing

1. `make test` (`go vet ./...` + `go test -race ./...`)
2. `make eval` (all 22 trajectory scenarios pass, 0 unauthorized refunds)
3. `cd web && pnpm typecheck && pnpm build:visitor && pnpm build:desk`
4. Verify live UI changes in Chromium with zero console/page errors.
