import { useState } from 'react'
import { Search } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { MarkdownBody } from '@/components/MarkdownMessage'
import type { KnowledgeSearchHit } from '@/lib/types'

interface KnowledgeSearchPanelProps {
  token: string
  onOpenDoc: (docId: string) => void
}

export function KnowledgeSearchPanel({ token, onOpenDoc }: KnowledgeSearchPanelProps) {
  const { locale, t } = useI18n()
  const [query, setQuery] = useState('')
  const [hits, setHits] = useState<KnowledgeSearchHit[]>([])
  const [searching, setSearching] = useState(false)

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!query.trim()) return
    setSearching(true)
    try {
      const res = await deskApi.searchKnowledge(token, query.trim())
      setHits(res)
    } finally {
      setSearching(false)
    }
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
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-2xs">
          <div className="mb-3">
            <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('knowledge.searchTitle')}</h2>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('knowledge.searchDesc')}</p>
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
            <button
              type="submit"
              disabled={searching}
              className="cursor-pointer rounded-xl bg-[#0F172A] px-5 py-2 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-50"
            >
              {searching ? t('knowledge.searching') : t('knowledge.searchBtn')}
            </button>
          </form>

          <div className="mt-3 flex flex-wrap gap-1.5">
            {sampleQueries.map((sample) => (
              <button
                key={sample}
                type="button"
                onClick={async () => {
                  setQuery(sample)
                  setSearching(true)
                  try {
                    setHits(await deskApi.searchKnowledge(token, sample))
                  } finally {
                    setSearching(false)
                  }
                }}
                className="cursor-pointer rounded-lg bg-[var(--accent)] px-3 py-1 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--primary)]/10 hover:underline"
              >
                {sample}
              </button>
            ))}
          </div>
        </div>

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
                    <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[var(--primary)]/10 font-mono text-[11px] font-semibold text-[var(--primary)] tabular-nums">
                      {idx + 1}
                    </span>
                    <span className="text-sm font-semibold text-[var(--foreground)]">{h.title}</span>
                    {h.doc_kind === 'rule' && (
                      <span className="rounded-md bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-amber-700">
                        {t('knowledge.badgeRule')}
                      </span>
                    )}
                    {h.doc_kind === 'faq' && (
                      <span className="rounded-md bg-[var(--primary)]/12 px-1.5 py-0.5 text-[10px] font-semibold text-[var(--primary)]">
                        FAQ
                      </span>
                    )}
                    {(h.version_no ?? 0) > 0 && (
                      <span className="rounded-md bg-[var(--secondary)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--muted-foreground)] tabular-nums">
                        v{h.version_no}
                      </span>
                    )}
                    <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                      {matchTypeLabel(h.match_type)}
                    </span>
                  </div>
                  <div className="flex items-center gap-3">
                    <span className="rounded-md bg-[var(--primary)]/10 px-2.5 py-0.5 text-xs font-medium text-[var(--primary)] tabular-nums">
                      {t('wb.citationRelevance', { score: h.score.toFixed(2) })}
                    </span>
                    <button
                      type="button"
                      onClick={() => onOpenDoc(h.doc_id)}
                      className="cursor-pointer text-xs font-medium text-[var(--primary)] hover:underline"
                    >
                      {t('knowledge.subTabArticle')} →
                    </button>
                  </div>
                </div>
                {(h.applicable_scope || (h.linked_tools?.length ?? 0) > 0) && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                    {h.applicable_scope && (
                      <span className="rounded-md border border-[var(--border)] bg-[var(--secondary)] px-2 py-0.5">
                        {t('knowledge.scopeBadge', { scope: h.applicable_scope })}
                      </span>
                    )}
                    {(h.linked_tools ?? []).map((toolName) => (
                      <span
                        key={toolName}
                        className="rounded-md border border-[var(--primary)]/25 bg-[var(--primary)]/8 px-1.5 py-0.5 font-mono text-[10px] text-[var(--primary)]"
                      >
                        {toolName}
                      </span>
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
