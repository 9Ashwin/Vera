# 挂件嵌入、多渠道、A2A/ADK 与外部电商系统接入

Vera 的架构目标是不绑定任何特定商城、IM 平台或智能体调用方：访客入口、消息渠道、跨智能体协议与交易系统全部通过标准化 HTTP 协议解耦接入。

## 1. 一行代码嵌入网站客服挂件（`/widget.js`）

在任意独立站、商城或文档站的 `<body>` 末尾引入 Vera 提供的无依赖挂件脚本：

```html
<script
  src="https://your-vera-api.example.com/widget.js"
  data-workspace="default"
  data-position="bottom-right"
  data-lang="zh"
  async
></script>
```

挂件脚本加载后会拉取 `GET /api/v1/public/widget-config?workspace=<slug>` 获取当前店铺的品牌色、欢迎语和位置配置，在页面右下角/左下角渲染悬浮按钮，点击后以无边框 iframe 加载 `/embed?workspace=<slug>`。

### 编程式联动（商品详情页携带上下文唤起）

第三方商城可在“联系客服”按钮上调用挂件暴露的全局方法，直接带着订单号或商品卡片打开对话：

```js
window.VeraWidget?.open({
  buyerExternalId: 'buyer-alice',
  orderId: 'ORD-10086',
  prompt: '帮我查看这笔订单的退货条件',
})
```

### 坐席台内一键侧滑联调

登录坐席工作台后，点击页面右上角 **「访客端预览」** 即可在当前标签页右侧滑出 390px 移动端模拟窗，直接对着当前店铺发消息、上传破损图片、触发退款审批或转人工，与左侧坐席工作台实时同屏联调，无需来回切换浏览器标签。

## 2. 飞书 / 企微 / 微信客服 / 公众号 / 自定义 Webhook 渠道接入

在 **「设置 → 渠道与挂件」** 中新建渠道（`internal/channel` 统一支持 `feishu`、`wecom`、`wecom_kf`、`wechat_mp`、`webhook`），系统会自动生成专属入站回调地址与签名密钥：

```text
POST /api/v1/channels/{channel_id}/webhook
```

典型入站请求体（通用 Webhook 格式）：

```json
{
  "external_user_id": "u_2026001",
  "display_name": "林晓雨",
  "message": "我的订单 ORD-10086 什么时候能退款到账？"
}
```

Vera 2.0 渠道链路内置 4 项生产可靠性保障：
1. **入站去重与连发防抖**：按外部消息 ID 幂等去重；配置 `config.debounce_ms` 后可自动合并客户连发消息，并抢占取消在途旧 Run，合并生成一条完整回复。
2. **人工接管短路**：当会话处于人工坐席处理中时，渠道入站自动短路至人工队列（`routed_to_operator`），绝不触发 AI 抢答。
3. **PostgreSQL 持久化出站队列（Durable Outbox）**：所有出站回复落盘 `channel_outbox` 表，由后台 Worker 指数退避重试，避免 IM 接口临时超时导致消息丢失。
4. **死信可观测与一键重投**：超出最大重试次数的消息进入 `dead` 状态，可在坐席台 **`/desk/runtime`** 或调用 `POST /api/v1/desk/channels/outbox/{id}/retry` 一键重投。

## 3. A2A v1、ADK REST 与 `vera adk` CLI 接入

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

## 4. 外部电商系统接入（`CommerceProvider` + HMAC-SHA256）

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
