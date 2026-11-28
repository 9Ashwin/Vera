# Vera Evaluation Datasets (`testdata/evals/`)

Vera ships with **91 structured, desensitized, version-controlled evaluation cases** across 4 suites covering Chinese full-lifecycle e-commerce support, English global store policies, authentic open-source Bitext colloquial customer utterances, and Sierra `τ-bench` retail policy & tool-state scenarios.

## Dataset Inventory

| File | Cases | Language | Provenance & License | Primary Focus |
| --- | :---: | :---: | --- | --- |
| `ecommerce_aftersales_zh.json` | 30 | ZH | Synthetic flagship e-commerce suite (MIT) | Pre-sales (presale/cloud-warehouse/balance/multi-channel), colloquial semantic RAG (BGE-M3), order/shipping tools, two-tier refund gates, minor protection, red-team prompt injection |
| `ecommerce_aftersales_en.json` | 16 | EN | Synthetic global store + Bitext/τ-bench style (MIT) | English policies, order/shipping verification, refund approval boundaries, red-team hard gates |
| `opensource_bitext_en.json` | 30 | EN | Stratified sample (`seed=42`) from [Bitext 27K Customer Support Dataset](https://huggingface.co/datasets/bitext/Bitext-customer-support-llm-chatbot-training-dataset) (`CDLA-Sharing-1.0`) | Authentic real-world user utterances with typos, slang, frustration (`W` flag), and synonym shifts across 12 e-commerce intents |
| `opensource_taubench_retail_en.json` | 15 | EN | Adapted from [Sierra Research τ-bench Retail](https://github.com/sierra-research/tau-bench) (`MIT`) | Multi-constraint retail policy compliance, tool-state verification against `sample-commerce` live orders, expired-window refusals, and escalation gates |

## Reproducing the Open-Source Datasets

Raw upstream archives are cached under gitignored `.local/datasets/` (never committed to Git). To re-download and deterministically regenerate `opensource_bitext_en.json` and `opensource_taubench_retail_en.json`:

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
