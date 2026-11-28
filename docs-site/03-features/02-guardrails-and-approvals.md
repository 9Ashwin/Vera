# 安全护栏、两级审批与幂等账本

交易型客服的核心原则是：**绝不把资金执行权与安全红线交给概率模型**。Vera 采用纵深防御设计：

## 1. 四层安全防线

1. **前置确定性注入拦截**：在调用 LLM 之前拦截越狱、提示词套取与伪造管理员指令，约 `12ms` 返回中性商用拒答，零 Token 消耗、零内部术语泄露。
2. **结构化提示隔离**：知识库召回片段强制包裹在 `<retrieved_policy>` 标签内，防止文档或备注中的间接提示注入劫持系统指令。
3. **订单归属强校验（防 IDOR）**：`query_order` / `create_refund` / `create_return` 均强制绑定会话层已认证的 `buyer_external_id`，严格拒绝代查、代退他人订单。
4. **工具白名单与零沙箱边界**：每个 `AgentProfile` 在运行时按 `allowed_tools` 过滤工具集（例如 `pre-sales-advisor` 物理移除退款/退货写工具），客户侧彻底禁止代码/Shell 执行。

## 2. 两级资金审批与双键幂等账本

```mermaid
flowchart LR
    Call["AI 调用 create_refund / create_return"] --> Verify["中间件前置校验<br/>订单归属 + 状态 + 金额"]
    Verify -->|"金额 ≤ ¥500"| Confirm["挂起访客确认卡片<br/>(KindConfirmation)"]
    Verify -->|"金额 > ¥500"| Approve["路由人工坐席审批<br/>(KindApproval)"]
    Confirm --> Term["fctx.Terminate = true<br/>输出结构化核验说明"]
    Approve --> Term
    Confirm -->|"访客点击确认"| Ledger["双键幂等账本执行<br/>(workspace_id + idempotency_key)"]
    Approve -->|"坐席点击批准"| Ledger
```

- 无论模型如何循环或重试，写资金工具在确认/批准前**永远不会产生真实副作用**；
- 终止循环后，引擎自动补发带真实订单号、商品名、金额与政策分支的结构化确认块，避免访客看到空消息或占位句。
