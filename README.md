<div align="right">
  <strong>简体中文</strong> · <a href="./README_EN.md">English</a>
</div>

<div align="center">
  <img src="./web/public/icons/vera-mascot.svg" alt="Vera" width="84" height="84" />
  <h1>Vera</h1>
  <p><strong>开源的 AI 智能客服与售后工作台框架</strong><br/>
  面向电商与售后业务场景，把知识库检索、订单查询、退款审批与人工协同整合在同一套工作台中 · Go API + 手机 H5 / 官网挂件 + 坐席工作台</p>
  <p>
    <a href="https://github.com/9Ashwin/Vera/releases/tag/v0.2.0"><img src="https://img.shields.io/badge/release-v0.2.0-18181B?style=flat-square" alt="Release v0.2.0" /></a>
    <img src="https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.26" />
    <img src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=18181B" alt="React 19" />
    <img src="https://img.shields.io/badge/PostgreSQL_17-ParadeDB_%2B_pgvector-336791?style=flat-square&logo=postgresql&logoColor=white" alt="ParadeDB PG17" />
    <img src="https://img.shields.io/badge/Redis-7-DC382D?style=flat-square&logo=redis&logoColor=white" alt="Redis 7" />
    <img src="https://img.shields.io/badge/Langfuse-OTLP_%2B_Datasets_%2B_Scores-4F46E5?style=flat-square" alt="Langfuse" />
  </p>
  <p>
    <a href="https://9ashwin.github.io/Vera/">在线文档站 (Docs)</a> · <a href="https://9ashwin.github.io/Vera/#promo-video">文档站高清视频</a> · <a href="./CHANGELOG.md">更新日志 (Changelog)</a> · <a href="./docs/releases/v0.2.0.md">v0.2.0 发布说明</a>
  </p>
</div>

https://github.com/user-attachments/assets/6aa91cf2-ff10-49ce-89a8-6cd885f41f47

<p align="center">
  <sub>▲ <strong>48 秒全链路实录演示（1080p 有声）</strong>：混合 RAG 流式问答与政策溯源 · 订单核验与两级退款护栏 · 三栏坐席接管/切回 AI 双端同步 · 知识库 / 91 题评测 / 4 级 RBAC</sub>
</p>

> 为什么叫 Vera？ — 源自拉丁语 *vera*，意为「真实、经核验、可信赖」。在交易型客服场景中，回复“说得通顺”远远不够：每一条答复都必须建立在经核验的官方政策与实时订单事实之上，每一笔退款/退货等资金写操作都必须经过确定性两级审批与幂等账本约束，复杂异常则无缝移交人工坐席处理。

---

## 产品界面预览

### 1. 手机版 H5 客户端与官网悬浮挂件
- 原生移动端 H5 客服交互体验，支持流式 Markdown 富文本回复、**在途回复即时停止生成**、**结构化 UI 卡片**（订单卡、物流异常时间线卡、可选售后方案卡 + 一键动作协议）、**商品破损/面单照片上传与视觉识别**、一键转人工排队提示与 5 星满意度评价。
- 提供一行嵌入脚本 `<script src="http://127.0.0.1:8088/widget.js?workspace=default" async></script>`，支持 `window.Vera.open()` / `sendProductCard(card)` / `requestHuman()` / `trackEvent(evt)` 等标准前端集成方法。

| 手机 H5 客服咨询页 | 第三方商城内嵌悬浮挂件演示 |
| :---: | :---: |
| <img src="./docs/screenshots/visitor-h5.png" alt="手机 H5 客服页" width="100%" /> | <img src="./docs/screenshots/storefront-widget.png" alt="商城内嵌悬浮挂件演示" width="100%" /> |

### 2. 客服坐席三栏工作台、一键宏与事件驱动智能派单
- 统一汇聚全渠道会话（网页、网站挂件、企业微信、飞书、微信公众号），支持人工无缝接管、公开回复与**内部备注（严格与 AI 上下文隔离）**、**无损 AI 上下文重置边界**、**实时访客情绪/意图洞察与进线浏览轨迹**、**`/` 快捷短语补全**、**一键宏动作（Macros）**、**会话延后提醒（Snooze）与到期自动唤起**、会话标签、事件驱动 **ACD 最小负载自动派单**、智能回复助手（只读推荐），以及支持分层治理与冲突覆盖的跨会话**客户长期记忆**。

<p align="center">
  <img src="./docs/screenshots/desk-workbench.png" alt="坐席三栏工作台与客户长期记忆" width="100%" />
</p>

### 3. 混合检索知识库（多格式 + 网页 URL 抓取、分段微调与历史回滚）
- 支持直接导入 **PDF、Word (`.docx`)、Excel (`.xlsx`)、CSV、Markdown、TXT** 以及**公网帮助页 URL 自动抓取入库（内置 SSRF 校验）**，提供分类管理、分屏实时排版编辑、**切分段落逐段微调**、**历史版本一键回滚**，底层采用 **中文分词关键词（BM25）+ 向量语义相似度（pgvector）混合融合召回**。

<p align="center">
  <img src="./docs/screenshots/desk-knowledge.png" alt="混合检索知识库" width="100%" />
</p>

### 4. 可视化系统设置、营业时间路由与声明式事件自动化
- 后台界面化管理模型连接与连通测试、退款自助确认限额、**营业时间配置与非工作时段离线建单兜底**、ACD 自动派单开关、网站悬浮挂件样式、多渠道回调联调、外部工具扩展、多店铺空间切换，以及**定时巡检任务 + 声明式事件自动化规则（`Event → Conditions → Actions`）**。

| 网站挂件配置与全渠道接入 | 自动化与定时巡检任务 |
| :---: | :---: |
| <img src="./docs/screenshots/desk-channels-widget.png" alt="网站挂件与多渠道接入" width="100%" /> | <img src="./docs/screenshots/desk-automations.png" alt="自动化与定时任务" width="100%" /> |

### 5. 服务质量评测工作台、生产飞轮与 Langfuse 全链路闭环
- 内置脱敏双语回归评测语料 [`testdata/evals/`](./testdata/evals/)（中文 20 题 + 英文 16 题，融合核心售后政策、Bitext 口语变体、τ-bench 工具状态边界与红队硬门禁），支持 **`pass^3` 稳定性验证**、一键模拟生产飞轮（`make flywheel`）、**确定性安全硬门禁 + 智能语义评分**双层门禁、版本 A/B 对比，并自动过滤底层驱动噪音 Span、向 **Langfuse Cloud** 同步语义链路与 7 维评分。

<p align="center">
  <img src="./docs/screenshots/desk-evals.png" alt="服务质量评测与版本对比" width="100%" />
</p>

---

## 系统架构（彻底解耦多服务部署）

Vera 采用 **2 个独立 Go 服务 + 2 个独立前端** 的解耦多服务架构（另附可选的 `cmd/vera-seed` 演示数据初始化工具）：

| 服务 | 默认端口 | 职责 |
| --- | --- | --- |
| **Vera 客服核心 API**（`cmd/vera`） | `:8088` | REST / SSE 接口、Twilight SDK 显式多步智能体引擎、ParadeDB + pgvector 混合知识检索、Redis 锁与实时事件流、线上全量智能质检（Auto-QA）、知识挖掘、技能组排队与 `/widget.js` 挂件脚本 |
| **独立参考电商业务后端**（`cmd/sample-commerce`） | `:8090` | 模块化分包实现（`examples/sample-commerce/`），独立 PostgreSQL `commerce` schema 持久化订单/物流/幂等退款流水，校验 `HMAC-SHA256` 5 分钟防重放签名，与客服核心彻底解耦 |
| **客户端前端**（`VITE_APP_MODE=visitor`） | `:5173` | 手机版 H5 客服页（`/`）、无边框内嵌挂件页（`/embed`）、中英双旗舰店一键切换与商城悬浮挂件演示 |
| **坐席工作台前端**（`VITE_APP_MODE=desk`） | `:5174` | 会话接待台（含左侧鱼眼时间线、可点政策溯源、`⌘K` 命令面板）、预设模板工单台、审批中心、知识库与知识挖掘、评测与智能质检、设置中心 |

### 核心工程亮点
- **交易级安全防线**：双键幂等工具执行账本（执行状态不确定时严禁自动重试）+ 两级资金审批门禁（限额内客户自助确认，超限额强制人工坐席审批）+ 两阶段 Prompt Injection 护栏（确定性归一化规则 + 可疑输入轻量语义复核）+ HMAC-SHA256 签名跨服务调用。
- **实时中断与智能排班**：基于 Redis Pub/Sub 的在途 AI Run 注册表（访客点击「停止生成」或转人工时秒级中断在途流，杜绝旧回复竞态）+ 事件驱动 ACD 自动派单（按在线状态、技能组与最小并发负载自动分流，结单自动出队）。
- **声明式智能体定义与可编辑 SOP**：按店铺或技能组配置智能体人设、安全工具白名单、确定性转人工触发词、结构化白名单 UI 卡片与在线可编辑服务流程（SOP Playbooks），架构层面不向 C 端客服引入代码/Shell 执行沙箱。
- **线上质检 + 离线评测双闭环**：会话解决后自动执行 4 维智能质检（含承诺兑现检测）+ 22 题离线回归评测与 Langfuse 联动；点踩与转人工缺口自动进入「知识挖掘」队列一键入库。
- **中英双旗舰店多租户隔离**：默认预置 `Vera 旗舰店`（中文）与 `Vera Global Store`（全英文，含英文政策与英文对话）双工作空间，一键切换店铺并同步语言与隔离数据。

---

## 快速启动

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
- **客服坐席运营工作台**：`http://127.0.0.1:5174`（默认管理员：`admin@vera.local` / `vera-admin-123`）
- **客服 API 健康检查**：`http://127.0.0.1:8088/healthz`
- **独立电商后端健康检查**：`http://127.0.0.1:8090/healthz`

---

## 生产构建与测试验证

```bash
# 运行 Go + 前端静态检查、sqlc 护栏、双语校验与类型检查
make lint

# 分别构建 Go 纯 API 二进制与两套独立前端产物（dist-visitor / dist-desk）
make build

# 运行 Go 静态检查与竞态测试
make test

# 运行离线 22 场景智能体轨迹回归测试
make eval
```
