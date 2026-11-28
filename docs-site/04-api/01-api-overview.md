# REST / AG-UI SSE 与外部电商接入

## 核心接口分组

| 分组 | 路径前缀 | 说明 |
| --- | --- | --- |
| **健康与版本** | `GET /healthz` | 返回服务状态、DB/Redis 健康检查与编译版本号 |
| **认证与体验空间** | `POST /api/v1/auth/login`、`POST /api/v1/auth/sandbox`、`POST /api/v1/visitor/token` | 坐席登录、一键创建隔离体验空间、访客 Token 签发 |
| **访客流式对话** | `POST /api/v1/visitor/conversations/{id}/messages` | AG-UI 协议 SSE 流（含 `TEXT_MESSAGE_CONTENT`、`TOOL_CALL_*`、`CITATIONS`、`RICH_CARD`、`APPROVAL_REQUIRED`、`RUN_FINISHED` 含 `ttft_ms`） |
| **SSE 断线续传** | `GET /api/v1/visitor/conversations/{id}/stream/resume` | 基于 Redis Stream Buffer，凭 `X-Vera-Run-ID` 与 `Last-Event-ID` 补发断网期间遗漏帧 |
| **知识库管理** | `/api/v1/desk/knowledge`、`/upload`、`/search`、`/reindex` | 多格式上传、FAQ/文档 CRUD、混合检索测试、全量重建向量 |
| **评测与指标** | `/api/v1/desk/evals/*`、`/api/v1/desk/metrics` | 数据集管理、A/B 评测运行、TTFT/P95 指标与自动质检 |

## 外部电商微服务接入（`sample-commerce`）

Vera 通过可插拔的 `CommerceProvider` 接口对接外部订单系统，内置参考实现 `cmd/sample-commerce`（独立端口 `:8090`）：
- 所有跨服务写请求强制附带 **HMAC-SHA256 签名**（`COMMERCE_HMAC_SECRET`）与幂等键；
- 未配置 `COMMERCE_API_URL` 时自动回退至内置内存演示订单，确保零依赖本地启动。
