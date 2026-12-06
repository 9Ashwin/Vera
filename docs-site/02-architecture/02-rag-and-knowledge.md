# 双阶段混合 RAG、渐进式 SOP 与知识库

Vera 的知识库与检索系统面向电商客服的高频口语、长政策手册与临时大促规则设计，全部基于 **PostgreSQL 17（ParadeDB + `pgvector`）+ Redis 7** 完成，无需额外部署独立向量库或图数据库，并通过 `internal/knowledge/rag_context.go` 统一向 Assistant 运行时注入动态政策上下文与按需 SOP 技能。

## 检索管线（Two-Stage Hybrid RAG）

```mermaid
flowchart TD
    Q["用户提问"] --> RW["轻量多轮指代补全（零额外 LLM 延迟）"]
    RW --> S1["并行召回 Stage 1"]
    S1 --> BM25["ParadeDB BM25（Jieba 中文分词，Top-K）"]
    S1 --> VEC["pgvector 向量检索（BGE-M3 + Redis 缓存）"]
    BM25 --> RRF["RRF 倒数排名融合（k=60）"]
    VEC --> RRF
    RRF --> S2{"是否启用 Reranker?"}
    S2 -- "是" --> RR["Cross-Encoder 精排（BGE-Reranker-v2-m3）"]
    S2 -- "否" --> TH["动态相关性阈值过滤"]
    RR --> TH
    TH -- "命中" --> CTX["ContextProvider 注入 <retrieved_policy> + 推送 CITATIONS"]
    TH -- "未命中" --> GR["注入防幻觉拒识护栏（严禁编造政策）"]
```

## 关键工程特性

1. **显式上下文注入与渐进式 SOP 技能（`internal/knowledge/rag_context.go` + `internal/adkruntime/skill_source.go`）**：
   - 通过 `RegisterProviders` 注册混合 RAG `assistant.ContextProvider`；内嵌与工作空间可编辑 `SKILL.md` Playbooks 则统一经由 `MergedSkillSource` 接入 ADK 原生 `skilltoolset`（自动向模型声明轻量目录摘要并注册 `list_skills` / `load_skill` / `load_skill_resource`）。
   - 每轮仅在系统指令中附带轻量技能列表（`<available_skills>`）；仅当问题命中退换货、物流异常或开票等流程时，模型才按需调用 `load_skill` 拉取完整 SOP，显著节省上下文 Token。
   - 结合 ADK 原生 `PGMemoryService`（`adk_memories` + 官方 `loadmemorytool` `load_memory` 按需检索，并经 `redact.Redact` 脱敏）与 `compaction.Config`（`compaction.NewLLMSummarizer` 尾留 10 条历史事件压缩），跨会话访客记忆按需精准注入而无需侵入核心模型循环。
2. **双引擎中文 PDF、多格式文档与公网 URL 抓取解析**：
   - 支持上传 **PDF / DOCX / XLSX / CSV / Markdown / TXT**，并支持通过 `POST /api/v1/desk/knowledge/import-url` 直接抓取公网帮助中心或政策网页自动清洗转 Markdown 入库。
   - 网页抓取内置 **SSRF 防护**（仅允许 `http/https`，连接与重定向阶段均校验目标 IP，强制拦截回环、私网 RFC1918、CGNAT 与 `169.254.169.254` 等云元数据地址，限制 2MB 体积与 10s 超时）。
   - 针对中文 PDF（含 `Identity-H` 复合字体），优先调用 Poppler `pdftotext` 高保真提取文本，未安装时自动回退至纯 Go 行级解析器，并通过乱码检测护栏拦截异常解析结果。
3. **结构化 FAQ + 生命周期治理**：
   - 支持标准问、多条相似问扩展、生效/失效时间（`expires_at`，检索时自动过滤过期促销规则）以及实时命中统计（`hit_count`）。
   - 支持单条 Chunk 在线微调重索引与文档历史版本（`knowledge_doc_revisions`）一键回滚。
4. **动态相关性阈值与防幻觉拒识**：
   - 启用向量模型时，采用 BM25 + 向量 RRF（`k=60`）双路融合并支持 Cross-Encoder 精排；
   - 未配置向量 Key 时自动无缝退化为纯 ParadeDB Jieba BM25，依然执行相关性门限过滤；
   - 遇到完全超纲问题（如门店代办股票开户、南极配送等），不强行返回低分碎片，而是注入系统级拒识约束并引导人工核实。
5. **线上知识挖掘闭环**：
   - 自动聚合访客点踩、转人工缺口与未命中提问形成「知识挖掘队列」，运营人员补充核实答案后一键采纳入库并立即可被检索。
6. **RAG 2.0 精度与按需工具检索增强（`mmr.go` + `tools.go`）**：
   - **MMR 多样性重排（`SelectMMR`）**：基于词元与中文二元组相似度抑制同章节冗余碎片，保留互补政策条目。
   - **FAQ 问题索引与全文水合**：结构化 FAQ 仅对标准问与相似问建索引，避免长答案稀释语义相似度，检索命中后水合完整官方解答；非 FAQ 短文档命中片尾时自动拼接上下邻近分片（`±1`）。
   - **Agentic 只读知识工具 & Profile 作用域**：内置工作区与 `AgentProfile.KBCategories` 严格隔离的只读工具 `search_knowledge` / `read_document`，并随知识文档或系统指令变更自动递增 `kb_generation` 驱动政策缓存版本隔离。

## 实测检索消融数据（16 条中英口语与越界查询）

| 检索方案 | Top-1 准确率 | Top-3 召回率 | MRR | 越界防误召回 |
| --- | :---: | :---: | :---: | :---: |
| 仅 BM25（ParadeDB Jieba） | 61.5% | 69.2% | 0.654 | 100.0% |
| BM25 + BGE-M3 向量 RRF | 84.6% | 92.3% | 0.885 | 100.0% |
| **BM25 + BGE-M3 + BGE-Reranker-v2-m3** | **92.3%** | **100.0%** | **0.962** | **100.0%**|
