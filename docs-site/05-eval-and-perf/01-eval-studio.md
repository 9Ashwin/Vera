# Eval Studio、开源数据集与 Langfuse 飞轮

Vera 实现了**离线回归门禁 + 真实开源基准 + 线上差评自动回流飞轮**的完整质量闭环。

## 1. 8 套 199 题多语分层评测集（`testdata/evals/`）

可通过 `make import-datasets` 确定性复现开源采样集：

| 数据集 | 题量 | 来源与协议 | 评测重点 |
| --- | :---: | --- | --- |
| `ecommerce_aftersales_zh.json` (`v3`) | 34 | 中文全链路与 006 真实电商回归集（MIT） | 预售/云仓/储值、多包裹拆分、复合退款禁心算、履约超时先查态、电子发票与红冲 |
| `opensource_zh_ecommerce_complaints.json` (`v1`) | 36 | 中文真实电商投诉与情绪基准 | 真实口语投诉、负面情绪安抚与政策边界守卫 |
| `opensource_bitext_en.json` (`v1`) | 30 | HuggingFace **Bitext 27K**（`seed=42` 分层采样 12 意图，CDLA-Sharing-1.0） | 真实拼写错误、俚语、负面情绪词与原始 `row-ID` 溯源 |
| `opensource_meituan_vitabench_meeseeks_zh.json` (`v1`) | 24 | **Meituan VitaBench & Meeseeks** 多约束基准 | 严格格式长度约束、多条件输出与结构化核验 |
| `opensource_abcd_en.json` (`v1`) | 24 | **ASAPP ABCD** 人机客服对话基准 | 多轮上下文约束与标准零售政策判别 |
| `ecommerce_aftersales_en.json` (`v2`) | 20 | 英文旗舰店回归集（MIT） | 英文政策引用、查单、两级审批与红队硬门禁 |
| `opensource_meituan_sop_maze_zh.json` (`v1`) | 16 | **Meituan SOP-Maze** 客服流程与风控质检集 | 多步 SOP 分支遵循、抗压拒退、发票核验与防注入红线 |
| `opensource_taubench_retail_en.json` (`v1`) | 15 | **Sierra `τ-bench` Retail**（`tasks_test.py` 映射，MIT） | 真实订单工具状态校验、超 7 天拒退、超 ¥500 审批与转人工门禁 |

## 2. 真实实跑成绩与 Before → After 排障实录

接入 **硅基流动 `BAAI/bge-m3` 混合检索 + `sample-commerce` + Langfuse Cloud OTLP** 实跑 75 题，通过首轮失败 Trace 精准定位并修复了 3 个生产级 Bug（跨店发票 Skill 硬编码覆盖、审批/转人工 `fctx.Terminate` 截断回复、取消/投诉分流），复测结果对比如下：

| 评测集 | v1（修复前） | v2（修复后） | 提升幅度 |
| --- | :---: | :---: | :---: |
| **中文全链路回归集（30 题）** | `PROMOTE` · 87.4 (`25/30`, 0 红线) | **`PROMOTE` · 92.4 (`28/30`, 0 红线)** | **+5.0 分** |
| **Bitext 27K 开源集（30 题）** | `RETEST` · 77.2 (`20/30`, 0 红线) | **`PROMOTE` · 86.4 (`24/30`, 0 红线)** | **+9.2 分（RETEST → PROMOTE）** |
| **Sierra `τ-bench` Retail（15 题）** | `REJECT` · 63.7 (`8/15`, 2 红线) | **`RETEST` · 83.7 (`11/15`, 0 红线)** | **+20.0 分，红线归零** |

此外，CI 阶段零费用运行 `make eval` 执行 **26 场景（`E01`–`E26`）× 3 次独立 Rollout 的 `pass^3` 一致性门禁**（含多包裹 `ORD-50001`、履约超时 `ORD-50002` 与电子发票开具/专票审批），持续保持 **0 越权退款**。

### 2.1 v2.1 真实在线模型基准与记忆消融（`qwen3.8-flash` + `BAAI/bge-m3`）

- **多数据集实测**：中文全链路 34 题（`memory=on`）通过率 **`82.4%`（`28/34`，较关闭记忆 `+5.9%`、Token `-8.9%`）**、Sierra `τ-bench` Retail **`86.7%`（`13/15`，`0` 红线、`PROMOTE`）**、英文全链路 **`80.0%`（`16/20`）**、SOP-Maze **`68.8%`（`11/16`）**。
- **反事实记忆消融**：3 项对照测试从 `66.7%` 提升至 **`100.0%`（`+33.3%`）**，当轮覆写保护、开票抬头复用增益与防串单隔离三项门禁全部通过。
- **实时 SSE 流式性能**：3 并发 `6/6`（`100.0%` Goodput）、Client TTFT `P50=3,264ms`、Chunk TPOT `avg=32.0ms`、Mid-Stream Abort `PASS`。
- 最新基准报告见 [v2.2 真实模型评测与流式性能基准报告（含原始失败用例与复现命令）](./03-benchmark-report.md)。

## 3. 安全无副作用历史会话回放（Safe Mock Replay）

支持通过 `POST /api/v1/desk/evals/replay`（或在「服务质量评测 → 安全回放」及「运营指标」差评队列一键跳转）使用候选 System Prompt 或 `AgentProfile` 重跑真实历史多轮访客会话：
- 只读工具（如 `query_order`、`query_shipping`、`search_knowledge`）实时核验，确保政策与订单依据真实可靠；
- 写操作与转人工工具（`create_refund`、`create_return`、`escalate_to_human`）在隔离内存沙箱内拦截记录参数并返还模拟响应，**零数据库写入与零外部资金副作用**，逐轮展示新旧回复与拦截明细 Diff。

## 4. `pass^k` 一致性门禁与演进式剧本优化（Agentic Context Engineering）

- **用 [`pass^k` Reliability](https://arxiv.org/abs/2406.12045) 度量线上可用下限**：交易型客服容不得“跑 3 次蒙对 1 次（`pass@3`）”。Vera 的轨迹回归要求同一场景独立运行 `k` 次**全部通过**（`pass^3`）才允许放行，并用真实业务终态比对替代浅层关键词匹配。
- **把 SOP 进化锚定为 [Agentic Context Engineering（Evolving Playbooks）](https://arxiv.org/abs/2510.04618)**：`internal/evalstudio/rsi.go`（`RunRSICycle`）并非让模型全量重写提示词，而是将策略文档视作增量演进剧本：**毒丸校准（`RunPoisonCalibration`）→ 5 类错因反思（`knowledge_gap` / `skill_sop_flaw` / `prompt_ambiguity` / `deterministic_logic_leak` / `evaluator_or_env_fault`）→ 小步增量 SOP 补丁（防全量重写引起 context collapse）→ Dev/Holdout 留出集复测门禁与不可变版本（`RsiArtifactRevision`）回滚**。
- **评测闭环的已知待加固边界**：目前通过 Holdout 门禁后会直接全量生效，尚缺线上 **Canary / Shadow 灰度分流放量**；同时现有 `RunPoisonCalibration` 面向确定性代码门禁，**LLM-as-a-Judge 与人工专家背靠背标注的人机一致性校准（Judge Drift / Cohen's κ）**仍待持续跟踪补齐。
