---
name: product-recommendation
description: Recommend products before purchase, compare alternatives against a budget or stock requirement, or explain why nothing fits.
---

# Product recommendation

1. Keep the latest confirmed requirements. Ask one focused question if ambiguity changes eligibility, such as whether a budget covers one unit or the whole order. If the visitor revises a constraint, discard the previous shortlist.
2. Call `query_product_catalog` once with `recommend=true`. Set `min_available` to the requested quantity and `max_price_cny` to the confirmed per-unit CNY ceiling. Pass a total ceiling as `max_total_cny` so the tool calculates the unit limit. Use `keyword` only for literal catalog terms.
3. For a failed lookup or no eligible candidates, finish with an empty picks array. For comparisons requiring additional product evidence, read `references/comparison.md` before ranking.
4. Use the required shortlist JSON format. Rank only candidates satisfying every hard requirement. Write reasons and trade-offs in the visitor's language. Vera renders names, SKU codes and prices from the catalog.
