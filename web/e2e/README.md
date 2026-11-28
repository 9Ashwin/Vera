# Vera Frontend E2E Tests (`web/e2e/`)

Playwright end-to-end tests covering both decoupled frontends against a live Vera backend (`:8088`) and reference commerce service (`:8090`).

## Covered Flows

- **`visitor-portal.spec.ts`**:
  - Mobile H5 Customer Portal renders in English (`global-flagship`) and Chinese (`default`) with zero console/page errors.
  - Storefront Widget mode mounts cleanly and opens the embedded support chat.
  - Sending a message streams over SSE and is replayable via `GET /api/v1/visitor/conversations/{id}/stream/resume` (Redis Stream Buffer).
- **`desk-e2e.spec.ts`**:
  - Operator Desk authentication, multi-store switching (`Vera Global Store` EN ↔ `Vera 旗舰店` ZH), and Workbench rendering.
  - Declarative **Agent Profiles** tab (`Settings → Agent Profiles`) lists safe profiles and enforces the zero-sandbox boundary.
  - **Knowledge Base** & live editable **SOP Playbooks** (`workspace_skills`) CRUD verification.
  - **Eval Studio**, **Tickets**, and **Metrics & Auto-QA** render cleanly in English with zero console errors.

## Running Locally

Start the local stack (`make dev-commerce`, `make dev-api`, `make dev-visitor`, `make dev-desk`), then run:

```bash
cd web
pnpm test:e2e
```
