# 总体架构与工程边界

Vera 采用**前后端彻底解耦、领域包高内聚、安全护栏确定性前置**的微服务友好架构，智能体运行时基于轻量强类型的 **Twilight SDK（`github.com/felinics/twilight`）** 与自控多步循环构建，不引入黑盒重型编排框架。

```mermaid
flowchart LR
    Visitor["访客端 H5 / Embed Widget (:5173)"] --> API["Vera Go API (:8088)"]
    Desk["坐席工作台 React (:5174)"] --> API
    API --> Guard["前置安全护栏 & RBAC / 限流"]
    Guard --> Engine["Assistant Engine<br/>(Twilight SDK + 显式 Step Loop)"]
    Engine --> RAG["两阶段混合 RAG<br/>BM25 + pgvector + Redis Cache + Rerank"]
    Engine --> Gate["ToolMiddleware 两级审批<br/>& 原子幂等账本"]
    Gate --> Commerce["参考电商微服务 sample-commerce (:8090)<br/>HMAC-SHA256"]
    API --> PG[("PostgreSQL 17<br/>ParadeDB + pgvector")]
    API --> Redis[("Redis 7<br/>SSE 续传 + 向量缓存 + 会话锁")]
    Engine --> OTLP["OpenTelemetry / Langfuse Cloud"]
```

## Assistant 运行时分层设计（`internal/assistant/`）

Vera 将模型协议适配与业务控制面明确解耦：**Twilight SDK** 负责多 Provider 适配、类型安全流式事件（`sdk.StreamPart`）、泛型 Tool Schema 推导（`sdk.NewToolDefinition[T]`）与思考链元数据（`ReasoningParts` / `ProviderMetadata`）；**显式 Go 控制面**负责步数熔断、工具中间件审批拦截、按需 SOP 技能加载与 AG-UI SSE 转译：

| 文件 | 职责边界 |
| --- | --- |
| `router.go` | 多 Provider 工厂（`LLM_PROVIDER` 支持 `openai_completions` / `openai_responses` / `anthropic` / `google`）与 `primary` / `fast` / `fallback` 30s 熔断路由 |
| `loop.go` | 显式多步 Agent Loop（`maxToolIterations = 5`）：按指针类型 switch 消费 `sdk.StreamPart`，附加 `sdk.WithClientRequestID` 与 OTel 子 Span；基于 `*sdk.APIError`（`sdk.KindOf` / `RetryAfter()`）在未吐字前精准退避重试瞬时 429/超时（401 绝不重试，有备选模型时 5xx 立即切换）；内置 `textLoopSentinel` 复读机熔断、`ErrEmptyModelResponse` 空回复兜底、并行只读工具批次（`wg.Go` + 按原序回填）及原样 `ReasoningParts` + `ProviderMetadata` + `replayArguments` 回放 |
| `tools.go` | 泛型 `MustNewTool[T, R]`、`ToolMiddleware` 洋葱链（含 `call.Terminate = true` 提前终止）、线程安全只读去重缓存、`truncateToolText`（4000 rune 工具输出 / 600 rune 错误截断保护）与 `ContextProvider` |
| `history.go` | 消费方窄接口 `ConversationStore`（`ListMessages` / `AppendMessage`），加载 PostgreSQL 历史并做 `[]rune` 安全截断与 20 条滑动窗口压缩 |
| `engine.go` | `Engine.RunStream`（`iter.Seq2`）编排前置护栏、primary→fallback 自动故障转移、确定性降级链与配对完整的 AG-UI SSE 输出 |
| `formatting.go` | 提示注入规则检测、当前日期上下文、工具摘要压缩与 SSE 帧序列化 |
| `copilot.go` / `judge.go` | 坐席 Copilot 推荐回复与 Eval Studio 语义裁判，统一经 `streamAndCollect` + `sdk.ResponseFormatJSONObject` 执行 |

## 核心设计决策（ADR 摘要）

1. **纯 API 后端与双前端解耦**：Go 二进制不内嵌前端静态产物，访客端（`dist-visitor`）与坐席端（`dist-desk`）可独立部署至 CDN / Nginx。
2. **显式装配与局部窄接口**：通过 `internal/boot/boot.go` 编译期显式装配依赖，不引入反射 DI 容器；对核心高逻辑密度包在消费方边界定义窄接口（如 `ledger.ledgerStore`、`assistant.ConversationStore`、`knowledge.Retriever`、`ecommerce.Provider`），兼顾离线 `-race` 单测与真 PostgreSQL 集成测试。
3. **声明式多智能体，严禁客户侧代码/Shell 沙箱**：
   - 每个店铺与技能组（`general` / `pre_sales` / `after_sales` / `vip`）可绑定独立的 `AgentProfile`（提示词、知识分类、可热编辑 SOP、`allowed_tools` 白名单、`handoff_triggers`）。
   - `pre-sales-advisor` 仅允许 `query_order` 与 `escalate_to_human`，物理隔离写资金工具。
   - 外部系统只读查询通过声明式 HTTP API Tool Group 接入，资金/状态写入必须过两级审批与原子幂等账本。
4. **所有业务 SQL 由 `sqlc` 生成**：通过 `scripts/check-sqlc-guard.sh` 在 `make lint` 与 CI 中静态拦截未授权手写 SQL，保障类型安全与零 SQL 注入。
5. **多租户工作空间隔离**：所有核心表均以 `workspace_id` 强隔离，支持同账号多店铺切换及公网一键隔离体验空间（Sandbox）。
