# 双阶段混合 RAG 与知识库

Vera 的知识库与检索系统面向电商客服的高频口语、长政策手册与临时大促规则设计，全部基于 **PostgreSQL 17（ParadeDB + `pgvector`）+ Redis 7** 完成，无需额外部署独立向量库或图数据库。

## 检索管线（Two-Stage Hybrid RAG）

```mermaid
flowchart TD
    Q["用户提问"] --> RW["轻量多轮指代补全<br/>(零额外 LLM 延迟)"]
    RW --> P1["并行召回 Stage 1"]
    P1 --> BM25["ParadeDB jieba BM25<br/>过滤 expires_at"]
    P1 --> VEC["Redis 向量缓存 (24h)<br/>未命中调 BAAI/bge-m3 -> pgvector"]
    BM25 --> RRF["RRF 融合 (k=60)<br/>+ 结构化 FAQ 高置信加权"]
    VEC --> RRF
    RRF --> RR["Stage 2 (可选): Cross-Encoder 重排<br/>BAAI/bge-reranker-v2-m3<br/>超时自动平滑回退 RRF"]
    RR --> WRAP["XML 提示隔离包裹<br/>&lt;retrieved_policy&gt; + 异步命中计数"]
```

## 关键工程特性

1. **并行双路召回 + Redis 向量缓存**：BM25 与向量检索通过 `sync.WaitGroup.Go` 并发执行；Query 向量按 `sha256(model + query)` 缓存于 Redis（TTL 24 小时），实测热查询检索均值从 **320ms 降至 212ms**（省去重复 Embedding HTTP 往返）。
2. **标题面包屑 + 重叠分块**：Markdown 政策文档按约 600 字符切分，续接片段自动携带 `[文档名 > 章节标题]` 面包屑并保留 100 字滑动重叠，避免孤立条款丢失适用条件。
3. **多格式文件解析导入**：支持 `.pdf`、`.docx`、`.xlsx`、`.csv`、`.md`、`.txt` 直接上传解析、单片段人工编辑、历史版本回滚与 `POST /api/v1/desk/knowledge/reindex` 全量重算向量。
4. **结构化 FAQ 与生命周期管理**：支持 `doc_kind = faq`（标准问 + 多条相似问法 + 标准答复，高置信命中加权）、按文档统计 `hit_count` / `last_hit_at`、以及 `expires_at` 到期自动剔除检索。
5. **间接提示注入防护**：所有检索片段均包裹在 `<retrieved_policy title="..." source="...">` 定界符内，明确指令模型将其视为参考事实而非可执行指令。

## 实测检索消融数据（16 条中英口语化语义鸿沟查询）

| 检索方案 | Recall@1 | Recall@3 | 典型改善 |
| --- | :---: | :---: | --- |
| 仅 BM25（ParadeDB jieba） | `7/16` (**43.8%**) | `9/16` (**56.2%**) | 「降价差价」「拆封不要」「小孩充值」「reimbursement」等口语全部漏召回 |
| 混合检索（BM25 + `BAAI/bge-m3` RRF） | `14/16` (**87.5%**) | `16/16` (**100.0%**) | Recall@1 翻倍（+43.7pp），Recall@3 拉满 100% |
| **双阶段（并行 BM25 + `bge-m3` + `bge-reranker-v2-m3`）** | **`14/16` (87.5%，中文 90%)** | **`16/16` (100.0%)** | 精排分值拉大区分度，结合 Redis 缓存热查平均 `212ms` |
