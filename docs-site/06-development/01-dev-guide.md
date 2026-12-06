# 本地开发、AST 架构守卫、sqlc 护栏与 CI 门禁

## 常用 Make 命令

| 命令 | 用途 |
| --- | --- |
| `make up` / `make down` | 启动 / 停止本地 PostgreSQL 17 + Redis 7 |
| `make sqlc` | 重新生成类型安全 Go 数据访问层（`internal/db/sqlc` 与 `examples/sample-commerce/sqlc`） |
| `make lint` | 运行 `golangci-lint` + `check-sqlc-guard.sh` + ESLint + i18n 双语校验 + `tsc` |
| `make test` | 运行 `go vet ./... && go test -race ./...`（含 `internal/arch` AST 架构与安全守卫） |
| `make eval` | 运行离线 26 场景（`E01`–`E26`）轨迹与 `pass^3` 一致性门禁 |
| `make bench` | 运行异步 SSE 流式 TTFT / TPOT / Goodput 并发压测 |
| `make seed-demo` | 幂等写入中英文演示体验数据包（仅空库生效） |
| `make import-datasets` | 从 HuggingFace / GitHub 重新生成 Bitext & `τ-bench` 评测集 |
| `make flywheel` | 运行多店模拟入站 → 质检 → 知识挖掘 → Eval Studio A/B 飞轮 |
| `make build` | 构建注入版本号的后端二进制（`bin/vera`、`bin/sample-commerce`）与双端前端静态产物（`dist-visitor`、`dist-desk`） |

### ADK-Go v2 CLI 与文档站本地构建

```bash
# 运行内置 ADK-Go v2 通用启动器（终端交互或 Web 调试面板）
GOTOOLCHAIN=auto go run ./cmd/vera adk --help
GOTOOLCHAIN=auto go run ./cmd/vera adk console
GOTOOLCHAIN=auto go run ./cmd/vera adk web api webui a2a appinfo

# 同步最新双语截图并构建 VitePress 文档站
cd docs-site && DOCS_BASE=/Vera/ pnpm build
```

## 工程质量与机械门禁

- **AST 架构边界与安全守卫（`internal/arch`）**：在 `make test` 与 CI 中通过 Go AST 解析器强制校验 5 类不变量：
  1. 禁止引入已退役的旧运行时依赖；
  2. 全局 OTel `TracerProvider` / `LoggerProvider` 仅允许通过 `adk/v2/telemetry` 注册；
  3. 客端支持核心包严禁引入 `os/exec`（固定 `pdftotext` 除外）或 `syscall`；
  4. 严格无环包分层（`redact`/`modelcatalog` 叶子层 → `adkruntime`/`channel`/`runtimefence`/`telemetry` 基础层 → `assistant` → `handlers` → `boot`）；
  5. v2 服务包零直接 `Exec`/`Query`/`QueryRow`/`SendBatch` 手写 SQL。
- **SQL 安全护栏与不可变迁移**：`scripts/check-sqlc-guard.sh` 禁止在业务 Service 手写 DML/SELECT SQL（仅 ParadeDB 特有算子例外并需 `// sqlc:ignore` 注释）；已发布迁移 `db/migrations/000001_`..`000015_` 严禁修改，新变更必须追加新的编号迁移对。
- **双语零遗漏门禁**：`web/scripts/check-i18n.mjs` 强制 `en.json` 与 `zh.json` 键名、插值变量 1:1 对齐，并锁死核心页面零硬编码中文回退。
- **端到端浏览器验证**：`cd web && pnpm test:e2e` 覆盖访客流式对话、坐席登录、`/desk/runtime` 控制面、知识库与评测中心主链路。
