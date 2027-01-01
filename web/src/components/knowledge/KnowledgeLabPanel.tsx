import { useEffect, useState } from 'react'
import { AlertTriangle, FlaskConical, Search, Scissors } from 'lucide-react'
import { CalloutBanner, ModalDialog } from '@vera/ui'
import { useI18n } from '@/i18n'
import { cn } from '@/components/ui'
import {
  getRetrievalStatus,
  previewChunks,
  runSearchLab,
  type ChunkPreviewMode,
  type ChunkPreviewResponse,
  type LabHit,
  type RetrievalStatus,
  type SearchLabResponse,
} from '@/lib/api/knowledgeLabApi'

interface KnowledgeLabPanelProps {
  token: string
  open: boolean
  onClose: () => void
}

type LabDocKind = 'document' | 'rule' | 'faq'
type LabTab = 'chunks' | 'search'
type LabBranch = 'keyword' | 'vector' | 'hybrid'

export function KnowledgeLabPanel({ token, open, onClose }: KnowledgeLabPanelProps) {
  const { t } = useI18n()
  const [activeTab, setActiveTab] = useState<LabTab>('chunks')

  // Chunk preview state
  const [docTitle, setDocTitle] = useState('')
  const [docContent, setDocContent] = useState('')
  const [docKind, setDocKind] = useState<LabDocKind>('document')
  const [mode, setMode] = useState<ChunkPreviewMode>('structure')
  const [previewing, setPreviewing] = useState(false)
  const [preview, setPreview] = useState<ChunkPreviewResponse | null>(null)
  const [previewError, setPreviewError] = useState<string | null>(null)

  // Retrieval lab state
  const [query, setQuery] = useState('')
  const [category, setCategory] = useState('')
  const [topK, setTopK] = useState('5')
  const [searching, setSearching] = useState(false)
  const [searchResult, setSearchResult] = useState<SearchLabResponse | null>(null)
  const [searchError, setSearchError] = useState<string | null>(null)
  const [retrievalStatus, setRetrievalStatus] = useState<RetrievalStatus | null>(null)

  useEffect(() => {
    if (!open || !token) return
    let cancelled = false
    getRetrievalStatus(token)
      .then((status) => {
        if (!cancelled) setRetrievalStatus(status)
      })
      .catch(() => {
        // Status is advisory: if the endpoint is unavailable the lab still works
        // and search responses carry retrieval_status as a fallback.
      })
    return () => {
      cancelled = true
    }
  }, [open, token])

  const handlePreview = async (e: React.FormEvent) => {
    e.preventDefault()
    if (previewing) return
    if (!docContent.trim()) {
      setPreviewError(t('knowledge.lab.contentRequired'))
      return
    }
    setPreviewing(true)
    setPreviewError(null)
    try {
      const res = await previewChunks(token, {
        title: docTitle,
        content: docContent,
        doc_kind: docKind,
        mode,
      })
      setPreview(res)
    } catch (err: unknown) {
      setPreviewError(err instanceof Error ? err.message : t('knowledge.lab.requestFailed'))
    } finally {
      setPreviewing(false)
    }
  }

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault()
    if (searching) return
    if (!query.trim()) {
      setSearchError(t('knowledge.lab.queryRequired'))
      return
    }
    const parsed = Number.parseInt(topK, 10)
    const clampedTopK = Number.isFinite(parsed) ? Math.min(10, Math.max(1, parsed)) : 5
    setSearching(true)
    setSearchError(null)
    try {
      const res = await runSearchLab(token, {
        query: query.trim(),
        top_k: clampedTopK,
        category: category.trim(),
      })
      setSearchResult(res)
      if (res.retrieval_status) {
        setRetrievalStatus(res.retrieval_status)
      }
    } catch (err: unknown) {
      setSearchError(err instanceof Error ? err.message : t('knowledge.lab.requestFailed'))
    } finally {
      setSearching(false)
    }
  }

  const docKindLabel = (kind: string): string => {
    switch (kind) {
      case 'rule':
        return t('knowledge.lab.kindRule')
      case 'faq':
        return t('knowledge.lab.kindFaq')
      case 'document':
        return t('knowledge.lab.kindDocument')
      default:
        return kind
    }
  }

  const matchTypeLabel = (matchType: string): string => {
    switch (matchType) {
      case 'hybrid':
        return t('knowledge.lab.matchHybrid')
      case 'semantic':
        return t('knowledge.lab.matchSemantic')
      case 'keyword':
        return t('knowledge.lab.matchKeyword')
      default:
        return matchType
    }
  }

  const vectorDegraded =
    retrievalStatus?.embedding_mode === 'local_fallback' || Boolean(retrievalStatus?.vector_degraded)
  const rerankEnabled = Boolean(retrievalStatus?.rerank_enabled)
  const showDegradedNotice = Boolean(retrievalStatus) && (vectorDegraded || !rerankEnabled)
  const degradedDesc =
    vectorDegraded && !rerankEnabled
      ? t('knowledge.lab.degradedDescBoth')
      : vectorDegraded
        ? t('knowledge.lab.degradedDescEmbedding')
        : t('knowledge.lab.degradedDescRerank')

  const columns: Array<{ key: LabBranch; label: string; hits: LabHit[] }> = [
    { key: 'keyword', label: t('knowledge.lab.colKeyword'), hits: searchResult?.keyword ?? [] },
    {
      key: 'vector',
      label: vectorDegraded ? t('knowledge.lab.colVectorLocal') : t('knowledge.lab.colVector'),
      hits: searchResult?.vector ?? [],
    },
    { key: 'hybrid', label: t('knowledge.lab.colHybrid'), hits: searchResult?.hybrid ?? [] },
  ]

  const inputClass =
    'w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none'
  const labelClass = 'mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]'

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t('knowledge.lab.title')}
      description={t('knowledge.lab.desc')}
      closeLabel={t('knowledge.lab.close')}
      className="max-w-5xl p-5"
    >
      <div className="flex items-center gap-1 border-b border-[var(--border)] pb-3">
        {(
          [
            { id: 'chunks' as const, label: t('knowledge.lab.tabChunks'), icon: Scissors },
            { id: 'search' as const, label: t('knowledge.lab.tabSearch'), icon: Search },
          ] as const
        ).map((item) => {
          const Icon = item.icon
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => setActiveTab(item.id)}
              className={cn(
                'inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
                activeTab === item.id
                  ? 'bg-[var(--foreground)] text-[var(--card)]'
                  : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
              )}
            >
              <Icon className="h-3.5 w-3.5" />
              {item.label}
            </button>
          )
        })}
      </div>

      {retrievalStatus && (
        <div className="mt-3 space-y-2">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/40 px-3 py-2 text-[11px]">
            <span className="font-medium text-[var(--foreground)]">
              {t('knowledge.lab.retrievalStatusTitle')}
            </span>
            <span
              className={cn(
                'rounded-md px-1.5 py-0.5 text-[10px] font-semibold',
                vectorDegraded
                  ? 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]'
                  : 'bg-[var(--success-surface)] text-[var(--success-foreground)]',
              )}
            >
              {vectorDegraded
                ? t('knowledge.lab.embeddingLocalFallback')
                : t('knowledge.lab.embeddingRemote')}
            </span>
            <span className="font-mono text-[10.5px] text-[var(--muted-foreground)]">
              {retrievalStatus.embedding_model}
            </span>
            <span
              className={cn(
                'rounded-md px-1.5 py-0.5 text-[10px] font-semibold',
                rerankEnabled
                  ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                  : 'bg-[var(--secondary)] text-[var(--muted-foreground)]',
              )}
            >
              {rerankEnabled
                ? t('knowledge.lab.rerankEnabled', { model: retrievalStatus.rerank_model })
                : t('knowledge.lab.rerankDisabled')}
            </span>
          </div>
          {showDegradedNotice && (
            <CalloutBanner
              tone="warning"
              icon={<AlertTriangle className="h-3.5 w-3.5 text-[var(--warning-foreground)]" />}
              title={t('knowledge.lab.degradedTitle')}
              description={
                <>
                  <span>{degradedDesc}</span>
                  {vectorDegraded && (
                    <span className="mt-0.5 block">{t('knowledge.lab.reindexHint')}</span>
                  )}
                </>
              }
            />
          )}
        </div>
      )}

      {activeTab === 'chunks' ? (
        <div className="mt-4 space-y-4">
          <form onSubmit={(e) => void handlePreview(e)} className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="sm:col-span-3">
                <label className={labelClass} htmlFor="knowledge-lab-title">
                  {t('knowledge.lab.titleLabel')}
                </label>
                <input
                  id="knowledge-lab-title"
                  value={docTitle}
                  onChange={(e) => setDocTitle(e.target.value)}
                  placeholder={t('knowledge.lab.titlePlaceholder')}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={labelClass} htmlFor="knowledge-lab-kind">
                  {t('knowledge.lab.docKindLabel')}
                </label>
                <select
                  id="knowledge-lab-kind"
                  value={docKind}
                  onChange={(e) => setDocKind(e.target.value as LabDocKind)}
                  className={inputClass}
                >
                  <option value="document">{t('knowledge.lab.kindDocument')}</option>
                  <option value="rule">{t('knowledge.lab.kindRule')}</option>
                  <option value="faq">{t('knowledge.lab.kindFaq')}</option>
                </select>
              </div>
              <div>
                <label className={labelClass} htmlFor="knowledge-lab-mode">
                  {t('knowledge.lab.modeLabel')}
                </label>
                <select
                  id="knowledge-lab-mode"
                  value={mode}
                  onChange={(e) => setMode(e.target.value as ChunkPreviewMode)}
                  className={inputClass}
                >
                  <option value="structure">{t('knowledge.lab.modeStructure')}</option>
                  <option value="fixed">{t('knowledge.lab.modeFixed')}</option>
                </select>
              </div>
            </div>
            <div>
              <label className={labelClass} htmlFor="knowledge-lab-content">
                {t('knowledge.lab.contentLabel')}
              </label>
              <textarea
                id="knowledge-lab-content"
                value={docContent}
                onChange={(e) => setDocContent(e.target.value)}
                rows={7}
                placeholder={t('knowledge.lab.contentPlaceholder')}
                className={cn(inputClass, 'resize-y font-mono leading-relaxed')}
              />
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] text-rose-600">{previewError}</span>
              <button
                type="submit"
                disabled={previewing}
                className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-xs font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-50"
              >
                <Scissors className="h-3.5 w-3.5" />
                {previewing ? t('knowledge.lab.generating') : t('knowledge.lab.generate')}
              </button>
            </div>
          </form>

          {preview ? (
            <div className="space-y-2">
              <div className="flex items-center justify-between text-[11px] text-[var(--muted-foreground)]">
                <span className="tabular-nums">
                  {t('knowledge.lab.totalSummary', {
                    chunks: preview.total_chunks,
                    runes: preview.total_runes,
                  })}
                </span>
              </div>
              {preview.chunks.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[var(--border)] py-8 text-center text-xs text-[var(--muted-foreground)]">
                  {t('knowledge.lab.colEmpty')}
                </div>
              ) : (
                <div className="max-h-[42vh] space-y-2 overflow-y-auto pr-1">
                  {preview.chunks.map((chunk) => (
                    <div
                      key={chunk.index}
                      className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="text-xs font-semibold text-[var(--foreground)]">
                          {t('knowledge.lab.chunkTitle', { index: chunk.index + 1 })}
                        </span>
                        <span className="text-[10px] text-[var(--muted-foreground)] tabular-nums">
                          {t('knowledge.lab.chunkMeta', {
                            runes: chunk.rune_count,
                            tokens: chunk.approx_tokens,
                          })}
                        </span>
                      </div>
                      <pre className="mt-2 max-h-40 overflow-y-auto whitespace-pre-wrap break-words rounded-lg bg-[var(--card)] p-2.5 font-mono text-[11px] leading-relaxed text-[var(--foreground)]">
                        {chunk.content}
                      </pre>
                    </div>
                  ))}
                </div>
              )}
            </div>
          ) : (
            <div className="rounded-xl border border-dashed border-[var(--border)] py-8 text-center text-xs text-[var(--muted-foreground)]">
              {t('knowledge.lab.previewEmpty')}
            </div>
          )}
        </div>
      ) : (
        <div className="mt-4 space-y-4">
          <form onSubmit={(e) => void handleSearch(e)} className="space-y-3">
            <div className="grid gap-3 sm:grid-cols-[1fr_180px_130px]">
              <div>
                <label className={labelClass} htmlFor="knowledge-lab-query">
                  {t('knowledge.lab.queryLabel')}
                </label>
                <input
                  id="knowledge-lab-query"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('knowledge.lab.queryPlaceholder')}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={labelClass} htmlFor="knowledge-lab-category">
                  {t('knowledge.lab.categoryLabel')}
                </label>
                <input
                  id="knowledge-lab-category"
                  value={category}
                  onChange={(e) => setCategory(e.target.value)}
                  placeholder={t('knowledge.lab.categoryPlaceholder')}
                  className={inputClass}
                />
              </div>
              <div>
                <label className={labelClass} htmlFor="knowledge-lab-topk">
                  {t('knowledge.lab.topKLabel')}
                </label>
                <input
                  id="knowledge-lab-topk"
                  type="number"
                  min={1}
                  max={10}
                  value={topK}
                  onChange={(e) => setTopK(e.target.value)}
                  className={inputClass}
                />
              </div>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] text-rose-600">{searchError}</span>
              <button
                type="submit"
                disabled={searching}
                className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-xs font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-50"
              >
                <FlaskConical className="h-3.5 w-3.5" />
                {searching ? t('knowledge.lab.running') : t('knowledge.lab.run')}
              </button>
            </div>
          </form>

          {searchResult ? (
            <div className="grid gap-3 md:grid-cols-3">
              {columns.map((col) => (
                <div
                  key={col.key}
                  className="flex min-w-0 flex-col rounded-xl border border-[var(--border)] bg-[var(--card)]"
                >
                  <div className="flex items-center justify-between border-b border-[var(--border)] px-3 py-2">
                    <span className="text-xs font-semibold text-[var(--foreground)]">{col.label}</span>
                    <span className="text-[10px] text-[var(--muted-foreground)] tabular-nums">
                      {t('knowledge.lab.latency', { ms: searchResult.latency_ms?.[col.key] ?? 0 })}
                    </span>
                  </div>
                  <div className="max-h-[46vh] space-y-2 overflow-y-auto p-2.5">
                    {col.hits.length === 0 ? (
                      <div className="py-8 text-center text-xs text-[var(--muted-foreground)]">
                        {t('knowledge.lab.colEmpty')}
                      </div>
                    ) : (
                      col.hits.map((hit, idx) => (
                        <div
                          key={`${hit.chunk_id}-${idx}`}
                          className="rounded-lg border border-[var(--border)] bg-[var(--secondary)] p-2.5"
                        >
                          <div className="flex items-start justify-between gap-2">
                            <span className="line-clamp-2 text-xs font-semibold text-[var(--foreground)]">
                              {hit.title}
                            </span>
                            <span
                              title={t('knowledge.lab.score', { score: hit.score.toFixed(3) })}
                              className="shrink-0 rounded bg-[var(--primary)]/10 px-1.5 py-0.5 text-[10px] font-medium text-[var(--primary)] tabular-nums"
                            >
                              {hit.score.toFixed(3)}
                            </span>
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[10px] text-[var(--muted-foreground)]">
                            {hit.slug ? <span className="font-mono">{hit.slug}</span> : null}
                            {hit.category ? (
                              <span className="rounded bg-[var(--accent)] px-1.5 py-0.5">
                                {hit.category}
                              </span>
                            ) : null}
                            {hit.doc_kind ? <span>{docKindLabel(hit.doc_kind)}</span> : null}
                            {hit.match_type ? <span>{matchTypeLabel(hit.match_type)}</span> : null}
                          </div>
                          <p className="mt-1.5 line-clamp-4 whitespace-pre-wrap break-words text-[11px] leading-relaxed text-[var(--muted-foreground)]">
                            {hit.content}
                          </p>
                        </div>
                      ))
                    )}
                  </div>
                </div>
              ))}
            </div>
          ) : (
            <div className="rounded-xl border border-dashed border-[var(--border)] py-8 text-center text-xs text-[var(--muted-foreground)]">
              {t('knowledge.lab.searchEmpty')}
            </div>
          )}
        </div>
      )}
    </ModalDialog>
  )
}
