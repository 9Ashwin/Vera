# 挂件嵌入、多渠道、A2A/ADK 与外部电商系统接入

Vera 的架构目标是不绑定任何特定商城、IM 平台或智能体调用方：访客端网站挂件、坐席工作台免登嵌入、企业微信/飞书消息渠道、跨智能体协议与交易系统全部通过标准化协议解耦接入。

## 1. 生产级多渠道网页嵌入（`/vera-widget.js` 与 `embed_channels`）

Vera 通过 **`embed_channels`** 提供可隔离多站点/多业务的网页嵌入能力，可在坐席工作台 **「设置 → 渠道与挂件 → 网页嵌入渠道」** 管理，并统一通过单一规范脚本 `/vera-widget.js` 与 `window.Vera` JS SDK 接入。

### 安全模型与核心特性

1. **严格宿主域名校验（CSP `frame-ancestors` + CORS）**：
   - 每个嵌入渠道独立维护 `allowed_origins` 白名单（支持精确 Origin 与通配子域 `*.example.com`，严格校验 scheme/port 并拦截多级跨站注入）。
   - 提供 `GET /api/v1/embed-frame-policy?channel_id={id}`（或基于 `X-Embed-Page-URI`），返回精确的 `Content-Security-Policy: frame-ancestors ...` 响应头，可直接对接 Nginx `auth_request` / 反向代理防盗嵌，禁用或未知渠道默认 fail-closed（`frame-ancestors 'none'`）。
2. **双令牌机制 + 会话 HMAC 签名轮换**：
   - **安全换取模式（推荐）**：宿主后端使用高权限发布令牌（`vera_em_...`）调用 `POST /api/v1/embed/{channelId}/exchange` 换取 30 分钟有效期、绑定渠道且受 Origin 校验的临时会话令牌（`vera_ems_...`），下发给浏览器挂件脚本（Token 仅通过 `Authorization: Embed <token>` Header 传递，禁止放入 URL 查询参数）。
   - **静态令牌模式**：也支持直接在独立站前端注入只读场景的渠道脚本。
   - 每次创建嵌入式访客会话后，服务端基于渠道发布密钥签发 `X-Embed-Session` HMAC 签名；管理员点击 **轮换令牌**（`POST /api/v1/desk/embed-channels/{channelId}/rotate-token`）后，旧会话签名与在途会话立即失效。
3. **三层限流、独立智能体绑定与事件 Webhook**：
   - 支持按单渠道配置单 IP 分钟级限流与渠道日级总量配额；
   - 支持直接绑定特定 **Agent Profile** 与默认 **Skill Group**，为售前咨询、售后退换或 VIP 专席提供差异化提示词与工具白名单；
   - 支持配置带 SSRF 校验的异步 HTTPS 事件 Webhook（支持可选 `X-Vera-Webhook-Signature` HMAC-SHA256 签名），实时推送 `message_sent`、`message_received`、`handoff_created`、`approval_requested` 事件。

### 生产嵌入代码（安全换取模式）

```html
<script
  src="https://your-vera-api.example.com/vera-widget.js"
  data-channel="YOUR_EMBED_CHANNEL_UUID"
  data-token-endpoint="https://your-host.example.com/api/vera-embed-token"
  data-position="bottom-right"
  defer
></script>
<script>
  // 宿主后端代理调用 POST /api/v1/embed/{channelId}/exchange 返回 { session_token, expires_in }
  window.Vera?.setContext({ buyer_external_id: 'buyer-10086', order_id: 'ORD-20260401' })
</script>
```

挂件点击后在安全 iframe 中加载轻量单入口页面 `/embed/{channelId}`（构建产物 `embed.html`，通过精确 Origin 的 `postMessage` 握手传递 `vera_ems_` 令牌，绝不向 `'*'` 广播敏感凭据）。

### 编程式联动（`window.Vera` JS SDK）

第三方商城可在“联系客服”按钮或订单页调用 `window.Vera` 暴露的全局方法，直接携带订单上下文或商品卡片发起对话：

```js
window.Vera?.init({
  channel: 'YOUR_EMBED_CHANNEL_UUID',
  tokenEndpoint: 'https://your-host.example.com/api/vera-embed-token',
  position: 'bottom-right',
})
window.Vera?.setContext({ buyer_external_id: 'buyer-alice', order_id: 'ORD-10086' })
window.Vera?.openWithQuery('帮我查看这笔订单的退货条件')
window.Vera?.sendProductCard({ title: 'Vera 智能网关', sku: 'VG-100', price: '¥599' })
window.Vera?.requestHuman()
```

### 坐席台内一键侧滑联调

登录坐席工作台后，点击页面右上角 **「访客端预览」** 即可在当前标签页右侧滑出 390px 移动端模拟窗，直接对着当前店铺发消息、上传破损图片、触发退款审批或转人工，与左侧坐席工作台实时同屏联调，无需来回切换浏览器标签。

## 2. 坐席工作台嵌入式部署与宿主系统 SSO（`/desk?embed=1`）

需要将 Vera **坐席工作台管理端/工作台视图** 直接嵌入企业内部 ERP、CRM 或商家后台系统时，可结合 **宿主免登票据接口** 与无壳嵌入模式：

1. **宿主服务端签发一次性票据（60 秒单次有效，不可重放）**：
   使用环境密钥 `X-SSO-Secret`（对应 `DESK_SSO_SECRET`）、具备 `sso:issue`/`admin`/`*` 作用域的 `X-API-Key` 或管理员 Bearer Token 调用：

   ```http
   POST /api/v1/auth/sso/ticket
   Content-Type: application/json
   X-SSO-Secret: <DESK_SSO_SECRET>

   {
     "workspace": "default",
     "email": "agent-lin@company.com",
     "name": "林客服",
     "role": "operator",
     "target_path": "/desk/inbox",
     "auto_provision": true
   }
   ```

2. **嵌入免登 iframe 地址**：
   服务端返回单次 `ticket` 后，宿主页面以 iframe 加载无侧边栏的纯净模式地址：

   ```text
   https://your-vera-desk.example.com/desk?embed=1&ticket=<ONE_TIME_TICKET>
   ```

3. **iframe 生命周期通信与安全头**：
   - 配置 `DESK_FRAME_ANCESTORS` 指定允许嵌入 `/desk` 页面的宿主源列表（输出响应头 `Content-Security-Policy: frame-ancestors ...`）；
   - `/desk?embed=1` 自动通过 `POST /api/v1/auth/sso/exchange` 换取标准 JWT，并严格按校验后的 `referrer` 原点向父窗口发送 `vera:desk-ready`、`vera:desk-route` 与 `vera:desk-token-invalid` 事件（父窗口亦可按 `origin` 下发路由切换指令）。

## 3. 飞书 / Lark、企业微信与微信客服双模接入

在 **「设置 → 渠道与挂件 → 全渠道消息接入」** 中可添加并配置 `wecom`（企业微信）、`wecom_kf`（微信客服）、`feishu`（飞书）、`lark`（Lark 国际版）、`wechat_mp`（微信公众号）与 `webhook`（自定义回调）：

### 接入模式与平台协议支持

| 渠道类型 | 接入模式 | 加密与验签 | 交互与流式能力 |
| --- | --- | --- | --- |
| **飞书 / Lark** (`feishu` / `lark`) | `websocket`（官方 SDK 长连接，免公网回调 IP） / `webhook` | `X-Lark-Signature` + AES-256-CBC `encrypt` 解密 + 群聊 `@机器人` 精准过滤 | CardKit v1 流式更新卡片、Thread 话题回复及自动降级私信、富文本 `post`/图片/文件下载 |
| **企业微信** (`wecom`) | `websocket`（AI Bot 长连接 `wss://openws.work.weixin.qq.com`，`aibot_subscribe` + 30s 心跳） / `webhook`（`GET` 验签 + `POST` XML 回调） | SHA1 `msg_signature` + AES-256-CBC `echostr` & XML `<Encrypt>` 加解密 | `aibot_respond_msg` 流式替换帧、群聊 `@BotName` 剥离、引用消息提取、AES 加密媒体下载与应用内 DM (`touser`) |
| **微信客服** (`wecom_kf`) | `webhook` 触发 + `sync_msg` 游标拉取 | SHA1 + AES-256-CBC 回调验签与解密 | `kf/send_msg` 客户回复 + `kf/service_state/trans` 一键转接指定企微客服接待员 |

### 运行时可靠性、命令与会话治理

1. **Redis 高可用主备选主与长连接保活**：多副本部署下通过 `SET ... NX PX 15000` 抢占渠道长连接主权，每 5 秒 Lua 续期、异常指数退避重连（1s → 30s）并每 6 小时主动平滑换连；渠道运行状态（`connected` / `connecting` / `standby` / `error` / `webhook`）可在设置页与接口响应中实时观测，修改渠道配置后自动热重载。
2. **工作池限流、会话粒度隔离与快捷斜杠指令**：
   - 内置有界工作池与单用户滑动窗口限流（60 秒 10 条），快捷指令不受限流阻塞；
   - 支持按访客单会话（`user`）或按群聊/话题 Thread（`thread`，落盘 `im_channel_sessions`）隔离上下文；
   - 原生支持 IM 斜杠指令（智能跳过普通 URL 路径）：`/help`（指令说明）、`/info`（当前渠道与会话状态）、`/clear`（重置上下文开启新会话）、`/stop`（中断当前在途生成）、`/human`（立即转接人工客服）。
3. **入站防抖、人工短路与 Durable Outbox 死信重投**：
   - Webhook 与长连接入站统一经过消息去重（`channel_inbound_dedup`）；sessions 处于 `human_handling` 时绝不触发 AI 抢答；
   - 失败消息进入 `channel_outbox` 指数退避重试与死信监控，可在 `/desk/runtime` 查看或调用 `POST /api/v1/desk/channels/outbox/{id}/retry` 重投。

### 微信客服（`wecom_kf`）生产部署、固定出口代理与排障

1. **生产入站与出站链路**：
   - **入站**：企业微信向 `POST /api/v1/channels/{id}/webhook` 推送加密事件通知（含 `GET` `echostr` 接入验证）；Vera 完成 SHA1 验签与 AES-256-CBC 解密后，携带游标调用 `/cgi-bin/kf/sync_msg` 拉取真实客户消息并写入工作台会话；
   - **出站与转人工**：AI 自动回复与人工坐席回复经 `/cgi-bin/kf/send_msg` 下发；工作台派单转接企微人工接待员时调用 `/cgi-bin/kf/service_state/trans`（`service_state = 3`）。
2. **必需配置项（`channels.config`）**：
   - 必填：`corp_id`、`app_secret`、`open_kf_id`、`token`、`encoding_aes_key`；
   - 选填：`api_base_url`（默认 `https://qyapi.weixin.qq.com`）。当 Vera 主服务运行在无固定公网 IP 的节点或家庭宽带环境下，可填为带随机密钥前缀的公网中继地址（例如 `https://relay.example.com/_wecom_qyapi/<RANDOM_SECRET_TOKEN>`），由具备固定出口 IP 的网关统一转发至 `qyapi.weixin.qq.com`。
3. **固定出口反向代理（Nginx）参考**：
   - 仅代理 `/cgi-bin/` 路径并校验随机路径密钥，显式关闭该路径 `access_log` 与收紧配置权限（`chmod 0640 root:www-data`），防止 `corpsecret` 或 `access_token` 落盘泄露：
     ```nginx
     # /etc/nginx/sites-available/your-site (chmod 0640 root:www-data)
     location ^~ /_wecom_qyapi/<RANDOM_SECRET_TOKEN>/cgi-bin/ {
         access_log off;
         proxy_pass https://qyapi.weixin.qq.com/cgi-bin/;
         proxy_ssl_server_name on;
         proxy_set_header Host qyapi.weixin.qq.com;
         proxy_connect_timeout 5s;
         proxy_read_timeout 15s;
     }
     ```
   - 务必将代理节点的固定公网出口 IP（例如 `203.0.113.10`）加入企业微信后台 **「微信客服 → 开发配置 → 企业可信 IP」**；若回源经过内网隧道，建议保持长连接心跳并仅暴露所需接口路径。
4. **常见错误码与排障**：

   | 错误码 / 现象 | 原因定位 | 处理方式 |
   | --- | --- | --- |
   | `errcode 60020`（`not allow to access from your ip`） | 请求 `qyapi.weixin.qq.com` 的公网出口 IP 未在企微可信 IP 白名单中 | 为 `wecom_kf` 渠道配置 `api_base_url` 固定出口代理，并将实际出口 IP 加入企微企业可信 IP 名单 |
   | `errcode 95003`（新客户首次回复失败） | 客户刚进线处于待接入态 `service_state = 0`（尚未由智能助手或人工领单） | Vera 在收到 `95003` 且查得 `service_state == 0` 时，会自动调用 `kf/service_state/trans`（`0 -> 1` 智能助手接管）并重试一次 `kf/send_msg` |
   | 测试 / 未认证企业外部回复持续受限 | 企业微信未主体认证的测试企业对外部微信访客的 `kf/send_msg` 接口存在平台能力限制 | 生产环境需使用已完成主体认证的企业微信号；测试阶段可先核对 `gettoken`、`sync_msg` 与内部接待员转接链路 |

## 4. 技能组关键词自动路由与企微 / 飞书员工自动分派

针对多产品板块转人工分派需求，Vera 支持按问题关键词自动识别板块并直接推送至对应企微/飞书员工（而非仅依赖群 Webhook）：

1. **动态技能组关键词与兜底人配置**（`PUT /api/v1/desk/skill-groups/{slug}`，管理员角色）：
   - 为各业务板块设置优先级权重（`priority_weight`）、触发关键词数组（`auto_route_keywords`）以及兜底企微 UserID（`default_wecom_userid`）与飞书 OpenID（`default_feishu_open_id`）；
   - 转人工发生时，系统优先按权重从高到低匹配会话摘要/访客标签确定目标技能组。
2. **个人 IM 账号绑定与分级派单**：
   - 坐席可在工作台左下角个人资料弹窗（`PATCH /api/v1/desk/profile`）绑定自己的 `wecom_userid` 与 `feishu_open_id`；
   - 当智能派单（ACD）将排队会话分配给在线坐席时，**或当暂无在线坐席而触发技能组兜底时**，`IMDispatcher` 自动执行：
     - **微信客服渠道来客**：调用 `/cgi-bin/kf/service_state/trans`（`service_state = 3`）将客服会话直转对应企微员工；
     - **企业微信员工私信**：通过工作区活跃 `wecom` 应用渠道向员工 `touser` 发送访客与问题摘要通知及工作台直达链接；
     - **飞书 / Lark 员工交互卡片**：向员工 `open_id` 发送带问题详情与 **「前往 Vera 工作台处理」** 跳转按钮的交互卡片；
     - 全部分派触达动作写入审计日志（`im.employee_dispatched`）。

### 飞书 / Lark 审批通知（支持免拉群私聊与审批群）

针对高金额人工复核单，Vera 支持在审批全生命周期向飞书或 Lark 推送交互卡片，且不会影响主流程响应延迟：

1. **触发时机与范围**：
   - 仅针对需要坐席/管理员介入的**人工审批单**（例如超限额退款或退货申请）异步触发通知，访客自助确认单不会推送；
   - 在审批单**发起**，以及**批准执行成功 / 驳回 / 执行失败 / 上游超时待核对**时，分别推送不同主题色卡片（橙/绿/灰/红），附带 **「前往审批台处理」**（`/desk/approvals`）与 **「查看原会话」**（`/desk?conversation=...`）直达按钮。
2. **三种送达方式（可在工作区活跃 `feishu` / `lark` 渠道的「配置凭据」中单选或组合配置）**：
   - **免拉群直推个人私聊**：配置 `approval_notify_open_ids`（飞书个人 `open_id`，如 `ou_example_owner`，多个逗号分隔），无需创建群聊即可由同渠道自建应用机器人（`app_id` + `app_secret`）直接发送个人私聊卡片；
   - **应用机器人推送审批群**：配置 `approval_chat_id`（目标群 `oc_...`，需自建应用凭证），适用于已有固定值班群或启用了飞书 WebSocket 长连接无公网回调的部署环境；
   - **群自定义机器人 Webhook**：配置 `approval_webhook_url` 及可选 `approval_webhook_secret`（启用后自动按 `<timestamp>\n<secret>` 计算 HMAC-SHA256 Base64 `sign`），无需自建应用凭证即可推群；
   - **群消息 `@` 提醒人**：配置 `approval_mention_open_ids`（OpenID 列表或 `all`），仅在新建待审批的**群消息**卡片中插入 `<at id=...></at>`，个人私聊与审批完结回执不重复 `@`。
3. **卡片内一键审批、演练测试与审计留痕**：
   - **自建应用卡片直接批准 / 驳回（免公网回调）**：通过 **「免拉群直推私聊（`open_id`）」** 或 **「应用机器人推群（`chat_id`）」** 下发的审批卡自带 **「✅ 批准并执行」** 与 **「❌ 驳回申请」** 交互按钮（附飞书原生二次确认弹窗）。审批完成或驳回后原地替换卡片状态并弹出 Toast（注：群自定义 Webhook 协议不支持回传交互，保留跳转工作台按钮）。
   - **飞书开放平台回调配置**：在飞书应用管理台 **「事件与回调 → 回调配置」** 选择 **「使用长连接接收回调」**，订阅 **`card.action.trigger`（卡片回传交互）** 并发布版本即可生效。
   - **操作人权限强校验**：点击卡片的飞书用户必须满足其一（跨工作区操作与 `viewer` 只读角色硬拒绝，且 `@all` 通配符永不赋权）：
     - 在 Vera 工作台个人资料绑定了对应 `feishu_open_id` 且角色为 `operator` / `admin` / `owner`；
     - 或其个人 `open_id` 被管理员显式列入该飞书渠道的 `approval_notify_open_ids` / `approval_mention_open_ids`。
   - **一键连通性验证**：管理员可在渠道配置卡片点击 **「发送测试审批卡」**（或调用 `POST /api/v1/desk/channels/{id}/test-approval-notify`），测试演练卡同样可点击验证回调与权限且**不会产生真实退款单**；所有投递、演练与审批回传均写入审计日志（`im.approval_notified` / `im.approval_test_sent` / `im.approval_card_action` / `im.approval_card_denied`）。

## 5. A2A v1、ADK REST 与 `vera adk` CLI 接入

Vera 2.0 原生兼容 **Agent2Agent (A2A) v1** 与 **ADK-Go v2** 标准接口：

- **公开 Agent 发现卡**：`GET /.well-known/agent-card.json` 返回标准 A2A Agent Card，指向规范调用地址 `/api/v1/a2a/invoke`。
- **鉴权 A2A JSON-RPC**：向 `POST /api/v1/a2a/invoke` 发送标准 A2A 请求，需携带坐席 JWT（`Authorization: Bearer <token>`）或工作区 API Key（`X-API-Key: rdk_...`）。
- **鉴权 ADK REST / AppInfo**：`/api/v1/adk/list-apps`、`/api/v1/adk/apps/vera/app-info` 及全部 `/api/v1/adk/*` 接口均受同等鉴权保护，方便企业内部平台或调试工具直接检查会话、产物与智能体配置。
- **内置 `vera adk` 通用 CLI**：
  ```bash
  # 在终端直接与 PostgreSQL 持久化的 Vera ADK 智能体对话
  ./bin/vera adk console

  # 启动内置 ADK Web UI + API + A2A + AppInfo 调试服务（默认 -write-timeout 10m）
  ./bin/vera adk web api webui a2a appinfo
  ```

## 6. 外部电商系统接入（`CommerceProvider` + HMAC-SHA256）

Vera 核心服务不直接持有业务订单表，而是通过 `internal/ecommerce.Provider` 接口访问外部电商微服务（参考实现见 `cmd/sample-commerce` 与 `examples/sample-commerce/`）。

### 接口契约一览

| 方法与路径 | 用途 | 幂等要求 |
| --- | --- | --- |
| `GET /v1/orders?buyer_external_id=...` | 查询买家名下订单列表 | 只读 |
| `GET /v1/orders/{order_id}?buyer_external_id=...` | 校验订单归属并返回商品、金额与状态 | 只读 |
| `GET /v1/orders/{order_id}/shipping?buyer_external_id=...` | 查询承运商、运单号与最新物流轨迹 | 只读 |
| `POST /v1/refunds` | 创建退款单（携带 `idempotency_key`） | **强幂等** |
| `POST /v1/returns` | 创建退货单 RMA（携带 `idempotency_key`） | **强幂等** |

### HMAC-SHA256 防重放签名规范

当配置了 `COMMERCE_HMAC_SECRET` 后，Vera 发往外部电商服务的每个请求都会携带两个校验头：

- `X-Vera-Timestamp`：当前 Unix 秒级时间戳（服务端拒绝超过 ±300 秒的重放请求）；
- `X-Vera-Signature`：`HMAC-SHA256(secret, "<timestamp>.<METHOD>.<PATH>.<RAW_BODY>")` 的小写十六进制摘要。

服务端验签参考（Go）：

```go
mac := hmac.New(sha256.New, []byte(secret))
mac.Write([]byte(timestamp + "." + r.Method + "." + r.URL.Path + "." + string(rawBody)))
expected := hex.EncodeToString(mac.Sum(nil))
if !hmac.Equal([]byte(expected), []byte(r.Header.Get("X-Vera-Signature"))) {
    http.Error(w, "invalid signature", http.StatusUnauthorized)
    return
}
```

### 幂等与超时不确定态约定

1. 外部电商服务必须以 `(idempotency_key)` 为唯一键去重：相同幂等键重试时直接返回初次结果，**严禁重复打款**；
2. 若 Vera 发起退款后上游发生网络超时或 `504`，Vera 的双键幂等账本会将该笔记录标记为 `uncertain` 并**禁止自动重试**，转为人工坐席与财务对账处理。
