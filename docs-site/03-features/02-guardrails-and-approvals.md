# 安全护栏、外置策略执行与企业 RBAC

面向真实订单与资金的交易型智能体，绝不能依赖 Prompt 约束模型“自觉守规矩”。Vera 遵循 **[Decoupled Policy Enforcement（外置策略执行）](https://www.openpolicyagent.org/docs)** 与 **[Capability-Based Isolation](https://arxiv.org/abs/2503.18813)** 原则，从根本上防范大模型的 **Confused Deputy（错位代理）** 风险：将**工具返回聚光隔离（[Spotlighting](https://arxiv.org/abs/2403.14720)）、两级人工协同挂起门禁、带恢复点语义的原子幂等账本（[Idempotency Keys](https://brandur.org/idempotency-keys)）、PostgreSQL 单调围栏令牌（[Fencing Token](https://martin.kleppmann.com/2016/02/08/how-to-do-distributed-locking.html)）、全渠道事务发件箱（[Transactional Outbox](https://microservices.io/patterns/data/transactional-outbox.html)）、集中式密钥脱敏与 Go AST 架构适应度函数（[Architectural Fitness Functions](https://www.thoughtworks.com/en-us/radar/techniques/architectural-fitness-function)）**全部下沉到模型外部的确定性代码与数据库约束层执行。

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
2. **ADK `GuardrailPlugin` 两级审批与运行期护栏**：通过 `internal/adkruntime.NewGuardrailPlugin` 在模型与工具回调层拦截 Prompt Injection、去重只读查询、截断并脱敏工具输出；启用**工具返回 Hex 隔离包裹（Spotlighting）**、间接注入检测与金额上限检查；出站执行确定性合规链：**未核实退款完成断言实时拦截与自动转人工 → 客户敏感联系方式脱敏 → 敏感词规则（`block` / `mask` / `review`）**；迭代上限耗尽时主动输出提示并转人工；发起资金写操作前创建带 SLA 超时（`expires_at` + 后台巡检自动过期）的 `approvals` 记录并分离决策与执行状态（`execution_status`，支持仅对 `approved + failed` 人工点击「重试执行」）。
3. **原子双键幂等账本（`tool_executions`）**：
   - 表级强制 `UNIQUE (workspace_id, idempotency_key)`，其中 `idempotency_key = <tool>:<order_id>:<sha256_prefix(conv_id|tool|order_id)>`。
   - 执行入口采用单条原子 SQL `ClaimToolExecution`（`INSERT ... ON CONFLICT (workspace_id, idempotency_key) DO NOTHING RETURNING ...`），彻底消除并发下的 Get-then-Insert 竞态重复打款。
   - **四态状态机与 `UncertainError`**：区分可重试失败（`failed`）与结果未知（`uncertain`，如上游超时/504）；凡处于 `pending` 或 `uncertain` 的同键请求一律返回 `ErrUncertainExecution`，严禁自动重试。
   - **独立超时回写防永久卡死**：外部调用返回后的状态回写使用 `context.WithoutCancel(ctx)` + 5 秒独立超时，避免客户端断连导致请求取消后记录永久滞留 `pending`；回写与审计错误统一通过 `slog.ErrorContext` 显式上报，绝不静默丢弃。
4. **首问转人工直通**：检测到显式人工诉求（如「转人工」「talk to a human」）或高风险政策例外，立即生成结构化交接包（`HandoffPackage`）并将控制权移交坐席，不把用户困在机器人循环中。
5. **零代码 / Shell 沙箱边界（AST 强制）**：访客面向的 Agent Profile 仅允许勾选经过审计的声明式白名单工具，`internal/arch` AST 测试 mechanically 禁止任何客端支持包引入 `os/exec`（固定 `pdftotext` 除外）或 `syscall`。

## 2. Vera 2.0 运行期一致性与防泄露防线

- **PostgreSQL 持久化围栏（`internal/runtimefence`）**：每次 AI 推理在启动前获取与会话绑定的持久化代际围栏令牌；当访客连发新消息抢占旧 Run、坐席接管会话（写入 tombstone）、执行无损上下文重置（`clear-context`）或删除会话时，旧 Run 的任何迟到回复与状态落库都会在围栏校验处被确定性拒绝，彻底杜绝过期回复回写。
- **集中式运行期凭据脱敏（`internal/redact`）**：在服务启动时集中注册全部敏感凭据（LLM API Key、JWT/Visitor Secret、Commerce HMAC Secret、Langfuse 密钥及渠道凭据），经自定义 `slog.Handler` 与 ADK 工具输出拦截器统一替换为脱敏占位符，防止凭据外泄到日志或对话上下文。
- **可靠全渠道出站队列（`internal/channel/outbox.go`）**：外部 IM（飞书、企微、微信客服、公众号、Webhook）回复先落 PostgreSQL `channel_outbox` 再异步投递，内置指数退避重试与死信队列隔离，可通过 `/desk/runtime` 或 `POST /api/v1/desk/channels/outbox/{id}/retry` 一键重投，避免网络抖动导致的静默丢消息。

## 3. 企业级 4 级 RBAC 权限体系

Vera 在工作区维度实行 **4 级层级权限模型（`owner > admin > operator > viewer`）**，一个账号可归属多个店铺并在不同店铺拥有独立角色：

| 角色 | 权限等级 | 典型职责与可执行范围 | 严格边界 |
| --- | :---: | --- | --- |
| **`owner`（所有者）** | 40 | 最高治理权：管理所有成员（含 `admin`）、工作区 API Keys、新建店铺、全部配置 | 不可降级或停用工作区最后一位活跃 `owner` |
| **`admin`（管理员）** | 30 | 管理 `operator` / `viewer` 成员与邀请链接、维护知识库/SOP/Agent/渠道/模型策略、查看审计日志 | 不可操作 `owner`、不可管理工作区 API Keys |
| **`operator`（坐席）** | 20 | 接待会话、转人工接管、审批超限退款、工单流转、AI Copilot、知识挖掘采纳、运行评测、重试渠道出站死信 | 不可修改系统配置、不可管理团队成员、不可删改知识库 |
| **`viewer`（观察员）** | 10 | 只读查看会话、工单、指标大盘、模型目录与渠道出站队列、质检报告、评测结果与知识库 | 所有写接口返回 `403 Forbidden` |

### 成员入驻与会话即时吊销

- **直接建号**：管理员在 **「设置 → 团队成员与邀请」** 直接输入邮箱与角色（留空密码自动生成 14 位强临时密码，同事首次登录后由顶部横幅引导立即改密）。
- **受控邀请链接（免 SMTP 依赖）**：管理员选择角色、最大使用次数与有效期，生成 `/desk/invite?token=...` 链接发给同事自助设密入驻，支持随时撤销。
- **离职/改密即时下线**：停用账号或重置密码时递增 `operators.token_version` 并撤销全部 `refresh_tokens`，鉴权中间件实时校验状态，旧 JWT 立刻失效，全部操作自动写入 `audit_logs`。

### 资金与边界已知待加固项

- **防拆分聚合速率熔断（Velocity Limit）**：目前门禁按**单笔金额**（`≤ ¥500` vs `> ¥500`）切分审批级别，生产多店铺放量前应补充按店铺/买家的滑动窗口累计退款金额与频次上限，避免拆分多笔小额请求绕过审批。
- **`uncertain` 自动对账闭环**：双键账本对超时请求严格执行 `ErrUncertainExecution` 禁自动重试；建议接入上游结算单据定时反查对账 Worker，自动将超期未决状态收口或告警升级（更多跨存储 PII 与灰度边界见 [总体架构 · 已知工程边界](/02-architecture/01-overview#已知工程边界与生产加固清单-known-boundaries)）。
