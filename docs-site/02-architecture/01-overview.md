# 总体架构与工程边界

Vera 采用**前后端彻底解耦、领域包高内聚、安全护栏确定性前置**的微服务友好架构。

```mermaid
flowchart LR
    Visitor["访客端 H5 / Embed Widget (:5173)"] --> API["Vera Go API (:8088)"]
    Desk["坐席工作台 React (:5174)"] --> API
    API --> Guard["前置安全护栏 & RBAC / 限流"]
    Guard --> Engine["Assistant Engine (MAF + Tool Loop)"]
    Engine --> RAG["两阶段混合 RAG<br/>BM25 + pgvector + Redis Cache + Rerank"]
    Engine --> Gate["两级审批中间件 & 双键幂等账本"]
    Gate --> Commerce["参考电商微服务 sample-commerce (:8090)<br/>HMAC-SHA256"]
    API --> PG[("PostgreSQL 17<br/>ParadeDB + pgvector")]
    API --> Redis[("Redis 7<br/>SSE 续传 + 向量缓存 + PubSub")]
    Engine --> OTLP["OpenTelemetry / Langfuse Cloud"]
```

## 核心设计决策（ADR 摘要）

1. **纯 API 后端与双前端解耦**：Go 二进制不内嵌前端静态产物，访客端（`dist-visitor`）与坐席端（`dist-desk`）可独立部署至 CDN / Nginx。
2. **声明式多智能体，严禁客户侧代码/Shell 沙箱**：
   - 每个店铺与技能组（`general` / `pre_sales` / `after_sales` / `vip`）可绑定独立的 `AgentProfile`（提示词、知识分类、可热编辑 SOP、`allowed_tools` 白名单、`handoff_triggers`）。
   - `pre-sales-advisor` 仅允许 `query_order` 与 `escalate_to_human`，物理隔离写资金工具。
   - 外部系统只读查询通过声明式 HTTP API Tool Group 接入，资金/状态写入必须过两级审批账本。
3. **所有业务 SQL 由 `sqlc` 生成**：通过 `scripts/check-sqlc-guard.sh` 在 `make lint` 与 CI 中静态拦截未授权手写 SQL，保障类型安全与零 SQL 注入。
4. **多租户工作空间隔离**：所有核心表均以 `workspace_id` 强隔离，支持同账号多店铺切换及公网一键隔离体验空间（Sandbox）。
