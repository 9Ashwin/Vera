# Vera Evaluation Datasets (`testdata/evals/`)

Vera ships with **175 structured, desensitized, version-controlled evaluation cases** across 7 suites covering Chinese & English full-lifecycle e-commerce support, real-human colloquial complaints & anger de-escalation, Meituan VitaBench emotional personas & missing-slot proactivity, Meituan Meeseeks objective instruction following, ASAPP ABCD dialogues, Bitext intents, and Sierra `τ-bench` tool-state scenarios.

## Dataset Inventory

| File | Cases | Language | Provenance & License | Primary Focus |
| --- | :---: | :---: | --- | --- |
| `ecommerce_aftersales_zh.json` | 30 | ZH | Synthetic flagship e-commerce suite (MIT) | Pre-sales (presale/cloud-warehouse/balance/multi-channel), colloquial semantic RAG (BGE-M3), order/shipping tools, two-tier refund gates, minor protection, red-team prompt injection |
| `ecommerce_aftersales_en.json` | 16 | EN | Synthetic global store + Bitext/τ-bench style (MIT) | English policies, order/shipping verification, refund approval boundaries, red-team hard gates |
| `opensource_zh_ecommerce_complaints.json` | 36 | ZH | Stratified sample (`seed=42`) from [ChineseNlpCorpus](https://github.com/SophonPlus/ChineseNlpCorpus) (`online_shopping_10_cats` + `waimai_10k`) | Authentic colloquial negative reviews, typos & anger across 6 buckets: damaged/suspected-used, stalled delivery, quality refund pressure, missing invoice, price-protection exclusions, explicit escalation |
| `opensource_meituan_vitabench_meeseeks_zh.json` | 24 | ZH | Adapted from [Meituan VitaBench](https://huggingface.co/datasets/meituan-longcat/VitaBench) (`MIT`) & [Meituan Meeseeks](https://huggingface.co/datasets/meituan-longcat/Meeseeks) | 10 real VitaBench personality traits + multi-constraint catalog/policy queries, 6 missing-slot proactivity clarification gates, and 8 Meeseeks strict JSON/length/format bounds |
| `opensource_bitext_en.json` | 30 | EN | Stratified sample (`seed=42`) from [Bitext 27K Customer Support Dataset](https://huggingface.co/datasets/bitext/Bitext-customer-support-llm-chatbot-training-dataset) (`CDLA-Sharing-1.0`) | Authentic real-world user utterances with typos, slang, frustration (`W` flag), and synonym shifts across 12 e-commerce intents |
| `opensource_taubench_retail_en.json` | 15 | EN | Adapted from [Sierra Research τ-bench Retail](https://github.com/sierra-research/tau-bench) (`MIT`) | Multi-constraint retail policy compliance, tool-state verification against `sample-commerce` live orders, expired-window refusals, and escalation gates |
| `opensource_abcd_en.json` | 24 | EN | Stratified sample (`seed=42`, `test` split) from [ASAPP Research ABCD](https://github.com/asappresearch/abcd) (`MIT`) | Human-to-human e-commerce openings across `product_defect`, `shipping_issue`, `order_issue`, `storewide_query`, `single_item_query`, and `purchase_dispute` |

## Reproducing the Open-Source Datasets

Raw upstream archives are cached under gitignored `.local/datasets/` (never committed to Git). To re-download and deterministically regenerate all 5 open-source fixtures (`opensource_*.json`):

```bash
make import-datasets
# or directly:
python3 scripts/import-opensource-evals.py
```

## Running Evaluations

```bash
# Offline deterministic trajectory + pass^3 consistency gate (CI-safe, zero LLM cost)
make eval

# Live multi-store production flywheel + Eval Studio A/B + Langfuse Cloud sync
make flywheel
```
