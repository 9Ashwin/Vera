# 产品全景与界面导览

Vera 2.0 提供**访客端（H5 / 嵌入式挂件）**与**坐席端（Operator Desk）**两套独立构建的现代化界面，采用 **开放画布对话设计（`@vera/ui`）**：提供无框流式正文、悬浮毛玻璃输入框（`.composer-glass`）、紧凑 `WorkLogRow` 工具核验轨、人工接管与内部备注隔离，以及中英双语实时切换。

## 1. 访客端对话、结构化卡片与多模态核验

访客在极简开放画布中直接选择订单卡片、上传破损/面单照片进行视觉识别，通过紧凑的 `WorkLogRow` 实时查看 AI 核验轨迹（采用单条连续对话流与结案分割线，生成中可随时发送新消息自动抢占旧回复，不暴露会话切换或停止按钮）；系统自动渲染**订单卡、物流异常时间线卡、可选售后方案卡**（带一键动作按钮），限额内可一键确认退款申请：

![访客端 H5 对话与卡片](/screenshots/visitor-h5.png)

也可通过一行 `<script src="/vera-widget.js" data-channel="..." data-token-endpoint="...">` 嵌入任意电商独立站：

![嵌入式客服挂件](/screenshots/storefront-widget.png)

## 2. 坐席人机协同工作台、一键宏与智能派单

左栏按状态过滤会话并展示延后提醒徽标；中栏以开放画布呈现完整对话流、`WorkLogRow` 工具轨迹、结构化卡片与内部备注（严格与 AI 上下文隔离），顶栏采用毛玻璃滚动渐隐（`.surface-glass` + `.topbar-scroll-fade`）并集成**一键宏（Macros）**、**会话延后提醒（Snooze）**与标签管理，悬浮毛玻璃输入框支持 **`/` 快捷短语补全**；右栏聚合访客 CRM 订单、实时情绪/意图洞察、**长期记忆 2.0（待确认推断审批、在线编辑、覆盖历史追溯、单客开关与合规清空）**与快捷工单创建，并支持按在线状态、技能组与并发容量进行事件驱动 **ACD 自动派单**：

![坐席人机协同工作台](/screenshots/desk-workbench.png)

## 3. ADK 运行时与渠道出站控制台（`/desk/runtime`）

Vera 2.0 新增专属运维控制面 `/desk/runtime`，一屏观测 **ADK-Go v2 原生运行时**状态：
- **Model Catalog 与路由槽位**：查看精选模型目录及当前生效的 `primary` / `fast` / `fallback` 提供商与模型连接状态（支持 OpenAI Completions/Responses、Anthropic 与 Gemini）。
- **ADK / A2A 协议发现面**：核验 `GET /.well-known/agent-card.json`、`/api/v1/a2a/invoke` 及鉴权 `/api/v1/adk/*` 运行时端点状态。
- **全渠道持久化出站队列（Durable Outbox）**：实时筛选飞书 / 企微 / 微信客服 / 公众号 / Webhook 的待发、成功与死信（`dead`）消息，支持一键重投死信条目。

![ADK 运行时与渠道出站控制台](/screenshots/desk-runtime.png)

## 4. 知识库、网页 URL 抓取、结构化 FAQ 与 SOP Playbooks

支持多格式上传（PDF/DOCX/XLSX/CSV/MD）、**公网帮助页 URL 抓取入库（内置 SSRF 防护）**、结构化 FAQ（标准问+相似问+失效日期+命中统计）、分块微调、版本回滚、线上知识挖掘一键采纳，以及热编辑工作空间 SOP（经 `MergedSkillSource` 实时注入 ADK 智能体）：

![知识库与检索测试](/screenshots/desk-knowledge.png)

## 5. 服务质量评测（Eval Studio）

内置 8 套共 199 题多语回归集，支持实验功能折叠下的 Safe Mock Replay 与 RSI 演进、Markdown 渲染实测回复、确定性硬门禁判定、ADK 语义裁判评语、版本 A/B Diff 与单一全局 OTel Provider 驱动的 Langfuse Cloud 全链路同步：

![Eval Studio 评测中心](/screenshots/desk-evals.png)
