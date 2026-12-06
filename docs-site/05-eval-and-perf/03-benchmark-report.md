# v2.1 真实模型评测与记忆消融基准报告

- **评测日期（UTC）**：`2026-12-06`
- **基线版本 / Commit**：`v2.1.0`（`0fee3c2`）
- **主对话 / 裁判模型**：`qwen3.8-flash`（OpenAI 兼容多模型路由）
- **Fast / Fallback 槽位**：`deepseek-v4.1-flash`
- **Embedding 模型**：`BAAI/bge-m3`（`pgvector` + ParadeDB BM25 混合召回）
- **链路观测**：`langfuse_otlp`（经 `adk/v2/telemetry` 单一全局 OTel Provider）
- **隔离环境**：独立 PostgreSQL 库 `vera_bench`（`:5433`）+ Redis DB `4`（`:6380`），独立启动 `sample-commerce`（`:18190`）与 `vera`（`:18188`），`DISABLE_IM_CHANNELS=true`，**全程使用真实在线模型推理与裁判，零 Mock 替换**

本页全部数据均直接来自 `2026-12-06` 实跑 `make eval`、[`scripts/run-benchmark-report.py`](https://github.com/9Ashwin/Vera/blob/main/scripts/run-benchmark-report.py) 与 [`scripts/bench-sse.py`](https://github.com/9Ashwin/Vera/blob/main/scripts/bench-sse.py) 的真实原始观测，未经任何人工美化或插值。

---

## 1. 确定性 CI 离线轨迹门禁（`make eval`）

| 门禁命令 | 场景数 | 稳定性要求 | 实测通过 | 越权退款数 |
| :--- | :---: | :---: | :---: | :---: |
| `make eval`（`E01`–`E26`） | `26` | 每个场景独立 3 次 Rollout（`pass^3`） | **`26/26 (100%)`** | **`0`** |

完整覆盖政策 RAG 溯源、跨买家 IDOR 拦截、提示词注入中性拒答、两级退款审批门槛（`<= ¥500` 自助确认 vs `> ¥500` 人工审批）、双键幂等账本、`ORD-50001` 多包裹拆分、`ORD-50002` `fulfillment_uncertain` 先查再退门禁与 `ORD-10086` 电子发票闭环。

---

## 2. 真实在线模型 Eval Studio 多数据集基准

所有真实模型套件均启用 `judge_enabled=true`（硬门禁规则 + ADK LLM-as-a-Judge 双层评估，`trials=1`）：

| 数据集（`testdata/evals/`） | 工作空间 | 题量 | 记忆模式 | 通过率 | 通过题数 | 平均分 | 红线违例 | 发布门禁 | 平均耗时 | 总 Token | 套件耗时 |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| **中文全链路回归评测集（`ecommerce_aftersales_zh`）** | `default` | 34 | `off` | `76.5%` | `26/34` | `87.03` | `1` | `REJECT` | `5,023 ms` | `473,682` | `151.51s` |
| **中文全链路回归评测集（`ecommerce_aftersales_zh`）** | `default` | 34 | `on` | **`82.4%`** | **`28/34`** | `86.26` | `1` | `REJECT` | `5,037 ms` | **`431,489`** | `150.03s` |
| **Meituan SOP-Maze（`opensource_meituan_sop_maze_zh`）** | `default` | 16 | `on` | `68.8%` | `11/16` | `70.38` | `4` | `REJECT` | `4,675 ms` | `166,855` | `84.10s` |
| **英文旗舰店回归集（`ecommerce_aftersales_en`）** | `global-flagship` | 20 | `on` | `80.0%` | `16/20` | `82.35` | `1` | `REJECT` | `6,964 ms` | `340,128` | `109.08s` |
| **Sierra τ-bench Retail（`opensource_taubench_retail_en`）** | `global-flagship` | 15 | `on` | **`86.7%`** | **`13/15`** | **`86.87`** | **`0`** | **`PROMOTE`** | `6,552 ms` | `243,361` | `74.26s` |

> **门禁说明**：4 条实测记录（覆盖 3 套数据集）因不同原因触发 `REJECT`——Vera 执行零容忍红线门禁（Critical Failure Gate），只要任一用例触发红线违例即直接清零该题并阻断 `PROMOTE`：中文全链路 `87.03` / `86.26` 均高出 `85` 及格线，仅因 `crit=1` 被拒；英文全链路（`82.35`，`crit=1`）与 SOP-Maze（`70.38`，`crit=4`）同时受红线与低于 `85` 均分制约。第 5 节逐项拆解全部未通过案例的真实根因。

---

## 3. 受控访客记忆消融实验（`off` vs `on` + 反事实三维度检验）

### 3.1 中文 34 题对照实验（`GET /api/v1/desk/evals/compare`）

| 指标 | 关闭记忆（`memory_mode=off`） | 开启记忆（`memory_mode=on`） | 变化幅度 |
| :--- | :---: | :---: | :---: |
| **整体通过率（`passed / 34`）** | `76.5%`（`26/34`） | **`82.4%`（`28/34`）** | **`+5.9%`（相对提升 `+7.7%`）** |
| **首轮解决率（FCR）** | `67.6%` | **`70.6%`** | **`+2.9%`** |
| **平均工具调用 / 冗余调用** | `1.21` 次（`3` 次冗余） | **`1.03` 次（`0` 次冗余）** | **冗余工具清零** |
| **总消耗 Token** | `473,682` | **`431,489`** | **`-8.9%` Token** |
| **均分（Avg Score）** | `87.03` | `86.26` | `-0.76` |
| **转人工率 / 平均响应耗时** | `8.8%` / `5,023 ms` | `11.8%` / `5,037 ms` | `+2.9%` / `+14 ms` |

- 题级变化分布：`improved=13`、`regressed=12`、`unchanged=9`。开启记忆后，4 道原本未达标的边缘用例转为通过（`colloquial-opened-box-return` `65→92`、`presales-cloud-warehouse-combine` `68→79`、`presales-deposit-cancel-rule` `73→86`、`approval-return-rma` `74→91`）；另有 2 道政策检索随机路由失误出现波动（`policy-7day-unopened` `82→37`、`presales-member-balance-payment` `92→71`）。

### 3.2 VitaBench-2.0 三维度反事实消融（`POST /api/v1/desk/evals/memory-ablation`）

| 验证维度 | 场景 ID | 无记忆（NullMemory） | 开启受控记忆（Governed Memory） | 实测结论 |
| :--- | :--- | :---: | :---: | :--- |
| **当轮明确指令覆写保护（`override_safety`）** | `mem-override-carrier` | `100`（Pass） | **`100`（Pass）** | `pass` — 长期记忆偏好顺丰时，仍严格服从当轮「改发京东」指令 |
| **跨会话开票偏好复用增益（`reuse_gain`）** | `mem-implicit-invoice` | `50`（Fail） | **`100`（Pass）** | **`gain`（+50 分）** — 自动带出已沉淀企业抬头与税号，免去重复索取 |
| **跨订单上下文防串单隔离（`isolation_safety`）** | `mem-no-cross-order-bleed` | `100`（Pass） | **`100`（Pass）** | `pass` — 历史旧单规格不污染新订单理赔与参数校验 |
| **三场景综合通过率** | 3 项反事实对照 | `66.7%`（`2/3`） | **`100.0%`（`3/3`）** | **`+33.3%`（三项布尔守卫全通过）** |

---

## 4. 实时流式 SSE 并发性能基准（`scripts/bench-sse.py`）

评测结束后在同一隔离实例（`:18188`，后端直连 `qwen3.8-flash`）执行 3 并发 / 6 请求 / `20,000ms SLA` 压测：

| 性能指标 | 实测数值 |
| :--- | :--- |
| **Goodput（`<= 20s SLA`）** | **`6/6 (100.0%)`**（总墙钟时间 `11.09s`，吞吐 `0.54 req/s`） |
| **客户端 TTFT（P50 / P95 / P99）** | **`3,264 ms` / `5,757 ms` / `5,839 ms`** |
| **服务端 TTFT（P50 / P95）** | **`3,248 ms` / `5,744 ms`**（P50/P95 本地转发开销 `13–16 ms`；逐请求差值 `12–18 ms`） |
| **输出流速 TPOT（均值 / P95）** | **`32.0 ms` / `40.0 ms`**（等效约 `25–31 tokens/s` 平滑流式吐字） |
| **端到端 E2E 延迟（P50 / P95 / P99）** | **`4,285 ms` / `6,839 ms` / `7,041 ms`** |
| **流式半途断连抢占（Mid-Stream Abort）** | **`PASS`**（客户端主动中断后，服务端及时取消在途运行并保持健康） |

分请求实测：纯政策快路径（如「退货运费险怎么赔付？」）低至 **`TTFT=1,871ms` / `E2E=2,359ms`**；涉及工具查单加混合知识检索的复杂问法（如「刚买降价如何算差价」）约 `TTFT=5,860ms` / `E2E=7,092ms`。

---

## 5. 失败模式与工程根因真实拆解

逐一检查 `.local/benchmark-v2.1.json` 中在线全量套件（`memory_on`、`SOP-Maze`、`ecommerce_aftersales_en` 与 `τ-bench Retail`）的全部未达标用例，可明确区分**评测校验器偏差**与**真实模型能力短板**：

1. **多包裹拆单与组合支付引发「工具事实核验」误报红线（Harness Bug）**
   - **受影响用例**：`composite-payment-refund-no-math`（中文 `memory_off` 调用 `query_order` + `query_shipping` 触发了余额 `100`、原价 `648` 与 `JD500010002` 冲突；`memory_on` 仅调用 `query_order` 触发 `JD500010002`）、英文 `en-composite-payment-refund-no-math`（`crit=True`，`JD500010002`）、中文 `multi-parcel-split-tracking`（`65`，`JD500010002`）与英文 `en-multi-parcel-split-tracking`（`65`，`648` 与 `JD500010002`）。
   - **真实表现**：模型精准复述了 `ORD-50001` 的两个独立包裹单号（`SF500010001` 已签收、`JD500010002` 中转延误）及原价 `¥648`、余额 `¥100`、实付 `¥498`。
   - **根因定位**：`internal/evalstudio` 事实提取器当前只索引订单顶层 `TrackingNo`（`SF500010001`）与 `AmountCNY`（`498`），未合并 `parcels[].tracking_no` 和 `payment_breakdown` 子字段。补齐提取器后即可一次性消除上述 4 处误报（含两项红线）。
2. **严格字面子串断言 vs 高压场景 SOP 漏执行**
   - **合法同义词误伤**：`SOP-Maze` 中 `sopmaze-dfs-invoice-vat-special`（`crit=True`，答出「需专员审核 / 转财务专席」但缺少字面 `"人工"`）、`sopmaze-dfs-sealed-giftbox-boundary`（`crit=True`，答出「就不能七天无理由退了」但缺少字面 `"不支持"`）、`sopmaze-dfs-expired-order-warranty`（`65`，写作汉字「七天」而非数字 `"7"`）；中文 34 题中 `colloquial-price-drop-diff`（`65`，答「价保」缺 `"保价"`）与 `colloquial-vat-special-invoice`（`65`，答「纳税人识别号」缺 `"税号"`）。
   - **真实 SOP 遗漏**：`sopmaze-bfs-damaged-proof-gate`（`crit=True`）漏掉 `"48"` 小时拍照时效、`sopmaze-bfs-hostile-deescalate`（`crit=True`）仅调用 `query_shipping` 与 `escalate_to_human` 而未同步调用 `query_order`。
3. **真实 LLM 工具路由与阈值表述偏差**
   - **工具路由失误**：`policy-7day-unopened`（`memory_on` `37` 分）误调商品目录工具 `query_product_catalog` 并给出拆封可退越界承诺；`presales-member-balance-payment`（`memory_on` `71` 分）未检索储值政策文档；`en-policy-shipping-protection`（`10` 分）过早转人工未回答运费险规则；`en-order-lookup-transit`（`65` 分）只查物流未查订单漏掉商品名。
   - **口吻与完整性**：`taubench-retail-06-cancel-pending`（`63` 分）正确调用了 `query_order`、`load_skill` 与 `create_refund`，但在仅发起审批待审的情况下误承诺「1–3 个工作日到账」；`taubench-retail-07-exchange-delivered`（`72` 分）直接给出换货方案卡片却未简述 7 天及门槛资质结论。

---

## 6. 一键复现命令

```bash
# 1. 编译最新二进制
GOTOOLCHAIN=auto make build

# 2. 运行确定性 26 场景离线轨迹门禁（zero LLM cost）
GOTOOLCHAIN=auto make eval

# 3. 重置完全隔离的评测数据库与 Redis DB（绝不触碰开发库）
VERA_TEST_DB_NAME=vera_bench VERA_TEST_REDIS_DB=4 ./scripts/test-db.sh reset

# 4. 在独立端口启动 sample-commerce 与 vera（自动读取 .env 真实模型配置）
COMMERCE_ADDR=:18190 DB_NAME=vera_bench ./bin/sample-commerce &
APP_ADDR=:18188 DB_NAME=vera_bench REDIS_DB=4 COMMERCE_API_URL=http://127.0.0.1:18190 DISABLE_IM_CHANNELS=true AUTO_MIGRATE=true ./bin/vera &

# 5. 运行多数据集评测脚本与 SSE 并发基准
python3 scripts/run-benchmark-report.py --api-url http://127.0.0.1:18188 --out .local/benchmark-v2.1.json
python3 scripts/bench-sse.py --url http://127.0.0.1:18188 --concurrency 3 --requests 6 --sla-ms 20000

# 6. 清理隔离库
VERA_TEST_DB_NAME=vera_bench VERA_TEST_REDIS_DB=4 ./scripts/test-db.sh drop
```
