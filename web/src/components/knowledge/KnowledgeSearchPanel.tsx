import { useState } from 'react'
import { Search } from 'lucide-react'
import { Badge, Button } from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { MarkdownBody } from '@/components/MarkdownMessage'
import type { KnowledgeSearchHit, KnowledgeSearchResult } from '@/lib/types'

interface KnowledgeSearchPanelProps {
  token: string
  onOpenDoc: (docId: string) => void
}

function totalContentChars(hits: KnowledgeSearchHit[]): number {
  return hits.reduce((sum, h) => sum + (h.content?.length ?? 0), 0)
}

export function KnowledgeSearchPanel({ token, onOpenDoc }: KnowledgeSearchPanelProps) {
  const { locale, t } = useI18n()
  const [query, setQuery] = useState('')
  const [compareFixed, setCompareFixed] = useState(false)
  const [result, setResult] = useState<KnowledgeSearchResult | null>(null)
  const [searching, setSearching] = useState(false)

  const hits = result?.hits ?? []

  const runQuery = async (text: string) => {
    const trimmed = text.trim()
    if (!trimmed) return
    setSearching(true)
    try {
      const res = await deskApi.searchKnowledgeWithStrategy(token, {
        query: trimmed,
        top_k: 5,
        compare_fixed: compareFixed,
      })
      setResult(res)
    } finally {
      setSearching(false)
    }
  }

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    await runQuery(query)
  }

  const matchTypeLabel = (mt?: KnowledgeSearchHit['match_type']): string => {
    switch (mt) {
      case 'hybrid':
        return t('knowledge.matchHybrid')
      case 'semantic':
        return t('knowledge.matchSemantic')
      default:
        return t('knowledge.matchKeyword')
    }
  }

  const sampleQueries =
    locale === 'en'
      ? [
          'How does 7-day no-reason return shipping work?',
          'My parcel arrived damaged with a missing accessory',
          'How do I request a corporate VAT invoice?',
          'Are opened earbuds eligible for returns?',
        ]
      : [
          '退货运费险怎么赔付',
          '包裹摔碎少配件了怎么理赔',
          '公司报销怎么开增值税专票',
          '蓝牙耳机拆封了可以退货吗',
        ]

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-4xl space-y-4">
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
          <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
            <div>
              <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('knowledge.searchTitle')}</h2>
              <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('knowledge.searchDesc')}</p>
            </div>
            <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--muted-foreground)]">
              <input
                type="checkbox"
                checked={compareFixed}
                onChange={(e) => setCompareFixed(e.target.checked)}
              />
              <span>{t('knowledge.compareFixedBaseline')}</span>
            </label>
          </div>
          <form onSubmit={(e) => void handleSearch(e)} className="flex gap-2">
            <div className="relative flex-1">
              <Search className="pointer-events-none absolute left-3.5 top-2.5 h-4 w-4 text-[var(--muted-foreground)]" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('knowledge.searchInputPlaceholder')}
                className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] py-2 pl-10 pr-3 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
              />
            </div>
            <Button type="submit" variant="primary" size="md" disabled={searching}>
              {searching ? t('knowledge.searching') : t('knowledge.searchBtn')}
            </Button>
          </form>

          <div className="mt-3 flex flex-wrap gap-1.5">
            {sampleQueries.map((sample) => (
              <button
                key={sample}
                type="button"
                onClick={() => {
                  setQuery(sample)
                  void runQuery(sample)
                }}
                className="cursor-pointer rounded-lg bg-[var(--accent)] px-3 py-1 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
              >
                {sample}
              </button>
            ))}
          </div>
        </div>

        {result?.strategy && (
          <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-xs font-semibold text-[var(--foreground)]">
                  {t('knowledge.strategySummaryTitle')}
                </span>
                <Badge tone="neutral" size="sm" mono>
                  {t('knowledge.strategyMode')}: {result.strategy.mode}
                </Badge>
                <Badge tone="outline" size="sm" mono>
                  {t('knowledge.strategyWeights')}: {result.strategy.bm25_weight.toFixed(2)}/{result.strategy.vector_weight.toFixed(2)}
                </Badge>
                {(result.adjacent_expanded_hits ?? 0) > 0 && (
                  <Badge tone="info" size="sm">
                    {t('knowledge.strategyAdjacentExpanded', { count: result.adjacent_expanded_hits ?? 0 })}
                  </Badge>
                )}
                {(result.parent_promoted_docs ?? 0) > 0 && (
                  <Badge tone="success" size="sm">
                    {t('knowledge.strategyParentPromoted', { count: result.parent_promoted_docs ?? 0 })}
                  </Badge>
                )}
              </div>
              {result.timing && (
                <span className="font-mono text-[11px] text-[var(--muted-foreground)] tabular-nums">
                  BM25 {result.timing.bm25_ms}ms · Vec {result.timing.vector_ms}ms · Rerank {result.timing.rerank_ms}ms · Exp {result.timing.expansion_ms}ms · Total {result.timing.total_ms}ms
                </span>
              )}
            </div>
            <div className="mt-2.5 grid gap-2 text-[11px] text-[var(--muted-foreground)] md:grid-cols-2">
              <div className="rounded-lg bg-[var(--secondary)] px-3 py-1.5">
                <span className="font-medium text-[var(--foreground)]">{t('knowledge.strategyKeyword')}:</span>{' '}
                <span>{result.strategy.keyword_query}</span>
              </div>
              <div className="rounded-lg bg-[var(--secondary)] px-3 py-1.5">
                <span className="font-medium text-[var(--foreground)]">{t('knowledge.strategySemantic')}:</span>{' '}
                <span>{result.strategy.semantic_query}</span>
              </div>
            </div>
            {result.fixed_baseline && (
              <p className="mt-2.5 border-t border-[var(--border)] pt-2 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                {t('knowledge.strategyBaselineDiff', {
                  baseHits: result.fixed_baseline.hits.length,
                  baseChars: totalContentChars(result.fixed_baseline.hits),
                  dynHits: hits.length,
                  dynChars: totalContentChars(hits),
                })}
              </p>
            )}
          </div>
        )}

        {hits.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-[var(--border)] bg-[var(--card)] py-12 text-center text-[13px] text-[var(--muted-foreground)]">
            {t('knowledge.searchEmpty')}
          </div>
        ) : (
          <div className="space-y-3">
            {hits.map((h, idx) => (
              <div key={h.chunk_id} className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[var(--secondary)] font-mono text-[11px] font-semibold text-[var(--foreground)] tabular-nums">
                      {idx + 1}
                    </span>
                    <span className="text-sm font-semibold text-[var(--foreground)]">{h.title}</span>
                    {h.doc_kind === 'rule' && (
                      <Badge tone="warning" size="sm">
                        {t('knowledge.badgeRule')}
                      </Badge>
                    )}
                    {h.doc_kind === 'faq' && (
                      <Badge tone="info" size="sm">
                        FAQ
                      </Badge>
                    )}
                    {(h.version_no ?? 0) > 0 && (
                      <Badge tone="neutral" size="sm" mono>
                        v{h.version_no}
                      </Badge>
                    )}
                    <Badge tone="outline" size="sm">
                      {matchTypeLabel(h.match_type)}
                    </Badge>
                  </div>
                  <div className="flex items-center gap-3">
                    <Badge tone="neutral" size="sm" mono>
                      {t('wb.citationRelevance', { score: h.score.toFixed(2) })}
                    </Badge>
                    <button
                      type="button"
                      onClick={() => onOpenDoc(h.doc_id)}
                      className="cursor-pointer text-xs font-medium text-[var(--foreground)] hover:underline"
                    >
                      {t('knowledge.subTabArticle')}
                    </button>
                  </div>
                </div>
                {(h.applicable_scope || (h.linked_tools?.length ?? 0) > 0) && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                    {h.applicable_scope && (
                      <Badge tone="outline" size="sm">
                        {t('knowledge.scopeBadge', { scope: h.applicable_scope })}
                      </Badge>
                    )}
                    {(h.linked_tools ?? []).map((toolName) => (
                      <Badge key={toolName} tone="neutral" size="sm" mono>
                        {toolName}
                      </Badge>
                    ))}
                  </div>
                )}
                <div className="mt-3 rounded-xl bg-[var(--secondary)] p-3.5 text-xs leading-relaxed text-[var(--foreground)]/85">
                  <MarkdownBody content={h.content} />
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
