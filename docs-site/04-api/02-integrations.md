# 挂件嵌入、多渠道与外部电商系统接入

Vera 的架构目标是不绑定任何特定商城或 IM 平台：访客入口、消息渠道与交易系统全部通过标准化 HTTP 协议解耦接入。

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

## 2. 飞书 / 企微 / 自定义 Webhook 渠道接入

在 **「设置 → 渠道与挂件」** 中新建渠道（支持 `feishu`、`wecom`、`wechat_mp`、`webhook`），系统会自动生成专属入站回调地址与签名密钥：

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

渠道处理器会自动完成访客身份映射、会话路由、AI 回答或转人工分流，并在渠道列表实时记录最近一次入站时间。你也可以在设置页直接点击「模拟入站消息」完成端到端联调。

## 3. 外部电商系统接入（`CommerceProvider` + HMAC-SHA256）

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
