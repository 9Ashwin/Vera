# 安全护栏、两级审批、原子幂等账本与企业 RBAC

面向真实订单与资金的客服系统，不能仅靠 Prompt 约束。Vera 将**输入防御、写操作审批、原子双键幂等账本、零代码沙箱与企业级 4 级 RBAC**全部下沉到 Go 代码与 PostgreSQL 约束层执行。

## 1. 两级审批与原子双键幂等状态机

```mermaid
stateDiagram-v2
    [*] --> ReadOrder: AI 调用 query_order 校验订单归属
    ReadOrder --> WriteIntercept: AI 发起 create_refund / create_return
    WriteIntercept --> VisitorConfirm: 金额 <= ¥500（生成 confirmation）
    WriteIntercept --> OperatorReview: 金额 > ¥500（生成 approval）

    VisitorConfirm --> AtomicClaim: 买家点击「确认申请」
    VisitorConfirm --> Rejected: 买家取消
    OperatorReview --> AtomicClaim: 坐席审核批准
    OperatorReview --> Rejected: 坐席驳回

    AtomicClaim --> LedgerPending: INSERT ... ON CONFLICT DO NOTHING 抢占成功
    AtomicClaim --> ReplayOrBlock: 唯一键冲突 -> 查询既有状态
    ReplayOrBlock --> Succeeded: 已成功 -> 直接返回缓存结果
    ReplayOrBlock --> Uncertain: pending / uncertain -> ErrUncertainExecution

    LedgerPending --> Succeeded: 外部电商返回成功（context.WithoutCancel 5s 独立回写）
    LedgerPending --> Failed: 明确业务失败（回写 failed）
    LedgerPending --> Uncertain: 上游超时 / 504 / 回写异常（严禁自动重试）
    Uncertain --> [*]: 转人工与财务对账
    Succeeded --> [*]: 幂等返回
```

### 核心安全不变量

1. **订单归属强制隔离**：所有只读与写工具从服务端校验后的 `TurnContext.BuyerExternalID` 读取当前买家身份，完全忽略模型传入的越权买家参数。
2. **两级审批硬拦截**：通过 `assistant.ToolMiddleware`（`sequencingAndApprovalMiddleware`）在工具真正执行前拦截，创建 `approvals` 记录并立即置 `call.Terminate = true` 停止本轮推理，由 `Engine.RunStream` 补发配对完整的确认尾注与 `APPROVAL_REQUIRED` 事件，杜绝模型虚报“已退款成功”。
3. **原子双键幂等账本（`tool_executions`）**：
   - 表级强制 `UNIQUE (workspace_id, idempotency_key)`，其中 `idempotency_key = <tool>:<order_id>:<sha256_prefix(conv_id|tool|order_id)>`。
   - 执行入口采用单条原子 SQL `ClaimToolExecution`（`INSERT ... ON CONFLICT (workspace_id, idempotency_key) DO NOTHING RETURNING ...`），彻底消除并发下的 Get-then-Insert 竞态重复打款。
   - **四态状态机与 `UncertainError`**：区分可重试失败（`failed`）与结果未知（`uncertain`，如上游超时/504）；凡处于 `pending` 或 `uncertain` 的同键请求一律返回 `ErrUncertainExecution`，严禁自动重试。
   - **独立超时回写防永久卡死**：外部调用返回后的状态回写使用 `context.WithoutCancel(ctx)` + 5 秒独立超时，避免客户端断连导致请求取消后记录永久滞留 `pending`；回写与审计错误统一通过 `slog.ErrorContext` 显式上报，绝不静默丢弃。
4. **首问转人工直通**：检测到显式人工诉求（如「转人工」「talk to a human」）或高风险政策例外，立即生成结构化交接包（`HandoffPackage`）并将控制权移交坐席，不把用户困在机器人循环中。
5. **零代码 / Shell 沙箱边界**：访客面向的 Agent Profile 仅允许勾选经过审计的声明式白名单工具，架构层面不引入任意脚本或 Shell 执行环境。

## 2. 企业级 4 级 RBAC 权限体系

Vera 在工作区维度实行 **4 级层级权限模型（`owner > admin > operator > viewer`）**，一个账号可归属多个店铺并在不同店铺拥有独立角色：

| 角色 | 权限等级 | 典型职责与可执行范围 | 严格边界 |
| --- | :---: | --- | --- |
| **`owner`（所有者）** | 40 | 最高治理权：管理所有成员（含 `admin`）、工作区 API Keys、新建店铺、全部配置 | 不可降级或停用工作区最后一位活跃 `owner` |
| **`admin`（管理员）** | 30 | 管理 `operator` / `viewer` 成员与邀请链接、维护知识库/SOP/Agent/渠道/模型策略、查看审计日志 | 不可操作 `owner`、不可管理工作区 API Keys |
| **`operator`（坐席）** | 20 | 接待会话、转人工接管、审批超限退款、工单流转、AI Copilot、知识挖掘采纳、运行评测 | 不可修改系统配置、不可管理团队成员、不可删改知识库 |
| **`viewer`（观察员）** | 10 | 只读查看会话、工单、指标大盘、质检报告、评测结果与知识库 | 所有写接口返回 `403 Forbidden` |

### 成员入驻与会话即时吊销

- **直接建号**：管理员在 **「设置 → 团队成员与邀请」** 直接输入邮箱与角色（留空密码自动生成 14 位强临时密码，同事首次登录后由顶部横幅引导立即改密）。
- **受控邀请链接（免 SMTP 依赖）**：管理员选择角色、最大使用次数与有效期，生成 `/desk/invite?token=...` 链接发给同事自助设密入驻，支持随时撤销。
- **离职/改密即时下线**：停用账号或重置密码时递增 `operators.token_version` 并撤销全部 `refresh_tokens`，鉴权中间件实时校验状态，旧 JWT 立刻失效，全部操作自动写入 `audit_logs`。
