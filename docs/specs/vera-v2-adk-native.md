# Vera 2.0: ADK-Native Customer Support Platform Specification

## Problem Statement

Today, Vera relies on a bespoke, hand-rolled assistant execution loop built atop a thin provider SDK. As customer support workflows grow more complex—spanning multi-turn e-commerce order and after-sales transactions, two-tier human-in-the-loop (HITL) approvals, multi-channel messaging (including WeCom KF), governed cross-session memory, editable workspace SOP playbooks, and continuous evaluation—maintaining custom agent orchestration creates four acute problems for operators, platform engineers, and end customers:

1. **Fragile State, Concurrency, and Persistence Boundaries**: Without standardized session/event storage and transactional persistence fencing, rapid follow-up messages, human handoffs, or mid-run context resets risk race conditions where stale in-flight assistant turns overwrite or append obsolete responses after a conversation has been preempted, cleared, or deleted.
2. **Ad-Hoc Tooling, Multi-Provider Fragility, and Telemetry Duplication**: Custom provider adapters, manual tool-call loops, and parallel custom tracing hooks fragment observability, complicate multi-provider failover and credential safety, and make it hard to expose Vera agents via standard protocols (ADK REST, A2A, or interactive CLI) for external orchestration and automated evaluation.
3. **Unreliable External Channel Delivery**: Synchronous webhook-only outbound dispatch cannot reliably absorb third-party rate limits, transient network failures, or multi-instance horizontal scaling, risking duplicate customer replies or silent message loss on enterprise channels like WeCom KF.
4. **High Maintenance Overhead for Agent Extensions**: Adding governed memory recall, versioned multimodal artifacts, declarative Agent Profiles, no-code HTTP API tools, and multi-agent sub-workflows (copilot drafts, handoff summarization, LLM-as-a-judge evaluation) requires duplicating runtime plumbing instead of composing standard agent primitives.

## Solution

Vera 2.0 migrates Vera's entire agent runtime natively onto Google ADK-Go v2 while preserving 100% of Vera's existing Customer Portal, Operator Desk, REST/SSE APIs, transactional e-commerce safety guarantees, and strict separation between Go binaries and decoupled web frontends.

From the user and operator perspective:
- **Customers** experience faster, interruptible, resumable streaming conversations across Web H5, embedded widgets, and enterprise channels (including WeCom KF), with reliable two-tier confirmation/approval flows for monetary actions and zero stale replies when sending rapid follow-up messages.
- **Operators** retain the exact 3-column Operator Desk workflow—private internal notes that never leak to AI or visitors, non-destructive context clearance barriers, governed visitor memories, editable SOP playbooks, declarative Agent Profiles, copilot reply drafts, no-code API tools, and visibility into durable channel outbox delivery and dead-letter retries.
- **Platform & QA Engineers** gain PostgreSQL-backed ADK session, event, artifact, and memory services; transactional runtime persistence fencing; a unified multi-provider model layer with automatic failover and strict secret redaction; single-provider OpenTelemetry + Langfuse GenAI tracing; durable `SKIP LOCKED` channel outbox delivery; and native ADK REST, A2A, and CLI launcher surfaces for interoperability and deterministic evaluation.

## User Stories

### Customer Chat, Streaming & Preemption

1. As a customer, I want my chat messages to stream incremental AI responses with resilient reconnection, so that I see immediate progress and never lose partial replies on mobile networks.
2. As a customer, I want sending a rapid follow-up message while the assistant is still answering to immediately preempt and cancel the stale in-flight turn, so that the assistant responds coherently to my latest intent instead of answering an outdated question.
3. As a customer, I want to stop an active AI response on demand, so that I can halt an unhelpful answer and rephrase my request immediately.
4. As a customer, I want an operator takeover or handoff to immediately terminate any in-flight AI stream, so that I never receive conflicting messages from both the AI and a human agent.

### History Isolation, Internal Notes & Context Barriers

5. As an operator, I want private internal notes recorded on a conversation to remain strictly invisible to both the customer and the AI prompt history, so that team members can collaborate internally without leaking sensitive commentary.
6. As an operator, I want to trigger a non-destructive context clearance barrier on a conversation, so that the AI starts fresh from that point onward while the full historical audit transcript remains intact in the Operator Desk.
7. As a compliance auditor, I want every customer, assistant, operator, and system message preserved chronologically across context resets, so that post-incident reviews have an unbroken record.

### Governed Memory & Artifacts

8. As a returning customer, I want the assistant to recall my verified preferences and prior facts within the same workspace without repeating myself, so that support feels continuous across sessions.
9. As an operator, I want governed visitor memories to respect authority precedence (operator-verified facts over auto-extracted facts, stable tier over ephemeral tier) and expiration timestamps, so that outdated or unverified facts never override authoritative customer data.
10. As a platform engineer, I want ADK session artifacts and user-scoped artifacts versioned and stored durably in PostgreSQL, so that multimodal evidence (such as product damage photos and structured claim attachments) can be retrieved reliably across turns and instances.

### Hybrid Knowledge Retrieval & Workspace SOP Playbooks

11. As a customer, I want policy answers grounded strictly in the workspace's hybrid lexical-and-semantic knowledge base with relevance thresholds, so that out-of-scope questions trigger safe refusal instead of fabricated policies.
12. As an operator, I want editable Workspace SOP Playbooks exposed dynamically as safe agent tools, so that updating an after-sales procedure immediately guides AI behavior without redeploying the server.
13. As an operator, I want website URL knowledge imports to enforce SSRF protection across DNS resolution and redirects, so that importing external documentation can never probe internal infrastructure.

### Transactional E-Commerce Tools & Two-Tier HITL Safety

14. As a customer, I want the assistant to look up my own orders, logistics timelines, and eligible after-sales options rendered as structured UI cards, so that I can inspect status clearly without exposing other buyers' orders.
15. As a customer requesting a refund at or below the workspace's auto-limit threshold, I want an explicit Visitor Confirmation card before money moves, so that no refund executes without my affirmative consent.
16. As a customer requesting a refund above the workspace's auto-limit threshold, I want the request paused into an Operator Approval queue and resumed seamlessly once decided, so that high-value payouts always receive human review.
17. As a finance controller, I want every monetary write tool guarded by buyer ownership verification and a double-key PostgreSQL idempotency ledger that blocks automatic retry on uncertain outcomes, so that network retries can never issue duplicate refunds.

### Handoff, Operator Copilot & Eval Studio Judge

18. As an operator receiving a human escalation, I want a structured Handoff Package summarizing customer intent, verified entities, actions taken, and suggested next steps, so that I can resolve the case without re-reading the entire transcript.
19. As an operator, I want an AI Copilot that drafts contextual replies grounded in workspace knowledge and conversation history without auto-sending them, so that I can respond faster while retaining full editorial control.
20. As a QA engineer, I want Eval Studio to run deterministic trajectory suites and structured LLM-as-a-judge scoring against the ADK-native runtime, so that regressions in tool safety, handoff accuracy, or anti-hallucination are caught before release.

### Multi-Provider Model Routing, Failover & Secret Redaction

21. As a workspace administrator, I want to configure primary, fast, vision, and fallback LLM providers (including Gemini and OpenAI-compatible endpoints) from a curated model catalog, so that the desk remains available during single-provider outages.
22. As a security engineer, I want provider API keys, webhook secrets, and authorization tokens strictly redacted from all logs, error messages, API responses, and telemetry spans, so that credentials can never leak through diagnostics or UI views.

### Channels, WeCom KF, Durable Outbox & Webhook Compatibility

23. As a support manager using WeCom KF, I want inbound customer callbacks deduplicated by external event ID and synchronized via durable cursors, so that retried callbacks never create duplicate conversations or duplicate AI turns.
24. As a support manager, I want outbound channel replies persisted to a durable PostgreSQL outbox with exponential backoff retry and dead-letter inspection/manual retry, so that transient channel API failures never silently drop customer replies.
25. As an integrator using existing Vera generic webhooks, Feishu, WeCom, or Web Widget channels, I want existing inbound webhook routes and HMAC verification contracts preserved without breaking changes, so that current deployments upgrade smoothly to Vera 2.0.

### Runtime Persistence Fence

26. As a platform reliability engineer, I want every active AI turn fenced by a monotonic PostgreSQL generation token bound to the workspace and conversation, so that a preempted, tombstoned, deleted, or context-cleared turn can never commit stale assistant messages or state mutations.

### Observability, ADK Protocols & Ops Pro

27. As an SRE, I want a single OpenTelemetry trace and log pipeline exporting ADK GenAI semantic spans and optional Langfuse telemetry without duplicate tracer providers, so that every turn's latency, token usage, and tool calls appear in one unified trace tree.
28. As an external workflow developer, I want Vera 2.0 to expose standard ADK REST endpoints, A2A agent card and JSON-RPC invocation, and an interactive CLI launcher alongside Vera's existing API, so that external agents and evaluation harnesses can discover and invoke Vera natively.
29. As an operations lead, I want declarative Agent Profiles that enforce an explicit safe tool allowlist (and reject any shell or code-execution tool) plus no-code HTTP API tools discoverable via tool search, so that business teams can extend support capabilities safely without engineering deployments.

## Implementation Decisions

### Runtime Core & ADK-Native Architecture

- **ADK-Go v2 Runtime Foundation**: Replace the bespoke assistant loop with an ADK-Go v2 runner executing declarative LLM agents assembled per workspace turn from the active Agent Profile, Workspace SOP Playbooks, governed memory snapshot, and permitted toolsets. Maintain zero code/shell execution sandboxes in the support core.
- **Explicit App Loader Separation**: Separate the deployment-level application name exposed on ADK REST and A2A routes from the semantic agent name emitted in GenAI telemetry attributes so renaming an agent profile or workspace persona never shifts HTTP routes or breaks trace grouping.
- **Multi-Mode Launcher Composition**: Support running Vera's existing REST/SSE server and an ADK-native universal launcher mode (combining interactive console, web API, A2A protocol, and agent metadata inspection) with extended HTTP write timeouts (at least ten minutes) so long reasoning and multi-tool turns are never truncated by default server timeouts.
- **Zero-Regression Frontend & API Compatibility**: Preserve all existing Customer Portal and Operator Desk HTTP/SSE endpoints, structured UI card payloads, bilingual localization behavior, and strict decoupling between Go binaries and static frontend bundles (no embedded frontend assets inside Go binaries).

### PostgreSQL Persistence for ADK Services

- **Native PostgreSQL ADK Session Service**: Implement ADK session storage directly on PostgreSQL via statically generated SQL queries rather than introducing a second ORM layer. Persist sessions keyed by application name, user identifier, and session identifier with an optional nullable link to the Vera conversation identifier; persist events with deterministic timestamp-plus-sequence ordering and full JSONB payload fidelity so context compaction records, tool calls, and long-running tool identifiers survive round trips losslessly.
- **Three-Tier State Isolation**: Separate application-scoped state, user-scoped state, and session-scoped state into dedicated PostgreSQL tables, stripping ephemeral temporary state keys before persistence and updating shared state rows transactionally under row-level locks in deterministic lock order (application state before user state before session state) to prevent deadlocks.
- **Versioned PostgreSQL ADK Artifact Service**: Store binary and text artifacts keyed by application, user, session, filename, and monotonically increasing zero-based version, with custom metadata preserved in JSONB. Represent user-scoped artifacts using an empty session identifier so they remain visible across all sessions for the same application and user while blocking path-separator injection in filenames.
- **PostgreSQL ADK Memory Service & Governed Memory Bridge**: Store ingested session and incremental event memories in PostgreSQL with event-level deduplication and chronological user-scoped search, while preserving Vera's governed visitor memory model (operator-over-auto precedence, stable-over-ephemeral tiering, confidence monotonicity, and expiry filtering) during prompt assembly.

### Transactional Runtime Persistence Fence

- **Monotonic Per-Conversation Generation Fence**: Maintain a dedicated runtime fence record per workspace and conversation carrying a PostgreSQL-incremented monotonic generation identifier, active or tombstoned status, run identifier, and a snapshot of the conversation's context-clearance watermark captured at run registration.
- **Atomic Registration & Ownership Verification**: Registering a fence verifies that the conversation exists within the claimed workspace and atomically bumps the generation identifier, immediately invalidating any earlier in-flight generation.
- **Pre-Commit Verification Under Lock**: Before committing assistant replies, tool side-effect summaries, or session updates, the runtime verifies under a row lock that the conversation still exists in the workspace, the fence generation still matches, the fence is active (not tombstoned by preemption, operator handoff, or deletion), and the conversation's context-clearance timestamp has not advanced since run start. Stale turns abort silently without mutating durable conversation state.
- **Coordinated Preemption**: Combine in-memory/Redis stream cancellation for sub-second user-perceived stop/preemption with the PostgreSQL fence as the authoritative durability barrier across replicas and process restarts.

### Multi-Provider Model Layer, Failover & Secret Hygiene

- **Unified ADK Model Adapter**: Provide a single model abstraction supporting native Gemini (API key or Vertex AI) and OpenAI-compatible chat/responses/vision endpoints, preserving generous output token budgets and bounded reasoning effort on reasoning-capable models so reasoning tokens never starve structured JSON or multimodal image analysis.
- **Catalog-Driven Failover**: Resolve workspace-configured primary, fast, vision, and fallback model slots through a validated provider catalog, automatically failing over on retryable upstream errors (timeouts, rate limits, 5xx responses) while propagating non-retryable client or policy errors clearly.
- **Strict Secret Redaction**: Strip and mask API keys, bearer tokens, HMAC secrets, and webhook signing secrets at serialization, logging, error-wrapping, and telemetry attribute boundaries. Never return raw stored secrets over desk settings APIs or echo them in diagnostics.

### Tooling, Two-Tier HITL, Knowledge & Ops Pro

- **Safe Tool Allowlist & Declarative Profiles**: Assemble per-turn ADK toolsets strictly from the active Agent Profile's validated allowlist across read-only commerce/knowledge tools, approval-guarded commerce write tools, SOP playbook tools, handoff tools, and SSRF-guarded no-code HTTP API tools. Reject any profile attempting to enable arbitrary shell, filesystem, or code-execution tools.
- **Two-Tier Write Gates & Double-Key Idempotency**: Route all monetary or state-mutating e-commerce tools through buyer ownership validation, the existing PostgreSQL double-key tool execution ledger (where uncertain execution status strictly blocks automatic retry), and ADK long-running/confirmation pause mechanics mapped onto Vera's Visitor Confirmation (at or below workspace auto-limit) and Operator Approval (above auto-limit) workflows.
- **Hybrid Knowledge & Anti-Hallucination Calibration**: Preserve ParadeDB lexical BM25 minimum relevance filtering and vector cosine similarity thresholds so out-of-scope queries return zero hits and inject explicit anti-hallucination guidance. Keep SSRF validation on all URL knowledge imports and no-code HTTP API tool invocations.
- **No-Code API Tool Discovery**: Support workspace-defined HTTP API tools with declarative schemas and keyword/semantic tool search so large catalogs of workspace integrations do not bloat LLM context windows while keeping execution constrained by host allowlists and SSRF blocks.
- **Structured Sub-Workflows**: Implement human handoff package generation, operator copilot reply drafting, and Eval Studio LLM-as-a-judge evaluation as dedicated ADK agents/workflows using structured output contracts so they share provider failover, secret redaction, and unified tracing.

### Channels, WeCom KF & Durable Outbox

- **Channel Inbound Deduplication & Cursor Persistence**: Persist external event identifiers per channel with conflict-ignoring inserts so duplicate webhook deliveries or repeated sync batches are dropped idempotently before invoking the agent runtime. Persist per-channel synchronization cursors (such as WeCom KF message sync cursors) durably after processing each batch.
- **Durable Outbox with Concurrent Worker Claiming**: Enqueue all outbound channel replies into a PostgreSQL outbox table keyed by a deterministic idempotency key. Background dispatch workers claim due pending items—and recover expired processing leases from crashed workers—in bounded batches using row-level skip-locked claiming, applying capped exponential backoff on retryable transport errors and transitioning exhausted items to dead-letter status with last-error diagnostics.
- **Operator Dead-Letter Management & Compatibility**: Expose workspace-scoped outbox status counts, listing, and manual dead-letter retry controls in the Operator Desk while keeping all existing webhook, Feishu, WeCom, WeChat MP, and Web Widget channel configurations operational alongside extended WeCom KF channel support.

### Single-Provider Telemetry

- **Unified OTel & Langfuse Pipeline**: Initialize a single process-wide OpenTelemetry tracer provider, logger provider, and text-map propagator so ADK-Go's built-in GenAI instrumentation, HTTP/PostgreSQL spans, and optional Langfuse OTLP export share one trace context without duplicate span trees or conflicting global providers. Enforce graceful shutdown flushing and best-effort degradation when external collectors are unconfigured.

### Migration & Schema Governance

- **Immutable Migration Discipline**: Leave all previously released migrations untouched and introduce all ADK runtime tables, runtime fence records, channel outbox, inbound deduplication, sync cursors, and channel kind extension in a single reversible forward migration paired with statically generated typed database queries and zero unauthorized hand-written SQL in service packages.

## Testing Decisions

### What Makes a Good Test

- Tests must verify observable external behavior across public service, protocol, and HTTP/SSE seams rather than asserting internal prompt formatting, private struct layouts, or mock call counts.
- Database-backed persistence, concurrency fencing, and outbox claiming must be verified against real PostgreSQL transactions (including concurrent contention and rollback/crash recovery cases) so locking, unique constraints, and cascade rules are proven rather than simulated.
- Safety invariants—buyer IDOR rejection, double-key idempotency under uncertain outcomes, two-tier confirmation/approval gating, internal-note exclusion, context-clearance barriers, SSRF blocking, secret redaction, and shell-tool rejection—must have deterministic regression tests that fail closed.

### Testing Seams

- **Primary Runtime Seam (Highest Leverage)**: Execute customer turns, preemption, context clearance, internal-note isolation, two-tier approval pause/resume, and handoff through the top-level conversation/HTTP/SSE and ADK runner boundaries with deterministic fake LLM models and the live reference commerce backend.
- **ADK Storage Conformance Seam**: Run ADK-Go's official session service conformance test suite directly against Vera's PostgreSQL session service, plus behavioral round-trip suites for PostgreSQL artifact versioning/user-scoping, memory ingestion/search, and runtime persistence fence contention.
- **Channel Delivery Seam**: Exercise inbound webhook/WeCom KF deduplication, sync cursor advancement, concurrent outbox `SKIP LOCKED` claiming, exponential backoff rescheduling, lease expiry recovery, and dead-letter manual retry against PostgreSQL with stubbed external channel HTTP transports.
- **Protocol & Launcher Seam**: Verify ADK REST routes, A2A agent card discovery, A2A JSON-RPC message invocation, error responses, and app-info metadata exposure end-to-end against a running server instance.
- **Deterministic Trajectory Eval & Browser E2E Seam**: Preserve and execute the full 22-scenario deterministic agent trajectory evaluation suite and Chromium Playwright customer-portal and operator-desk suites in both English and Chinese locales.

### Modules Under Test & Prior Art

- **Persistence & Migrations**: Reversible migration up/down/up verification, static SQL generation guard, ADK session/artifact/memory/fence storage suites, and channel outbox/dedup/cursor suites.
- **Agent Runtime & Guardrails**: Builds on Vera's existing guardrail unit tests, history/barrier isolation tests, stream registry/resumable SSE buffer tests, Agent Profile allowlist and handoff tests, governed memory tests, and Ops Pro insight/macro/ACD suites.
- **End-to-End & Trajectory Verification**: Builds on Vera's existing full-stack boot integration harness, 22-scenario deterministic trajectory eval suite, Playwright bilingual E2E specs, and ADK-Go A2A/app-info integration test patterns.

## Out of Scope

- **Arbitrary Code or Shell Execution Sandboxes**: Support agents will never execute shell commands, arbitrary scripts, or untrusted code inside the support runtime.
- **Re-Embedding Frontends into Go Binaries**: Customer Portal and Operator Desk remain strictly decoupled static builds; no embedded frontend assets will be introduced into Go binaries.
- **Modifying Released Database Migrations**: Existing migrations 1 through 14 remain strictly immutable.
- **Frontend Visual Redesign**: Vera 2.0 preserves the existing Customer Portal and Operator Desk design system and user workflows, adding only minimal operational visibility where required (such as outbox dead-letter inspection/retry and WeCom KF channel configuration).
- **Cloud-Specific Vendor Lock-In**: Although ADK-Go supports Vertex AI and GCP Cloud SQL/OTLP, Vera 2.0 must continue running fully self-hosted on local/Docker PostgreSQL + Redis with OpenAI-compatible or Gemini API-key providers and zero GCP credentials required.
- **Remote Git Publication in Wave 0**: Pushing branches, merging to main, tagging releases, or publishing GitHub issues/PRs is deferred until explicit user authorization.

## Further Notes

- **Issue Tracker Publication Status**: The repository `9Ashwin/Vera` currently has zero open GitHub issues and does not have the `ready-for-agent` triage label configured. Accordingly, this specification is committed locally as the authoritative source of truth and remote issue/PR creation is deferred pending user authorization.
- **Phased Migration Plan**:
  - **Wave 0 (Foundation)**: Reference ADK-Go scaffold inspection, feature branch and ADK-Go v2.9.0 dependency onboarding, PostgreSQL migration 000015 and static query generation, and this specification.
  - **Wave 1 (Parallel Core Primitives)**: PostgreSQL ADK session/artifact/memory/fence services, multi-provider ADK model adapter with failover and redaction, single-provider OTel + Langfuse telemetry, durable channel outbox + WeCom KF adapter, and ADK toolsets/no-code API tool search.
  - **Wave 2 (Runtime Cutover)**: Migrate customer assistant, copilot, handoff, and eval judge onto the ADK-native runtime; remove legacy SDK dependency; wire ADK REST/A2A/CLI launcher surfaces.
  - **Wave 3 (Hardening & Verification)**: Full Go/Web lint gates, race-enabled test suites, ADK session conformance, 22-scenario trajectory evals, bilingual Chromium E2E verification, and release documentation.
