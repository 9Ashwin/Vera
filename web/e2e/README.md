# Vera Frontend E2E Tests (`web/e2e/`)

Isolated Playwright end-to-end tests covering Customer Storefront / `/embed`, Milestone 006 realistic commerce operations, Operator Desk, RBAC isolation, sandbox lifecycle, and mobile responsiveness via a deterministic OpenAI-compatible mock LLM (`scripts/e2e-mock-llm.mjs`) on dedicated test ports and PostgreSQL/Redis test DBs.

## Covered Flows

- **`storefront-and-embed.spec.ts`**: Storefront registration & simulated checkout, `/embed` multi-order disambiguation, interactive confirmation cards, EN Global Store, and Redis SSE stream resume.
- **`commerce-v6.spec.ts`**: 6-tab Order Picker, `ORD-50001` multi-parcel/composite-pay snapshot, `ORD-10086` e-invoice confirmation, `ORD-50002` `fulfillment_uncertain` check-first guard, and Desk CRM PII masking & audited 60s reveal.
- **`desk-admin-full.spec.ts`**: English & Chinese Operator Desk walkthrough across Inbox, Approvals, Tickets, Knowledge Base & SOP Playbooks, Eval Studio, Metrics & Auto-QA, Runtime & Channels (`ADK & A2A`), and Settings (`Agent Profiles`).
- **`desk-rbac-isolation.spec.ts`**: `admin` / `operator` / `viewer` RBAC permissions, token revocation on deactivation, and viewer write-denial checks.
- **`sandbox-friend-lifecycle.spec.ts`**: Isolated public Sandbox workspace creation, Friend onboarding, workspace-scoped session keys, human handoff roundtrip, and cross-workspace isolation.
- **`responsive.mobile.spec.ts`**: Mobile `390×844` layout overflow and viewport hygiene checks.

## Running Locally

```bash
GOTOOLCHAIN=auto ./scripts/run-e2e.sh --build --bench
```
