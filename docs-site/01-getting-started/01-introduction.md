# 项目介绍与定位

**Vera**（源自拉丁语 *vera*，意为“真实、可核验”）是一个面向高风险交易对话场景的开源 **Policy-Gated Transactional Agent Runtime（策略门控交易型智能体运行时）**。它以原生 **ADK-Go v2 (`google.golang.org/adk/v2` v2.9.0)** 为推理底座，配合三栏坐席工作台（**人类兜底操作面**）与 Eval Studio（**安全认证台架**），专注解决一个核心工程问题：如何让具有随机性、易受提示诱导的大模型，在多轮并发对话中**安全、幂等、可审计地执行查单、退款、开票等真实状态变更**。

## 为什么构建 Vera

把普通问答机器人（Demo 级 RAG Chatbot）直接推向涉及资金与履约的线上生产环境，往往会撞上 5 类分布在不同工程域的硬问题：

1. **口语检索失效与过时记忆打架 → RRF 混合检索与时序记忆**：客户不会按制度原文提问（例如问「买完降价差价怎么算」而非「保价规则」），地址或发票抬头也会随时间变更；Vera 采用 **BM25 + pgvector [Reciprocal Rank Fusion (RRF)](https://www.elastic.co/docs/reference/elasticsearch/rest-apis/reciprocal-rank-fusion)** 与低相关性拒答阈值，并配套带分层归档、置信度排序、冲突覆写链与删除墓碑的 **[Temporal Agent Memory](https://arxiv.org/abs/2501.13956)**。
2. **越权调用、参数篡改与间接提示注入（Confused Deputy 错位代理风险）→ 外置策略执行与聚光隔离**：绝不靠 Prompt 约束模型“自觉守规矩”，Vera 基于 **[Decoupled Policy Enforcement](https://www.openpolicyagent.org/docs)** 与 **[Capability-Based Control/Data Flow Isolation](https://arxiv.org/abs/2503.18813)** 思想，把买家身份核验、限额判定与零 Shell 工具白名单收进 Go 代码；外部网页与订单备注经 **[Spotlighting](https://arxiv.org/abs/2403.14720)** 隔离标记以防御间接提示注入。
3. **并发追问脏写与上游超时重复打款 → 单调围栏、带恢复点幂等账本与挂起审批**：买家快速连发追问或坐席热转接接管时，基于 Redis `RunRegistry` + PostgreSQL **[Fencing Token](https://martin.kleppmann.com/2016/02/08/how-to-do-distributed-locking.html)**（`internal/runtimefence`）从存储层拦截过期僵尸协程；所有写账本操作采用 PostgreSQL **[Idempotency Keys](https://brandur.org/idempotency-keys)**（`uncertain` 不确定态严格禁止自动重试）及可跨断线的两级确认/人工审批拦截（类 **[Durable Execution](https://docs.temporal.io/evaluate/understanding-temporal)** 检查点思路）。
4. **单次碰运气与“修 A 坏 B” → `pass^k` 一致性与演进式剧本**：上线交易型智能体看的不是偶发高分，而是连续多次全部做对的可靠性。Vera 引入 **Sierra τ-bench 的 [`pass^k` Reliability](https://arxiv.org/abs/2406.12045)** 门禁，并将可热编辑 SOP 的自动调优锚定到 **[Agentic Context Engineering（Evolving Playbooks）](https://arxiv.org/abs/2510.04618)**，用结构化增量补丁与留出集门控防止全量覆写引起的上下文坍缩。
5. **外部 IM 漏发、体验割裂与研发腐化 → 事务发件箱与架构适应度函数**：全渠道出站经 PostgreSQL **[Transactional Outbox](https://microservices.io/patterns/data/transactional-outbox.html)** 保障投递并支持死信重投；访客端收敛为无多余会话管理控件的单条连续对话流（含结案分割线）；全仓通过 Go AST、sqlc 护栏与双语棘轮构成持续运行的 **[Architectural Fitness Functions](https://www.thoughtworks.com/en-us/radar/techniques/architectural-fitness-function)**，机械阻止越权包依赖与安全回退。

Vera 2.1 用一套**前后端完全解耦、仅依赖 PostgreSQL + Redis** 的 Go 1.26 + ADK-Go v2 + React 19 工程体系，将上述 5 个环节全部收口并与外部参考电商微服务完全隔离。

## 核心能力矩阵

| 层次 | 关键能力 | 工程验证 |
| --- | --- | --- |
| **ADK-Go v2 原生运行时** | `google.golang.org/adk/v2` v2.9.0 + PostgreSQL 原生 `session`/`artifact`/`memory` + `ResilientRouter`（OpenAI / Anthropic / Gemini）+ 单一全局 OTel/Langfuse + A2A v1 + `/api/v1/adk/*` + `vera adk` CLI | `internal/arch` AST 适应度守卫 + 集成回归全绿 |
| **混合检索与时序记忆** | 并行 BM25 + `pgvector` (`BAAI/bge-m3`) + RRF 融合 + Redis 缓存 + Cross-Encoder 重排 (`BAAI/bge-reranker-v2-m3`) + SSRF 安全 URL 导入 + 时序记忆冲突覆写与墓碑抑制 | 口语 16 题消融 Recall@1 `43.8% → 87.5%`，Recall@3 `56.2% → 100.0%` |
| **外置策略护栏、幂等账本与围栏** | 声明式安全角色、热编辑 SOP、复合支付禁心算、履约超时先查态、电子发票红冲、`¥500` 两级审批、双键幂等账本（`uncertain` 禁重试）、CRM PII 脱敏审计、`runtimefence`、`redact` | 离线 `26/26`（`E01`–`E26`）× `pass^3` 一致性门禁，**0 越权退款** |
| **单线程协同界面与事务发件箱** | 访客端 H5/Widget 单条连续对话流（含结案分割线、连发抢占与卡片终态锁定）+ 三栏坐席台（热转接、内部备注隔离、`/desk/runtime`、Macros、Snooze、ACD）+ 全渠道 PG Outbox 死信重试 | Playwright E2E + 中英双语 100% 校验 |
| **质量评测、演进闭环与压测** | 8 套 199 题多语回归集（Bitext 27K、τ-bench、SOP-Maze、VitaBench、ABCD 等）+ Safe Mock Replay + ACE 增量演进与毒丸校准 + Langfuse Cloud OTLP + `make bench` SSE 并发压测 | ZH-30 `92.4 (PROMOTE)`，Bitext-30 `86.4 (PROMOTE)`，SSE Goodput `100%` |
