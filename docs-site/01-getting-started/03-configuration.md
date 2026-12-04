# 配置详解与公网部署指南

Vera 通过 `.env` 文件和环境变量完成全部运行时配置，且对所有外部 AI 与观测服务采用**默认关闭、按需启用**的渐进式设计：不配置任何第三方 Key 即可完成本地启动、界面浏览与离线测试。所有配置的密钥会在启动阶段自动注册到 `internal/redact`，防止凭据泄露至 `slog` 日志或工具输出。

## 1. 零依赖与渐进式能力矩阵

| 配置档位 | 需要配置的 Key | 可用能力 |
| --- | --- | --- |
| **零 Key 演示模式** | 无需任何 Key | 完整 Light/Dark 双端 UI、`/desk/runtime` 控制台、知识库上传与 ParadeDB 中文 BM25 检索、结构化 FAQ、工单/审批/团队 RBAC/审计日志、离线测试 |
| **标准对话模式** | `LLM_PROVIDER` + `LLM_API_KEY` + `LLM_PRIMARY_MODEL`（OpenAI 兼容可配 `LLM_BASE_URL`） | ADK-Go v2 全链路流式对话、工具调用、两级审批、Copilot 草拟、Auto-QA 与 Eval Studio |
| **混合检索增强模式** | 额外配置 `LLM_EMBEDDING_MODEL`（可选 `LLM_RERANK_MODEL`） | 启用 `pgvector` 向量语义召回 + BM25 RRF 融合 + Cross-Encoder 精排（Redis 缓存嵌入结果） |
| **可观测性联动模式** | 额外配置 `LANGFUSE_*` 或 `OTEL_EXPORTER_OTLP_ENDPOINT` | 经单一全局 `adk/v2/telemetry` Provider 自动上报 OpenTelemetry GenAI Trace、Log 与 Langfuse Dataset Run |

## 2. 完整环境变量参考

### 核心服务与数据库

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `APP_ADDR` | `:8088` | Go API 监听地址 |
| `APP_ENV` | `development` | 运行环境标识（`development` / `production`） |
| `AUTO_MIGRATE` | `true` | 启动时自动执行幂等 SQL 迁移（含 `000015_adk_runtime_and_channel_outbox`） |
| `SEED_DEMO_DATA` | `false` | 仅在全新空库上幂等写入中英双语演示对话、工单、审批与评测集 |
| `VISITOR_APP_URL` | `http://127.0.0.1:5173` | 坐席端“访客端预览”跳转或内嵌使用的访客端地址 |
| `DB_HOST` / `DB_PORT` | `127.0.0.1` / `5433` | PostgreSQL 17（ParadeDB + `pgvector`）地址 |
| `DB_USER` / `DB_PASSWORD` / `DB_NAME` | `vera` / `vera` / `vera` | 数据库凭据与库名 |
| `REDIS_ADDR` / `REDIS_PASSWORD` | `127.0.0.1:6380` / 空 | Redis 7 地址（用于分布式锁、在途运行抢占、SSE 断线续传、Embedding 缓存与限流） |

### 认证、初始化管理员与登录安全

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `JWT_SECRET` | 开发占位串 | **公网部署必填**：32 字节以上随机密钥，用于签发坐席 Access JWT |
| `VISITOR_TOKEN_SECRET` | 开发占位串 | **公网部署必填**：32 字节以上独立密钥，用于签发访客 Embed Token |
| `BOOTSTRAP_ADMIN_EMAIL` | `admin@vera.local` | 首次启动自动创建的默认工作区 `owner`（所有者）邮箱 |
| `BOOTSTRAP_ADMIN_PASSWORD` | `vera-admin-123` | **公网部署必填**：初始所有者密码，上线后可在「设置 → 安全与审计」修改 |
| `ENABLE_DEMO_QUICK_LOGIN` | `false` | 登录页是否展示快捷演示按钮；公网部署务必保持 `false` |

### 独立体验空间与访客防刷治理

面向公网部署给朋友或团队试用时，Vera 提供多层内置防刷与账单保护：

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `SANDBOX_ENABLED` | `true` | 是否允许通过登录页创建临时隔离体验空间 |
| `SANDBOX_INVITE_CODE` | 空（免口令） | **推荐公网配置**：设置后必须填写体验口令（或访问 `/desk/login?invite=<口令>`）才可创建体验空间 |
| `SANDBOX_TTL_HOURS` | `24` | 体验空间有效期（小时）；到期后后台定时任务自动级联清理全部数据 |
| `SANDBOX_MAX_ACTIVE` | `50` | 全局同时存活的体验空间上限，达到上限返回 `429` |
| `SANDBOX_MAX_AI_TURNS` | `30` | 单个体验空间的 AI 对话轮次上限，防止恶意刷空 LLM 额度（同时限制单次批量评测不超过 10 题） |
| `SANDBOX_RATE_LIMIT_HOUR` / `SANDBOX_RATE_LIMIT_DAY` | `3` / `8` | 单个 IP 每小时/每天最多创建体验空间的次数 |
| `VISITOR_MSG_RATE_LIMIT_MIN` / `VISITOR_MSG_RATE_LIMIT_DAY` | `30` / `200` | 访客端单 IP 每分钟/每天发消息限流（设 `0` 可关闭） |
| `VISITOR_UPLOAD_RATE_LIMIT_HOUR` | `20` | 访客端单 IP 每小时上传图片凭证限流 |

### ADK 模型路由、混合检索与外部服务

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `LLM_PROVIDER` | `openai_completions` | ADK 原生模型连接器类型：支持 `openai_completions`、`openai_responses`、`anthropic`、`gemini` |
| `LLM_BASE_URL` / `LLM_API_KEY` | OpenAI 默认 / 空 | 主对话模型接口地址与密钥（兼容 OpenAI / DashScope / DeepSeek / Ollama / vLLM / Anthropic / Gemini 等） |
| `LLM_PRIMARY_MODEL` / `LLM_FAST_MODEL` / `LLM_FALLBACK_MODEL` | `gpt-4o-mini` / 同主模型 / 空 | `ResilientRouter` 主模型、快速模型与熔断降级备用模型（SDK 重试显式置 0，由路由器即时切换） |
| `LLM_VISION_MODEL` | 继承主模型 | 多模态破损/面单图片视觉核验模型 |
| `LLM_EMBED_BASE_URL` / `LLM_EMBED_API_KEY` / `LLM_EMBEDDING_MODEL` | 继承主模型 / 空 | 独立向量模型（默认空，即关闭向量检索仅用 BM25）；推荐使用 `BAAI/bge-m3` |
| `LLM_RERANK_BASE_URL` / `LLM_RERANK_API_KEY` / `LLM_RERANK_MODEL` | 继承向量模型 / 空 | 二阶段 Cross-Encoder 重排模型（默认空）；推荐使用 `BAAI/bge-reranker-v2-m3` |
| `COMMERCE_API_URL` / `COMMERCE_HMAC_SECRET` | 空 / 开发密钥 | 外部电商微服务地址与 HMAC-SHA256 签名密钥；留空自动使用内置内存演示订单 |
| `OTEL_SERVICE_NAME` / `OTEL_EXPORTER_OTLP_ENDPOINT` / `OTEL_EXPORTER_OTLP_HEADERS` | `vera` / 空 / 空 | 单一全局 `adk/v2/telemetry` OTLP 导出配置 |
| `LANGFUSE_BASE_URL` / `LANGFUSE_PUBLIC_KEY` / `LANGFUSE_SECRET_KEY` | 空 | 全部留空时默认关闭外部上报，仅记录本地追踪与指标 |

> **自动密钥脱敏（`internal/redact`）**：`LLM_API_KEY`、`JWT_SECRET`、`VISITOR_TOKEN_SECRET`、`COMMERCE_HMAC_SECRET`、`LANGFUSE_SECRET_KEY` 及各渠道密钥在运行期都会由脱敏注册表自动遮盖，不会以明文落入结构化日志或 ADK 工具响应。

## 3. 生产与公网部署清单

1. **安装中文 PDF 解析依赖**：宿主机或容器镜像安装 `poppler-utils`（提供 `pdftotext`），确保含中文字体编码（`Identity-H`）的 PDF 能高保真提取正文；未安装时会自动降级到纯 Go 解析器。
2. **替换全部默认密钥与口令**：修改 `JWT_SECRET`、`VISITOR_TOKEN_SECRET`、`BOOTSTRAP_ADMIN_PASSWORD`、`COMMERCE_HMAC_SECRET`，并设置 `ENABLE_DEMO_QUICK_LOGIN=false`。
3. **给朋友体验时开启体验口令**：设置 `SANDBOX_INVITE_CODE=your-code`，将 `https://your-domain/desk/login?invite=your-code` 发给朋友即可免输口令一键体验，同时彻底挡住公网爬虫。
4. **Nginx 反向代理 SSE 关键配置**：由于 Vera 对话与实时状态同步使用 SSE（Server-Sent Events），反向代理务必关闭缓冲：

```nginx
location /api/ {
    proxy_pass http://127.0.0.1:8088;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header Connection '';
    proxy_buffering off;
    proxy_cache off;
    chunked_transfer_encoding on;
    proxy_read_timeout 300s;
}
```
