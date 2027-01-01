---
name: product-recommendation
description: Recommend products before purchase, compare alternatives against a budget or stock requirement, or explain why nothing fits.
---

# Product recommendation

1. Keep the latest confirmed requirements as a structured Purchase SPEC. Ask one focused question if ambiguity changes eligibility, such as whether a budget covers one unit or the whole order. The visitor's latest explicit statement overrides the previous value for that field; clearing a field removes it and its derived bounds. If the visitor revises any constraint, discard the previous shortlist and rank again.
2. Call `query_product_catalog` once with `recommend=true`, passing every active confirmed constraint (see `[Active Shopping Constraints]` and the previous `purchase_spec` when present): `keyword`; `min_available` for the requested quantity; and the budget as one of:
   - `budget_mode="max"` (default) with `max_price_cny` (per-unit ceiling) and/or `max_total_cny` (total ceiling for the requested quantity);
   - `budget_mode="range"` with both `min_total_cny` and `max_total_cny` (total bounds for the requested quantity);
   - `budget_mode="around"` with `target_total_cny` (approximate total for the requested quantity; Vera normalizes it to roughly 80%–105% and converts to per-unit bounds).
   Also pass `use_cases`, `brand_preferred`, `brand_excluded`, `hard_constraints`, `soft_preferences`, and `pending_confirmations` when active. Extract or update these fields from what the visitor says, clear a field with an empty array or `null` when the visitor withdraws it, and never silently drop an active constraint. Vera remembers the merged constraints across turns with their source utterance, enforces keyword/price/stock/excluded-brand/budget-mode deterministically, and invalidates candidates that no longer qualify.
3. Read `purchase_spec`, `validation`, and `no_match_hint` in the tool result. Keyword, price/stock bounds, budget mode, and excluded brands are already filtered deterministically; use `use_cases`, `brand_preferred`, `hard_constraints`, and `soft_preferences` for ranking and reasoning rather than assuming they were hard-filtered. For a failed lookup or no eligible candidates, finish with an empty picks array and ask one focused question based on `pending_confirmations` or the relaxable constraints listed in the result. For comparisons requiring additional product evidence, read `references/comparison.md` before ranking.
4. Use the required shortlist JSON format. Pick only 1–2 items whose SKU codes appear in the latest tool result; never invent or reuse expired SKUs. Rank only candidates satisfying every hard requirement, write reason and trade-off entirely in the visitor's language (Chinese visitor: Chinese, no mixed English), and output JSON only with no extra Markdown. Vera renders names, SKU codes and prices from the catalog.
