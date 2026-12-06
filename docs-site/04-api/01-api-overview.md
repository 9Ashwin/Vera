# REST / AG-UI SSE / ADK & A2A 接口参考

Vera API 服务默认监听 `:8088`，业务路由挂载在 `/api/v1` 前缀下，采用纯 REST JSON + AG-UI SSE 流式协议；Vera 2.0 同时原生暴露 **A2A v1 发现与调用接口** 以及 **鉴权保护的 ADK-Go v2 REST / AppInfo 接口**，与前后端完全解耦。

## 1. 认证方式与权限分层

| 通道 | 携带方式 | 适用路由 |
| --- | --- | --- |
| **坐席 JWT** | `Authorization: Bearer <access_token>`（SSE GET 支持 `?token=`） | `/api/v1/desk/*`、`/api/v1/auth/me`、`/api/v1/adk/*`、`/api/v1/a2a/*` |
| **工作区 API Key** | `X-API-Key: rdk_...`（由 `owner` 在设置页签发） | `/api/v1/desk/*`、`/api/v1/adk/*`、`/api/v1/a2a/*`（按作用域调用） |
| **访客 Embed Token** | `X-Visitor-Token: <token>` 或 `Authorization: Bearer <token>` | `/api/v1/visitor/*` |

坐席端实行 **4 级层级 RBAC**（`owner > admin > operator > viewer`），接口权限自动向下兼容；停用账号、重置密码或主动修改密码时，后端递增 `token_version` 并撤销全部刷新令牌，旧 JWT 立即失效。

## 2. 核心接口分组

### 认证、体验空间、邀请入驻与协议发现

| 方法与路径 | 权限 | 说明 |
| --- | --- | --- |
| `GET /healthz` / `GET /readyz` | 公开 | 服务健康检查、版本号与 PostgreSQL / Redis 探活 |
| `GET /.well-known/agent-card.json` | 公开 | 原生 **A2A v1 Agent Discovery Card**，声明智能体能力与 `/api/v1/a2a/invoke` 入口 |
| `GET /api/v1/auth/config` | 公开 | 返回登录页安全策略（`sandbox_enabled`、`sandbox_requires_code`、`demo_quick_login` 等） |
| `POST /api/v1/auth/login` | 公开 | 邮箱 + 密码登录（未传 `workspace` 时自动定位所属工作区） |
| `POST /api/v1/auth/refresh` / `/logout` | 公开 | 轮换或吊销 Refresh Token |
| `POST /api/v1/auth/sandbox` | 公开（双窗口限流） | 创建临时隔离体验空间（受口令、活跃数上限与 TTL 保护） |
| `GET /api/v1/auth/invitations/{token}` | 公开 | 预览工作区邀请链接元数据（工作区名、角色、过期时间） |
| `POST /api/v1/auth/invitations/{token}/accept` | 公开（限流） | 同事通过邀请链接自助设置密码并加入目标工作区 |

### Vera 2.0 ADK 运行时、A2A 与渠道出站控制面

| 方法与路径 | 最低角色 / 鉴权 | 说明 |
| --- | --- | --- |
| `GET /api/v1/desk/models/catalog` | `viewer` | 返回 Curated Model Catalog 与当前活跃的 `primary` / `fast` / `fallback` 路由器槽位状态 |
| `GET /api/v1/desk/channels/outbox` | `viewer` | 查询当前工作区 PostgreSQL 持久化渠道出站队列（支持 `?status=pending\|sent\|dead&limit=...`） |
| `POST /api/v1/desk/channels/outbox/{id}/retry` | `operator` | 将死信或失败的渠道出站条目重新入队立即投递 |
| `GET /api/v1/adk/list-apps` | 坐席 JWT / API Key | 鉴权保护的 ADK-Go v2 应用列表端点 |
| `GET /api/v1/adk/apps/vera/app-info` | 坐席 JWT / API Key | 鉴权保护的 ADK AppInfo 元数据端点（智能体树、工具与配置信息） |
| `* /api/v1/adk/*` | 坐席 JWT / API Key | 完整 ADK-Go v2 REST 调试与会话管理表面（未认证请求返回 `401`） |
| `POST /api/v1/a2a/invoke`（`/api/v1/a2a/*`） | 坐席 JWT / API Key | 鉴权保护的原生 A2A v1 JSON-RPC 跨智能体调用端点 |

> 本地或内网调试也可以直接使用内置通用 CLI：`vera adk console`（交互式终端会话）或 `vera adk web api webui a2a appinfo`（自动带 `-write-timeout 10m` 防长工具轮次中断）。

### 团队成员、安全与审计（`/api/v1/desk/*`）

| 方法与路径 | 最低角色 | 说明 |
| --- | --- | --- |
| `GET /api/v1/desk/members` | `viewer` | 列出当前工作区所有成员及角色状态 |
| `POST /api/v1/desk/profile/password` | `viewer` | 修改个人登录密码并安全轮换 Token |
| `POST /api/v1/desk/members` | `admin` | 直接创建同事账号（可选自动生成 14 位强临时密码）或关联已有邮箱 |
| `PATCH /api/v1/desk/members/{id}/role` | `admin` | 变更成员角色（严格防越权及最后一位 `owner` 保护） |
| `PATCH /api/v1/desk/members/{id}/status` | `admin` | 启用/停用成员（停用立即吊销全部活跃会话） |
| `POST /api/v1/desk/members/{id}/reset-password` | `admin` | 重置临时密码并强制旧会话下线 |
| `DELETE /api/v1/desk/members/{id}` | `admin` | 将成员移出当前工作区 |
| `GET / POST / DELETE /api/v1/desk/invitations` | `admin` | 创建、查询与撤销可控次数/有效期的邀请链接 |
| `GET /api/v1/desk/audit-logs` | `admin` | 查询工作区管理与业务审计日志 |
| `GET / POST / DELETE /api/v1/desk/api-keys` | `owner` | 签发与撤销工作区 API Keys |

### 访客对话、知识库、工单与评测

| 分组 | 路径前缀 | 说明 |
| --- | --- | --- |
| **访客流式对话** | `POST /api/v1/visitor/conversations/{id}/messages` | AG-UI SSE 流式回答（支持连发追问抢占旧 Run、单 IP 限流与沙箱轮次配额、以及 `RICH_CARD` 结构化卡片帧） |
| **在途 AI 即时取消** | `POST /api/v1/visitor/conversations/{id}/cancel` | 通过 Redis Pub/Sub `RunRegistry` 立即中断当前对话的在途 AI 生成流并下发 `RUN_CANCELED` |
| **无损上下文重置** | `POST /api/v1/visitor/conversations/{id}/clear-context`、`POST /api/v1/desk/conversations/{id}/clear-context` | 写入 `context_cleared` 边界标记并推进持久化围栏，后续 AI 仅读取边界后消息，历史记录仍完整归档供坐席与质检查阅 |
| **访客洞察与浏览轨迹** | `POST /api/v1/visitor/activities`、`GET /api/v1/desk/conversations/{id}/insights` | 采集进线浏览/商品事件（注入 `<visitor_recent_activity>`）并输出零延迟实时情绪分、主意图与轨迹时间线 |
| **SSE 断线续传** | `GET /api/v1/visitor/conversations/{id}/stream/resume` | 基于 Redis Stream Buffer 按 `X-Vera-Run-ID` 补发断网遗漏帧 |
| **坐席效率与派单** | `/api/v1/desk/macros/*`、`/canned-responses`、`/conversations/{id}/snooze`、`/profile/capacity`、`/acd/drain` | 一键宏动作、`/` 快捷短语、会话延后提醒与到期唤起、坐席并发容量配置与事件驱动 ACD 自动派单 |
| **审批与幂等账本** | `/api/v1/visitor/approvals/{id}/decide`、`/api/v1/desk/approvals/*` | 访客限额内自确认与坐席超限审批，关联 `tool_executions` 账本 |
| **知识库与检索** | `/api/v1/desk/knowledge`、`/upload`、`/import-url`、`/search`、`/reindex` | 多格式上传、SSRF 安全网页 URL 抓取入库、结构化 FAQ、分块微调、版本回滚与混合检索调试 |
| **自动化与营业时间** | `/api/v1/desk/settings`、`GET / POST /api/v1/desk/automations` | 营业时间配置与非工作时段离线建单兜底、定时巡检任务与声明式 `Event → Conditions → Actions` 事件规则 |
| **工单与评测** | `/api/v1/desk/tickets/*`、`/api/v1/desk/evals/*`、`/api/v1/desk/metrics` | SLA 工单协同、199 题多语回归评测、Safe Mock Replay、A/B 对比与 TTFT / Auto-QA 指标 |

## 3. AG-UI SSE 事件帧格式

向 `POST /api/v1/visitor/conversations/{id}/messages` 发起请求后，服务端按 `text/event-stream` 持续推送 JSON 事件帧：

```text
data: {"type":"RUN_STARTED","threadId":"...","runId":"...","timestamp":1764300000000}

data: {"type":"TOOL_CALL_START","toolCallId":"call_1","toolCallName":"query_order"}
data: {"type":"TOOL_CALL_RESULT","toolCallId":"call_1","value":{"order_id":"ORD-10086","amount_cny":199}}

data: {"type":"CUSTOM","name":"CITATIONS","value":{"citations":[{"title":"运费险与退货运费规则","score":9.82}]}}
data: {"type":"CUSTOM","name":"APPROVAL_REQUIRED","value":{"approval_id":"...","kind":"confirmation","amount_cny":199}}

data: {"type":"TEXT_MESSAGE_START","messageId":"msg_1","role":"assistant"}
data: {"type":"TEXT_MESSAGE_CONTENT","messageId":"msg_1","delta":"已核验订单 ORD-10086..."}
data: {"type":"TEXT_MESSAGE_END","messageId":"msg_1"}

data: {"type":"RUN_FINISHED","runId":"...","value":{"model_slot":"primary","ttft_ms":420,"latency_ms":1180}}
```

## 4. `curl` 快速验证示例

```bash
# 1. 查看公开 A2A v1 发现卡
curl -s http://127.0.0.1:8088/.well-known/agent-card.json | jq

# 2. 登录获取坐席 Access Token
TOKEN=$(curl -s -X POST http://127.0.0.1:8088/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@vera.local","password":"vera-admin-123"}' | jq -r .access_token)

# 3. 查询模型目录与当前活跃路由槽位
curl -s http://127.0.0.1:8088/api/v1/desk/models/catalog \
  -H "Authorization: Bearer $TOKEN" | jq

# 4. 检查 ADK AppInfo 与渠道出站死信队列
curl -s http://127.0.0.1:8088/api/v1/adk/apps/vera/app-info \
  -H "Authorization: Bearer $TOKEN" | jq
curl -s "http://127.0.0.1:8088/api/v1/desk/channels/outbox?status=dead&limit=20" \
  -H "Authorization: Bearer $TOKEN" | jq

# 5. 调试知识库混合检索
curl -s "http://127.0.0.1:8088/api/v1/desk/knowledge/search?q=退货运费险怎么赔付" \
  -H "Authorization: Bearer $TOKEN" | jq
```

外部挂件嵌入、Webhook、A2A/ADK 与电商微服务对接详见 [挂件嵌入、多渠道与外部电商系统接入](/04-api/02-integrations)。
