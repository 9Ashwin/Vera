# 本地开发、sqlc 护栏与 CI 门禁

## 常用 Make 命令

| 命令 | 用途 |
| --- | --- |
| `make up` / `make down` | 启动 / 停止本地 PostgreSQL 17 + Redis 7 |
| `make sqlc` | 重新生成类型安全 Go 数据访问层 |
| `make lint` | 运行 `golangci-lint` + `check-sqlc-guard.sh` + ESLint + i18n 双语校验 + `tsc` |
| `make test` | 运行 `go vet ./... && go test -race ./...` |
| `make eval` | 运行离线 22 场景轨迹与 `pass^3` 一致性门禁 |
| `make bench` | 运行异步 SSE 流式 TTFT / TPOT / Goodput 并发压测 |
| `make seed-demo` | 幂等写入中英文演示体验数据包（仅空库生效） |
| `make import-datasets` | 从 HuggingFace / GitHub 重新生成 Bitext & `τ-bench` 评测集 |
| `make flywheel` | 运行多店模拟入站 → 质检 → 知识挖掘 → Eval Studio A/B 飞轮 |
| `make build` | 构建注入版本号的后端二进制与双端前端静态产物 |

## 工程质量门禁

- **SQL 安全护栏**：`scripts/check-sqlc-guard.sh` 禁止在业务 Service 手写 DML/SELECT SQL（仅 ParadeDB 特有算子例外并需 `// sqlc:ignore` 注释）。
- **双语零遗漏门禁**：`web/scripts/check-i18n.mjs` 强制 `en.json` 与 `zh.json` 键名、插值变量 1:1 对齐，并锁死核心页面零硬编码中文回退。
- **端到端浏览器验证**：`cd web && pnpm test:e2e` 覆盖访客流式对话、坐席登录、知识库与评测中心主链路。
