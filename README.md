<div align="right">
  <strong>简体中文</strong> · <a href="./README_EN.md">English</a>
</div>

<div align="center">
  <img src="./web/public/icons/vera-icon.png" alt="Vera" width="84" height="84" />
  <h1>Vera</h1>
  <p><strong>策略门控的交易型智能体运行时（Policy-Gated Transactional Agent Runtime · Vera v2.5 · ADK-Go v2 原生）</strong><br/>
  面向电商售后等真实资金与履约场景，把外置策略审批、幂等账本、RRF 混合检索、事务发件箱与人工协同整合在同一套开放画布工作台中 · Go API + 手机 H5 / 官网挂件 + 坐席工作台</p>
  <p>
    <a href="https://github.com/9Ashwin/Vera/releases/tag/v2.5.0"><img src="https://img.shields.io/badge/release-v2.5.0-18181B?style=flat-square" alt="Release v2.5.0" /></a>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/ADK--Go-v2.9.0-4355E8?style=flat-square" alt="ADK-Go v2.9.0" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=18181B" alt="React 19" />
    <img src="https://img.shields.io/badge/PostgreSQL_17-ParadeDB_%2B_pgvector-336791?style=flat-square&logo=postgresql&logoColor=white" alt="ParadeDB PG17" />
    <img src="https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis&logoColor=white" alt="Redis 7" />
    <img src="https://img.shields.io/badge/Langfuse-OTLP_%2B_Datasets_%2B_Scores-4355E8?style=flat-square" alt="Langfuse" />
  </p>
  <p>
    <a href="https://9ashwin.github.io/Vera/">在线文档站 (Docs)</a> · <a href="https://9ashwin.github.io/Vera/#promo-video">文档站高清视频</a> · <a href="./CHANGELOG.md">更新日志 (Changelog)</a> · <a href="./docs/releases/v2.5.0.md">v2.5.0 发布说明</a> · <a href="./docs/benchmarks/v2.2-benchmark-report.md">Benchmark 评测报告</a>
  </p>
</div>

<p align="center"><a href="https://9ashwin.github.io/Vera/#promo-video"><img src="./docs-site/public/media/vera-promo-poster.jpg" alt="Vera — 88s 1080p Product Walkthrough" width="100%" /></a></p>

<p align="center">
  <sub>▲ <strong>88 秒产品实拍演示（1080p 有声）</strong>：拆单双包裹实时追踪 · 电子普票自助确认 · 大额退款拦截与人工审批放行 · 坐席零断层接管与 60s 脱敏审计 · 运营自配服务流程与上线前质检<br/>
  ▶ <a href="https://9ashwin.github.io/Vera/#promo-video"><strong>文档站高清播放 (Docs HD Player)</strong></a> · ⬇ <a href="https://github.com/9Ashwin/Vera/releases/download/v2.1.0/vera-promo.mp4"><strong>下载 1080p MP4 (Download 1080p MP4)</strong></a></sub>
</p>

> 为什么叫 Vera？ — 源自拉丁语 *vera*，意为「真实、经核验、可信赖」。在涉及资金与履约的交易型智能体场景中，回复“说得通顺”远远不够：它必须把确定性边界建在模型外部——每条答复基于经核验政策与实时订单事实，每次写操作受外置策略门控、两级审批与双键幂等账本约束（`uncertain` 禁重试），高风险或复杂异常通过热转接无缝移交人工坐席处理。

---

## 产品界面预览

Vera 2.0 全面升级为 **开放画布对话界面（`@vera/ui`）**，采用无框流式正文、悬浮毛玻璃输入框（`.composer-glass`）、紧凑工具核验轨（`WorkLogRow`）与全新 `/desk/runtime` 运行时控制面。

### 1. 手机版 H5 客户端与官网悬浮挂件
- 原生移动端开放画布 H5 客服交互体验，商店首页内置 **60 秒自助服务快捷体验导览**（免配置一键实测拆单物流 `ORD-50001`、未出库先核验 `ORD-50002`、电子发票与高额退货专员复核），提供流式 Markdown 富文本回复、**极简 `WorkLogRow` 工具核验轨迹**、**单条连续对话流（含结案分割线与在途追问自动抢占，无多余会话切换或停止按钮）**、**结构化 UI 卡片**（订单卡、物流异常时间线卡、可选售后方案卡 + 一键动作协议）、**商品破损/面单照片上传与视觉识别**、一键转人工排队提示与 5 星满意度评价。
- 提供一行嵌入脚本 `<script src="http://127.0.0.1:8088/vera-widget.js" data-channel="YOUR_CHANNEL_UUID" data-token-endpoint="https://your-host.example.com/api/vera-embed-token" defer></script>`，支持 `window.Vera.open()` / `sendProductCard(card)` / `requestHuman()` / `trackEvent(evt)` 等标准前端集成方法。

| 手机 H5 客服咨询页 | 第三方商城内嵌悬浮挂件演示 |
| :---: | :---: |
| <img src="./docs/screenshots/visitor-h5.png" alt="手机 H5 客服页" width="100%" /> | <img src="./docs/screenshots/storefront-widget.png" alt="商城内嵌悬浮挂件演示" width="100%" /> |

### 2. 客服坐席三栏开放画布工作台、一键宏与事件驱动智能派单
- 统一汇聚全渠道会话（网页、网站挂件、企业微信 / 微信客服、飞书、微信公众号与自定义 Webhook），支持人工无缝接管、悬浮毛玻璃公开回复与**内部备注（严格与 AI 上下文隔离）**、**无损 AI 上下文重置边界**、**实时访客情绪/意图洞察与进线浏览轨迹**、**`/` 快捷短语补全**、**一键宏动作（Macros）**、**会话延后提醒（Snooze）与到期自动唤起**、事件驱动 **ACD 最小负载自动派单**、基于 ADK 的只读智能回复助手（Copilot），以及支持分层治理与冲突覆盖的跨会话**客户长期记忆**。

<p align="center">
  <img src="./docs/screenshots/desk-workbench.png" alt="坐席三栏工作台与客户长期记忆" width="100%" />
</p>

### 3. ADK 运行时与渠道出站控制台（`/desk/runtime`）
- 集中观测 **ADK-Go v2 原生运行时**状态：实时展示 Curated Model Catalog 与主/快/降级模型路由槽位（支持 OpenAI Completions/Responses、Anthropic 与 Gemini）、ADK AppInfo / A2A v1 发现端点（`/.well-known/agent-card.json`、`/api/v1/a2a/invoke`、`/api/v1/adk/*`），以及基于 PostgreSQL 持久化队列的**全渠道出站投递监控与死信一键重试（Durable Outbox）**。

<p align="center">
  <img src="./docs/screenshots/desk-runtime.png" alt="ADK 运行时与渠道出站控制台" width="100%" />
</p>

### 4. 混合检索知识库（多格式 + 网页 URL 抓取、分段微调与历史回滚）
- 支持直接导入 **PDF、Word (`.docx`)、Excel (`.xlsx`)、CSV、Markdown、TXT** 以及**公网帮助页 URL 自动抓取入库（内置 SSRF 校验）**，提供分类管理、分屏实时排版编辑、**切分段落逐段微调**、**历史版本一键回滚**，底层采用 **中文分词关键词（BM25）+ 向量语义相似度（pgvector）混合融合召回**。

<p align="center">
  <img src="./docs/screenshots/desk-knowledge.png" alt="混合检索知识库" width="100%" />
</p>

### 5. 可视化系统设置、营业时间路由与声明式事件自动化
- 后台界面化管理模型连接与连通测试、退款自助确认限额、**营业时间配置与非工作时段离线建单兜底**、ACD 自动派单开关、网站悬浮挂件样式、多渠道回调联调、外部工具扩展、多店铺空间切换，以及**定时巡检任务 + 声明式事件自动化规则（`Event → Conditions → Actions`）**。

| 网站挂件配置与全渠道接入 | 自动化与定时巡检任务 |
| :---: | :---: |
| <img src="./docs/screenshots/desk-channels-widget.png" alt="网站挂件与多渠道接入" width="100%" /> | <img src="./docs/screenshots/desk-automations.png" alt="自动化与定时任务" width="100%" /> |

### 6. 服务质量评测工作台、生产飞轮与 Langfuse 全链路闭环
- 内置 **8 套 / 199 题**脱敏双语与开源基准评测语料 [`testdata/evals/`](./testdata/evals/)（中文 34 题 + 中文投诉 36 题 + VitaBench/Meeseeks 24 题 + SOP-Maze 16 题 + 英文 20 题 + Bitext 30 题 + ASAPP ABCD 24 题 + τ-bench Retail 15 题），支持 **`pass^3` 稳定性验证**、Safe Mock Replay 安全回放、一键模拟生产飞轮（`make flywheel`），并经单一全局 OTel Provider 向 **Langfuse Cloud** 同步语义链路与评分。
- **v2.2 真实在线模型实测基准**（`qwen3.8-flash` + `BAAI/bge-m3`，详情见 [`docs/benchmarks/v2.2-benchmark-report.md`](./docs/benchmarks/v2.2-benchmark-report.md)）：`make eval` 26 场景 `pass^3` **26/26（0 越权退款）**；英文旗舰 20 题均分 **`87.95`（`0` 红线、`PROMOTE`）**、中文全链路 34 题通过率 **`82.35%`（`28/34`）**、SOP-Maze 均分升至 **`76.38`（红线 `4 → 2`）**、Sierra τ-bench Retail **`73.33%`（`0` 红线）**；SSE 3 并发 **`6/6` Goodput `100.0%`**（TTFT `P50=3,390 ms`、avg TPOT `29.8 ms`、E2E `P50=4,227 ms`、Mid-Stream Abort `PASS`）。

<p align="center">
  <img src="./docs/screenshots/desk-evals.png" alt="服务质量评测与版本对比" width="100%" />
</p>

---

## 系统架构（彻底解耦多服务部署）

Vera 采用 **2 个独立 Go 服务 + 2 个独立前端** 的解耦多服务架构（另附可选的 `cmd/vera-seed` 演示数据初始化工具与内置 `vera adk` 通用 CLI 启动器）：

| 服务 | 默认端口 | 职责 |
| --- | --- | --- |
| **Vera 客服核心 API**（`cmd/vera`） | `:8088` | REST / AG-UI SSE 接口、**ADK-Go v2 (`google.golang.org/adk/v2` v2.9.0) 原生运行时**（PostgreSQL `session`/`artifact`/`memory` 服务）、单一全局 OTel + Langfuse 观测、`internal/runtimefence` 持久化围栏、`internal/redact` 密钥脱敏、`internal/modelcatalog` 模型目录、`internal/channel` 全渠道适配与可靠 PG `OutboxService`、原生 A2A v1（`/.well-known/agent-card.json`、`/api/v1/a2a/invoke`）、鉴权保护的 `/api/v1/adk/*`、`vera adk` CLI 启动器、ParadeDB + pgvector 混合知识检索与 `/vera-widget.js` 挂件 SDK |
| **独立参考电商业务后端**（`cmd/sample-commerce`） | `:8090` | 模块化分包实现（`examples/sample-commerce/`），独立 PostgreSQL `commerce` schema 持久化订单/物流/幂等退款流水，校验 `HMAC-SHA256` 5 分钟防重放签名，与客服核心彻底解耦 |
| **客户端前端**（`VITE_APP_MODE=visitor`） | `:5173` | 开放画布手机版 H5 客服页（`/`）、无边框内嵌挂件页（`/embed`）、中英双旗舰店一键切换与商城悬浮挂件演示 |
| **坐席工作台前端**（`VITE_APP_MODE=desk`） | `:5174` | 三栏开放画布接待台（含 `WorkLogRow` 工具轨、可点政策溯源、`⌘K` 命令面板）、ADK 运行时与出站控制台（`/desk/runtime`）、SLA 工单台、审批中心、知识库与知识挖掘、评测与智能质检、设置中心 |

### 核心工程亮点
- **ADK-Go v2 原生运行时与全量 PG 持久化**：基于 `google.golang.org/adk/v2`（`v2.9.0`）构建主对话智能体、坐席 Copilot 与 Eval 语义裁判，配套 PostgreSQL 原生 `session.Service` / `artifact.Service` / `memory.Service`（迁移 `000015`）及 `MergedSkillSource` 技能源；同一二进制内置 `vera adk console` 与 `vera adk web` CLI，原生暴露 A2A v1 发现卡（`GET /.well-known/agent-card.json`）、鉴权 A2A JSON-RPC（`/api/v1/a2a/invoke`）与鉴权 `/api/v1/adk/*` REST 接口。
- **外置策略执行、单调围栏与幂等账本（Decoupled Policy Enforcement + Fencing Token + Idempotency Keys）**：双键幂等工具执行账本（`uncertain` 状态严禁自动重试）+ 两级资金审批门禁（限额内客户自助确认，超限额强制人工审批）+ ADK `GuardrailPlugin` 聚光隔离护栏（Spotlighting）与两阶段防注入 + PostgreSQL 持久化围栏令牌（`internal/runtimefence`，阻止被抢占/重置/删除会话的僵尸回写）+ 集中式凭据脱敏（`internal/redact`）+ `internal/arch` AST **架构适应度函数（Architectural Fitness Functions）**。
- **单一 OTel Provider 与可靠事务发件箱（Transactional Outbox）**：通过 `adk/v2/telemetry` 独占注册全局 TracerProvider / LoggerProvider，统一服务于 Vera、Langfuse OTLP 与 ADK 调试处理器；`internal/channel` 提供飞书、企微、企微客服、微信公众号与通用 Webhook 统一适配、入站去重防抖与 PostgreSQL 持久 Outbox 死信重试（`/api/v1/desk/channels/outbox`）。
- **追问抢占、单线程协同与事件驱动 ACD 派单**：基于 Redis Pub/Sub 的在途 AI Run 注册表（访客快速连发追问或转人工接管时秒级中断在途流，配合持久化围栏杜绝旧回复竞态）+ 事件驱动 ACD 自动派单（按在线状态、技能组与最小并发负载自动分流，结单自动出队）。
- **基于能力隔离的声明式智能体与零沙箱边界（Capability-Based Allowlist）**：按店铺或技能组配置智能体人设、安全工具白名单、确定性转人工触发词、结构化白名单 UI 卡片与在线可编辑服务流程（SOP Playbooks），架构与 AST 测试层面彻底禁止向 C 端客服引入代码/Shell 执行沙箱。
- **在线盲审 + `pass^k` 离线评测闭环与演进式剧本**：会话解决后自动执行 CARE 盲测质检（含承诺兑现检测）+ **26 场景（`E01`–`E26`）× `pass^k`（`pass^3`）一致性门禁**、199 题评测集与留出集门控的增量 SOP 演进（ACE Evolving Playbooks）；默认预置 `Vera 旗舰店`（中文）与 `Vera Global Store`（全英文）双工作空间，支持 006 真实电商账务/多包裹/电子发票与坐席 CRM PII 默认脱敏+审计解密。

---

## 快速启动

### 方式 A：30 秒一键全栈启动（免 API Key）
```bash
make quickstart
# 停止并清理：make quickstart-down
```
内置 `demo-llm` 零 Key 演示服务，自动拉起 ParadeDB PG17、Redis 7、`sample-commerce`、`vera` API、客户门户（`:5173`）与坐席工作台（`:5174`）；在 `.env` 配置真实 `LLM_BASE_URL` / `LLM_API_KEY` / `LLM_PRIMARY_MODEL`（或宿主机 Ollama `http://host.docker.internal:11434/v1`）即可无缝切换。

### 方式 B：本地源码开发
### 1. 启动基础设施（ParadeDB PG17 + Redis 7）
```bash
cp .env.example .env
make up
```

### 2. 启动独立参考电商后端（`:8090`）与 Vera 客服 API（`:8088`）
```bash
# 终端 1 — 独立持久化电商业务后端
make dev-commerce

# 终端 2 — Vera 纯 Go 客服核心 API（在 .env 配置 COMMERCE_API_URL=http://127.0.0.1:8090）
make dev-api

# 可选 — 使用内置 ADK-Go v2 通用 CLI 直接在终端或 ADK Web UI 调试智能体
go run ./cmd/vera adk console
go run ./cmd/vera adk web api webui a2a appinfo
```

### 3. 启动两个独立前端（`:5173` 与 `:5174`）
```bash
# 终端 3 — 手机 H5 客户端与悬浮挂件演示
make dev-visitor

# 终端 4 — 客服坐席运营工作台
make dev-desk
```

打开浏览器访问：
- **手机 H5 客户端 & 挂件演示**：`http://127.0.0.1:5173`（英文旗舰店可切右上角 `Global EN` 或访问 `?workspace=global-flagship&lang=en`）
- **客服坐席运营工作台**：`http://127.0.0.1:5174`（默认管理员：`admin@vera.local` / `vera-admin-123`；ADK 运行时与渠道出站控制台位于 `/desk/runtime`）
- **客服 API 健康检查 & A2A 发现卡**：`http://127.0.0.1:8088/healthz` · `http://127.0.0.1:8088/.well-known/agent-card.json`
- **独立电商后端健康检查**：`http://127.0.0.1:8090/healthz`

---

## 生产构建与测试验证

```bash
# 运行 Go + 前端静态检查、sqlc 护栏、双语校验与类型检查
make lint

# 分别构建 Go 纯 API 二进制与两套独立前端产物（dist-visitor / dist-desk）
make build

# 运行 Go 静态检查、AST 架构边界守卫与竞态测试
make test

# 运行离线 26 场景（E01–E26）智能体轨迹回归测试
make eval
```
