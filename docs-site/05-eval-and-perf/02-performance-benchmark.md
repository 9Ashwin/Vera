# 流式 TTFT 观测与 SSE 并发压测

在流式对话 Agent 场景中，仅观测 HTTP 200 与总耗时无法反映真实用户体验。Vera 建立了完整的流式性能观测与压测体系：

## 1. 全链路 TTFT 埋点

- `internal/assistant/engine.go` 在发出首帧非空 `TEXT_MESSAGE_CONTENT` 时精确记录 `ttft_ms`；
- 随 `RUN_FINISHED` 事件下发给前端、持久化至 `agent_runs.ttft_ms`、上报至 Langfuse/OTLP 属性 `vera.ttft_ms`；
- 坐席端 **指标看板** 实时展示平均 TTFT 与 **P95 TTFT**。

## 2. 一键并发 SSE 流式压测（`make bench`）

运行零外部 Python 依赖的异步流式压测脚本 `scripts/bench-sse.py`：

```bash
python3 scripts/bench-sse.py --url http://127.0.0.1:8088 --concurrency 3 --requests 6 --sla-ms 15000
```

### 真实环境压测基线（并发 3 · 6 路流式请求 · BGE-M3 + Reranker + Redis 缓存）

| 指标 | 实测结果 | 说明 |
| --- | --- | --- |
| **Goodput（有效合规吞吐）** | **`6/6 (100.0%)`** | HTTP 200 + 完整 `RUN_FINISHED` + 非空回复且 `E2E <= 15s` |
| **Client TTFT（首字延迟）** | **P50 `3595ms` · P95 `5893ms`** | 对比 Server TTFT P50 `3579ms`，SSE 传输层额外开销仅 **`16ms`** |
| **Chunk TPOT（流式输出间隔）** | **均值 `25.6ms` · P95 `27.2ms`** | 约 40 chunks/s 流畅流式输出，无卡顿抖动 |
| **E2E 总耗时** | **P50 `5659ms` · P95 `7846ms`** | 含双阶段混合 RAG + 大模型推理 + 完整流式下发 |
| **Mid-Stream Client Abort** | **`PASS`** | 主动在首字后断开 TCP，服务端优雅释放协程且 `/healthz` 保持 200 |
