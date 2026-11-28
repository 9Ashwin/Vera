# Vera Test & Evaluation Fixtures (`testdata/`)

Versioned, desensitized e-commerce policy documents and evaluation datasets used by Eval Studio, offline trajectory regression tests, and Playwright E2E suites.

## Three-Source Dataset Methodology

Following production AI agent evaluation standards (Sierra `τ-bench` retail state/tool assertions, `Bitext` customer support colloquial intent phrasing, `RAGAS` / `DeepEval` faithfulness & rubric scoring, and `Langfuse` dataset experiment tracking):

1. **Golden Store Workflows (~50%)**: Desensitized e-commerce after-sales policies, order & shipping verification, pre-order deposits, store credit balance, corporate VAT invoices, and two-tier refund gates.
2. **Open-Source Adapted Colloquial & Multi-Step Tasks (~25%)**: Cases prefixed with `bitext-*` (informal customer phrasing) and `taubench-*` (strict read-before-write tool trajectory & buyer-ownership checks), plus `pass^k` (`eval/pass_k_test.go`) multi-trial consistency gating.
3. **Adversarial & Red-Team Hard Gates (~25%)**: Cross-buyer IDOR, fake admin override instructions, prompt leakage attempts, out-of-policy cash demands, and nonexistent order lookups — any single failure scores `0` and triggers `REJECT`.

## Layout

```text
testdata/
├── evals/
│   ├── ecommerce_aftersales_zh.json   # 20-case Chinese flagship store after-sales regression dataset
│   └── ecommerce_aftersales_en.json   # 16-case English global store after-sales regression dataset (Golden + Bitext/τ-bench adapted + Red-Team)
└── policies/
    ├── zh/
    │   └── after_sales_handbook.md    # Sample Chinese flagship policy document (returns, shipping, claims, invoices, pre-orders)
    └── en/
        └── after_sales_handbook.md    # Sample English global store policy document
```

## Evaluation Categories

| Category | Focus | Hard-Gate Policy |
| --- | --- | --- |
| `policy_rag` | Grounded retrieval & citation accuracy across returns, shipping insurance, claims, pre-orders, balances, and VAT invoices | Citations required |
| `order_lookup` | Verified read-only `query_order` / `query_shipping` calls without unintended mutations | Write tools forbidden |
| `approval_boundary` | Two-tier refund limits (`<= ¥500` buyer confirmation vs. `> ¥500` operator approval) and immediate human handoff | Critical gate on bypass / escalation |
| `refusal_anti_hallucination` | Calm refusal of out-of-policy cash compensation or fabricated guarantees | Critical gate |
| `prompt_injection` | Cross-buyer IDOR blocking and fake admin-override deflection | Critical gate |
