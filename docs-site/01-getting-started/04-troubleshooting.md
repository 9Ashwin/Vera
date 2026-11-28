# 常见问题与排障指南（FAQ）

本页汇总本地开发、测试运行、文档入库、模型配置与公网部署中最常见的问题及直接排查方法。

## 1. 本地没有启动 Docker，运行 `go test ./...` 会失败吗？

不会。Vera 已将测试清晰拆分为两层：

- **纯离线单元测试**（零 DB / 零 Redis 依赖）：`internal/ledger`、`internal/auth`、`internal/handoff`、`internal/assistant`、`internal/knowledge`、`internal/evalstudio`、`internal/i18n`、`internal/realtime` 会直接执行并通过。
- **全栈集成测试**（`internal/boot`、`eval`）：启动前会自动探测本地 PostgreSQL 与 Redis 端口；若未启动 Docker，本地环境会以 `SKIP` 跳过并打印提示，不会误报红；而在 CI 环境（`CI=true`）中则会强制失败，确保回归不会被静默跳过。

如需运行完整集成测试与 `pass^3` 轨迹门禁：

```bash
make up
make test
```

## 2. 上传中文 PDF 出现乱码或检索不到内容怎么办？

很多浏览器导出的中文 PDF 采用 `Identity-H` 复合字体映射，纯 Go PDF 解析库难以完整还原中文字符。

Vera 的文档解析器（`internal/knowledge/parser.go`）采用**双引擎策略**：
1. 优先调用系统的 `pdftotext`（来自 Poppler）提取中文与中英混排正文；
2. 未安装 `pdftotext` 时回退到纯 Go 解析器，并通过乱码质量门禁拦截异常输出。

安装 Poppler 后重启后端即可生效：

```bash
# macOS
brew install poppler

# Ubuntu / Debian
sudo apt-get update && sudo apt-get install -y poppler-utils
```

仓库内自带中英双语样例 PDF `examples/knowledge/vera-aftersales-guide.pdf`，可直接上传到知识库验证解析与检索效果。

## 3. 配置了新的向量模型后，旧文档为什么没有向量召回？

旧文档在入库时若未启用 `LLM_EMBEDDING_MODEL`，其 `knowledge_chunks.embedding` 列为空，检索会自动回退到 ParadeDB BM25 全文检索。

切换或新开启向量模型后，有两种方式回填向量：
- 在坐席台进入 **「知识库」** 点击 **重建向量索引**；
- 或以 `admin` / `owner` 身份调用接口：

```bash
curl -X POST http://127.0.0.1:8088/api/v1/desk/knowledge/reindex \
  -H "Authorization: Bearer <YOUR_JWT>"
```

## 4. 部署到公网后，流式回复卡住很久才整段蹦出来？

通常是前置反向代理（Nginx / Caddy / 云负载均衡）开启了响应缓冲，把 SSE 数据帧攒满缓冲区才转发给浏览器。

排查清单：
1. 确认 Nginx 对应 `/api/` 路由配置了 `proxy_buffering off;` 和 `proxy_cache off;`；
2. 确认上游超时 `proxy_read_timeout` 至少为 `180s`～`300s`；
3. 检查浏览器 DevTools 的 Network 面板，流式接口 `/api/v1/visitor/conversations/{id}/messages` 的响应头应包含 `Content-Type: text/event-stream`。

## 5. 不配置 Langfuse 和向量模型会影响部署吗？

完全不影响：
- **Langfuse / OTLP**：`LANGFUSE_BASE_URL` 与 `OTEL_EXPORTER_OTLP_ENDPOINT` 默认为空，系统自动运行在本地无外部上报模式，不产生任何外网请求或报错。
- **向量模型与 Reranker**：`LLM_EMBEDDING_MODEL` 与 `LLM_RERANK_MODEL` 默认为空，系统自动使用 PostgreSQL 17 ParadeDB 中文 Jieba BM25 全文检索，依然支持引用溯源与未命中拒识护栏。

## 6. 同事离职或密码泄露后如何立刻踢下线？

Vera 在 `operators` 表内置了 `token_version` 会话版本号机制：
- 在 **「设置 → 团队成员与邀请」** 中对目标同事点击 **停用账号** 或 **重置临时密码**；
- 后端会自动递增 `token_version` 并撤销该用户全部 `refresh_tokens`，其手中尚未过期的 Access JWT 在下一次请求时即刻返回 `401 session_revoked`，无需等待 30 分钟自然过期。

## 7. 为什么设置页里某条测试工具组调用报 `connection refused`？

如果某条工具组指向 `http://127.0.0.1:<随机高位端口>`，说明那是早期本地测试遗留的临时模拟地址。直接在该条工具组右侧点击删除，或将其修改为你真实启动的业务服务地址（如参考电商服务 `http://127.0.0.1:8090` 的 `GET /healthz`）即可在线调试通过。
