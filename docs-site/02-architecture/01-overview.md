# 总体架构与工程边界

Vera 2.0 采用**前后端彻底解耦、领域包高内聚、安全护栏确定性前置**的微服务友好架构，智能体运行时完全原生构建于 **`google.golang.org/adk/v2`（`v2.9.0`）** 之上，以 PostgreSQL 承载会话/产物/记忆/围栏/出站全链路状态，并通过 `internal/arch` AST 测试机械守卫分层与安全红线。

```mermaid
flowchart LR
    Visitor["访客端 H5 / Embed Widget (:5173)"] --> API["Vera Go API (:8088)<br/>REST · AG-UI SSE · /api/v1/adk/* · A2A v1"]
    Desk["坐席工作台 React (:5174)<br/>Workbench · /desk/runtime"] --> API
    IM["飞书 / 企微 / 微信客服 / 公众号 / Webhook"] --> Channel["internal/channel<br/>去重 · 防抖 · PG Outbox"]
    Channel --> API
    API --> Guard["RBAC · 限流 · GuardrailPlugin<br/>RuntimeFence · Secret Redact"]
    Guard --> Engine["ADK-Go v2 原生运行时<br/>internal/adkruntime + internal/assistant"]
    Engine --> RAG["两阶段混合 RAG<br/>BM25 + pgvector + Redis Cache + Rerank"]
    Engine --> Gate["两级资金审批拦截<br/>& 原子双键幂等账本"]
    Gate --> Commerce["参考电商微服务 sample-commerce (:8090)<br/>HMAC-SHA256"]
    Engine --> PG[("PostgreSQL 17<br/>ParadeDB + pgvector<br/>Session / Artifact / Memory / Outbox / Fence")]
    API --> Redis[("Redis 7<br/>RunRegistry 抢占 + SSE 续传 + 向量缓存 + 会话锁")]
    Engine --> OTLP["单一全局 adk/v2/telemetry<br/>OpenTelemetry / Langfuse Cloud"]
```

## ADK-Go v2 原生运行时与领域包分层

Vera 2.0 将 ADK 协议适配、持久化存储与客服业务编排划分为清晰的无环分层（由 [`internal/arch/arch_test.go`](https://github.com/9Ashwin/Vera/blob/main/internal/arch/arch_test.go) 在每次 `go test` 时通过 Go AST 机械校验）：

### 1. ADK 运行时核心（`internal/adkruntime/`）

| 文件 | 职责边界 |
| --- | --- |
| `model.go` | `NewProviderModel`、`ResilientRouter`、`ExtractHTTPStatusCode` 与 `StreamHygieneModel`：原生适配 `openai_completions`、`openai_responses`、`anthropic`、`gemini`，显式关闭底层 SDK 重试（`0`），由路由器执行 `primary` / `fast` / `fallback` 30s 熔断故障转移，并在 `model.LLM` 装饰器层统一过滤 `<｜DSML｜>` 泄漏及熔断复读机流 |
| `agent_factory.go` | 声明式构造主客服智能体（`BuildSupportAgent`）、坐席只读 Copilot（`NewCopilotAgent`）与 Eval Studio 语义裁判（`NewJudgeAgent`），统一注入白名单工具、`MergedSkillSource`（`skilltoolset`）、工作空间 HTTP API 工具（`toolsearch` 按需检索）、`ApprovalGate` 两级审批拦截与基于 `SkipSummarization` 的确定性转人工停流 |
| `guardrail_plugin.go` | ADK 原生 `NewGuardrailPlugin`：前置 Prompt Injection 两级拦截、只读工具结果去重（自动跳过编码错误）、工具输出 4000 rune 截断与密钥脱敏 |
| `session_service.go` | PostgreSQL 原生 `PGSessionService`（实现 ADK `session.Service`，迁移 `000015`）以及主对话路径使用的 `NewProjectedTurnSession`（按显式会话边界从 PG `messages` 投影历史与隔离内部备注） |
| `artifact_service.go` | PostgreSQL 原生 `PGArtifactService`（实现 ADK `artifact.Service`），管理多模态附件与结构化工具产物版本 |
| `memory_service.go` | PostgreSQL 原生 `PGMemoryService`（实现 ADK `memory.Service`），专供 ADK REST/A2A/`vera adk` CLI 使用；主客服跨会话记忆由 `internal/memory` 独立治理 |
| `skill_source.go` | `MergedSkillSource`：融合二进制内嵌默认 SOP 与数据库热编辑 `workspace_skills`，在所有主对话、ADK REST、A2A 与 CLI 入口通过 ADK `skilltoolset` 一致供给 |

### 2. 对话编排与业务辅助层（`internal/assistant/`）

| 文件 | 职责边界 |
| --- | --- |
| `engine.go` | `Engine.RunStream`（`iter.Seq2`）编排会话锁、持久化围栏校验、统一注入 `ApprovalGate` / `SkillSource` / `WorkspaceAPIToolsProvider`、确定性降级链与配对完整的 AG-UI SSE 输出 |
| `loop.go` | 装配每轮 `BuildSupportAgent`、`NewProjectedTurnSession` 与 ADK Runner 执行循环，完成流式事件翻译、工具调用轨迹与思考链记录，以及 `RICH_CARD` 结构化卡片封装 |
| `tools.go` | 通过轻量适配器 `ToADKTool` 将客服白名单工具直接接入 ADK `tool.Tool` 与 `AfterToolCallback`/`BeforeToolCallback` 单一执行管线（订单/物流/退款/退货/转人工/结构化卡片） |
| `history.go` | 消费方窄接口 `ConversationStore`，加载 PostgreSQL 历史（过滤内部备注与 `context_cleared` 边界前消息）并做 `[]rune` 安全滑动窗口裁剪 |
| `formatting.go` | 提示注入规则检测、当前日期上下文、工具摘要压缩与 SSE 帧序列化 |
| `copilot.go` / `judge.go` | 坐席 Copilot 推荐回复与 Eval Studio 语义裁判入口，复用 ADK 原生智能体与结构化 JSON 输出 |

### 3. Vera 2.0 基础治理与全渠道基础设施

| 包路径 | 职责边界 |
| --- | --- |
| `internal/runtimefence/` | PostgreSQL 持久化围栏（`FenceService`）：基于代际令牌校验，拦截已被新追问抢占、人工接管（tombstone）、上下文重置或已删除会话的延迟脏写 |
| `internal/redact/` | 集中式运行期密钥脱敏注册表与 `slog.Handler` 包装器，自动遮盖 API Key、JWT/HMAC 密钥与渠道凭据 |
| `internal/modelcatalog/` | 精选模型能力目录（`GET /api/v1/desk/models/catalog`），向 `/desk/runtime` 输出可用模型与当前活跃路由槽位状态 |
| `internal/channel/` | 飞书、企微、企微客服、微信公众号与通用 Webhook 统一适配器，支持入站去重、连发防抖与 PostgreSQL 持久 `OutboxService`（指数退避 + 死信一键重试） |
| `internal/telemetry/` | 独占通过 `adk/v2/telemetry` 的 `SetGlobalOtelProviders()` 注册全局 TracerProvider 与 LoggerProvider，统一服务 Vera、Langfuse OTLP 与 ADK 调试面 |
| `internal/arch/` | AST 静态架构测试：机械强制零已退役运行时依赖、单一全局 OTel Provider、客服核心零 `os/exec`/`syscall`、严格包分层以及 v2 服务包零手写 SQL |

## 核心设计决策（ADR 摘要）

1. **纯 API 后端与双前端解耦**：Go 二进制不内嵌前端静态产物，访客端（`dist-visitor`）与坐席端（`dist-desk`）可独立部署至 CDN / Nginx；同一 `vera` 二进制额外内置 `vera adk`（`console` / `web`）开发调试 CLI。
2. **标准协议开放且默认鉴权保护**：公开发布 A2A v1 发现卡（`GET /.well-known/agent-card.json`），同时将 A2A JSON-RPC（`/api/v1/a2a/invoke`）与 ADK REST / AppInfo（`/api/v1/adk/*`）统一置于坐席 JWT / 工作区 API Key 鉴权中间件之后。
3. **声明式多角色单智能体（按技能组路由），严禁客户侧代码/Shell 沙箱**：
   - Vera 采用 **ADK-Go v2 单智能体深度集成 + 确定性 `SkipSummarization` 转人工停流** 架构（而非模型驱动的多智能体 Transfer 编排图），每个店铺与技能组（`general` / `pre_sales` / `after_sales` / `vip`）可绑定独立的 `AgentProfile`（提示词、知识分类、可热编辑 SOP、`allowed_tools` 白名单、`handoff_triggers`）。
   - `pre-sales-advisor` 仅允许 `query_order` 与 `escalate_to_human`，物理隔离写资金工具及非只读工作空间 HTTP API 工具。
   - `internal/arch` AST 测试在每次 CI 运行时阻止任何面向客端的支持包引入 `os/exec`（仅保留 `internal/knowledge/parser.go` 固定 `pdftotext` 回退例外）或 `syscall`。
4. **所有业务 SQL 由 `sqlc` 生成且迁移不可变**：通过 `scripts/check-sqlc-guard.sh` 与 `internal/arch` 双重拦截未授权手写 SQL；已发布迁移 `000001_`..`000015_` 严禁原地修改。
5. **多租户工作空间隔离**：所有核心表（含 ADK 会话/产物/记忆与渠道出站队列）均以 `workspace_id` 强隔离，支持同账号多店铺切换及公网一键隔离体验空间（Sandbox）。
6. **显式会话状态边界（零双写分裂）**：
   - 主客服对话链路（`/chat` SSE、全渠道入站、Eval Studio）以 PostgreSQL `messages` 表与 `internal/runtimefence` 作为唯一事实源，每轮通过 `adkruntime.NewProjectedTurnSession` 将过滤后的公开上下文投影进临时内存 ADK Session，保证连发抢占、人工接管回复、内部备注隔离与 `context_cleared` 重置屏障严格一致。
   - 协议原生面（`/api/v1/adk/*` REST、`/api/v1/a2a/invoke` 与 `vera adk` CLI）直接使用持久化 `PGSessionService`（`adk_sessions` / `adk_events`），两条路径各司其职、互不做双写同步。

## ADK-Go 版本升级回归清单

在升级 `google.golang.org/adk/v2` 版本前，除 `go test -race ./...` 外，必须确认 [`internal/adkruntime/adk_upgrade_regression_test.go`](https://github.com/9Ashwin/Vera/blob/main/internal/adkruntime/adk_upgrade_regression_test.go) 与 `PGSessionService` 一致性测试全绿：

1. **`RunSingleTurnAgent`（`ModeSingleTurn` 包装契约）**：ADK v2.9.0 要求根 `LlmAgent` 必须为 `ModeChat`，`NewCopilotAgent` 与 `NewJudgeAgent` 通过单步 `SequentialAgent` 包装维持单轮 JSON 输出。
2. **`IsTransientModelError` 与 `ExtractHTTPStatusCode`**：验证 OpenAI / Anthropic / GenAI SDK 错误类型与瞬态字符串兜底识别未发生语义漂移。
3. **`StreamHygieneModel`**：验证 `<｜DSML｜>` 标记过滤与 `textLoopSentinel` 复读流熔断在 `StreamingModeSSE` 下干净收束。
4. **`PGSessionService` 一致性套件**：`TestPGSessionService_ADKConformanceSuite`（ADK `sessiontestsuite` 全套子测试）。
5. **`skilltoolset` 契约**：验证 `NewSkillToolset` 正确注册 `list_skills` / `load_skill` / `load_skill_resource` 并注入 `<available_skills>` XML 指令。
