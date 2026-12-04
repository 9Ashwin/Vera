# 项目介绍与定位

**Vera**（源自拉丁语 *vera*，意为“真实、可核验”）是一款开源的 **AI 智能客服与售后工作台框架**。**Vera 2.0** 全面升级为 **ADK-Go v2 (`google.golang.org/adk/v2` v2.9.0) 原生运行时** 与 **T3 Code 风格 Light / True-Black Dark 开放画布工作台**，面向电商与交易售后场景，把知识库检索、订单查询、退款审批、全渠道可靠触达、人工协同与质量评测整合在同一套工程体系中。

## 为什么构建 Vera

把普通问答机器人（Demo 级 RAG Chatbot）直接用在真实客服和售后业务中，往往会遇到 5 类典型问题：

1. **口语召回盲区**：客户很少按政策原文提问（例如问「买完降价了差价怎么算」而非「保价规则」），纯关键词检索容易漏召回。
2. **越权退款与幻觉承诺**：没有确定性中间件约束时，模型可能跳过审批直接退款、代查他人订单（IDOR）或口头承诺政策外现金赔付。
3. **工具循环、并发竞态与多轮断层**：工具调用、审批暂停、快速连发追问、转人工接管与前端流式渲染耦合混乱，断网刷新丢消息，被抢占的旧 Run 产生脏写。
4. **改 Prompt 凭感觉**：缺少版本化评测集、安全红线硬门禁与线上 Trace 闭环，修一个问题引入三个回归。
5. **外部 IM 漏发与运维黑盒**：多渠道出站直接发 HTTP 易因抖动丢消息，缺少持久化出站队列、死信重试与标准 A2A / ADK 运行时可观测面。

Vera 2.0 用一套**前后端完全解耦、零重型外部依赖（仅 PostgreSQL + Redis）**的 Go 1.26 + ADK-Go v2 + React 19 工程体系，把上述 5 个环节全部打通并可复现验证。

## 核心能力矩阵

| 层次 | 关键能力 | 工程验证 |
| --- | --- | --- |
| **ADK-Go v2 原生运行时** | `google.golang.org/adk/v2` v2.9.0 + PostgreSQL 原生 `session`/`artifact`/`memory` + `ResilientRouter`（OpenAI / Anthropic / Gemini）+ 单一全局 OTel/Langfuse + A2A v1 + `/api/v1/adk/*` + `vera adk` CLI | `internal/arch` AST 边界守卫 + 集成回归全绿 |
| **双阶段混合 RAG** | 并行 BM25 + `pgvector` (`BAAI/bge-m3`) + Redis 向量缓存 + Cross-Encoder 重排 (`BAAI/bge-reranker-v2-m3`) + SSRF 安全 URL 导入 + 结构化 FAQ + 过期失效与命中统计 | 口语 16 题消融 Recall@1 `43.8% → 87.5%`，Recall@3 `56.2% → 100.0%` |
| **多智能体、护栏与持久化围栏** | 4 套内置声明式角色（零代码/Shell 沙箱）、热编辑 SOP、`GuardrailPlugin` 前置注入拦截、`¥500` 两级审批、双键幂等账本、`internal/runtimefence` 防脏写、`internal/redact` 自动脱敏 | 离线 `22/22` 轨迹 + `pass^3` 一致性门禁，**0 越权退款** |
| **全渠道触达与人机协同工作台** | T3 Code 风格 Light / True-Black Dark 访客端 H5/Widget 与坐席端（含 `/desk/runtime` 控制台、一键宏、延后提醒、事件驱动 ACD）+ 统一全渠道适配与 PostgreSQL 持久 Outbox 死信重试 | Playwright E2E + 中英双语 100% 校验 |
| **质量评测与性能压测** | 91 题回归集（含真实 Bitext 27K 与 Sierra `τ-bench`）+ ADK 语义裁判 + Langfuse Cloud OTLP + 差评回流飞轮 + `ttft_ms` 观测 + `make bench` SSE 并发压测 | ZH-30 `92.4 (PROMOTE)`，Bitext-30 `86.4 (PROMOTE)`，SSE Goodput `100%` |
