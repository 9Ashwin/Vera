import { useState } from 'react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { cn } from '@/components/ui'
import type { KnowledgeDocKind } from '@/lib/knowledgeGovernance'
import type { KnowledgeMiningItem } from '@/lib/types'

interface KnowledgeMiningPanelProps {
  token: string
  items: KnowledgeMiningItem[]
  onRefresh: () => Promise<void>
  onNotice: (msg: string | null) => void
  onError: (msg: string | null) => void
}

export function KnowledgeMiningPanel({
  token,
  items,
  onRefresh,
  onNotice,
  onError,
}: KnowledgeMiningPanelProps) {
  const { t } = useI18n()
  const [adoptingId, setAdoptingId] = useState<string | null>(null)
  const [ignoringId, setIgnoringId] = useState<string | null>(null)
  const [adoptTitle, setAdoptTitle] = useState('')
  const [adoptDocKind, setAdoptDocKind] = useState<KnowledgeDocKind>('faq')
  const [adoptReviewNote, setAdoptReviewNote] = useState('')
  const [adoptAnswer, setAdoptAnswer] = useState('')
  const [ignoreReason, setIgnoreReason] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleOpenAdopt = (item: KnowledgeMiningItem) => {
    if (adoptingId === item.id) {
      setAdoptingId(null)
      return
    }
    setIgnoringId(null)
    setAdoptingId(item.id)
    setAdoptTitle(item.question.slice(0, 48))
    setAdoptDocKind('faq')
    setAdoptReviewNote('')
    setAdoptAnswer(`# ${item.question}\n\n## Verified Policy Response\n`)
  }

  const handleOpenIgnore = (item: KnowledgeMiningItem) => {
    if (ignoringId === item.id) {
      setIgnoringId(null)
      return
    }
    setAdoptingId(null)
    setIgnoringId(item.id)
    setIgnoreReason('')
  }

  const handlePublishAdopt = async (item: KnowledgeMiningItem) => {
    if (!adoptAnswer.trim() || submitting) return
    setSubmitting(true)
    onError(null)
    try {
      await deskApi.adoptMiningItem(token, item.id, {
        title: adoptTitle.trim() || `FAQ: ${item.question.slice(0, 28)}`,
        category: t('knowledge.catGeneral'),
        content: adoptAnswer.trim(),
        doc_kind: adoptDocKind,
        review_note: adoptReviewNote.trim() || undefined,
      })
      setAdoptingId(null)
      onNotice(t('knowledge.miningAdoptedNotice'))
      await onRefresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('knowledge.saveFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  const handleConfirmIgnore = async (item: KnowledgeMiningItem) => {
    if (submitting) return
    setSubmitting(true)
    onError(null)
    try {
      await deskApi.ignoreMiningItem(token, item.id, ignoreReason.trim())
      setIgnoringId(null)
      setIgnoreReason('')
      await onRefresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('knowledge.saveFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex-1 overflow-y-auto p-6">
      <div className="mx-auto max-w-4xl space-y-4">
        <div className="flex items-center justify-between border-b border-[var(--border)] pb-4">
          <div>
            <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('knowledge.miningTitle')}</h2>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('knowledge.miningDesc')}</p>
          </div>
          <span className="text-xs text-[var(--muted-foreground)] tabular-nums">
            {t('knowledge.miningPendingCount', {
              count: items.filter((i) => i.status === 'pending').length,
            })}
          </span>
        </div>

        {items.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-[var(--border)] py-14 text-center text-xs text-[var(--muted-foreground)]">
            {t('knowledge.miningEmpty')}
          </div>
        ) : (
          <div className="divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] bg-[var(--card)]">
            {items.map((item) => {
              const isEditing = adoptingId === item.id
              const isIgnoring = ignoringId === item.id
              return (
                <div key={item.id} className="p-4">
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span
                          className={cn(
                            'h-1.5 w-1.5 rounded-full',
                            item.status === 'pending'
                              ? 'bg-[var(--warning)]'
                              : item.status === 'adopted'
                                ? 'bg-[var(--success)]'
                                : 'bg-[var(--muted-foreground)]',
                          )}
                        />
                        <span className="text-xs font-semibold text-[var(--foreground)]">{item.question}</span>
                        <span className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[10px] text-[var(--muted-foreground)]">
                          {item.source_kind === 'thumbs_down'
                            ? t('knowledge.miningSourceDown')
                            : item.source_kind === 'handoff_gap'
                              ? t('knowledge.miningSourceGap')
                              : t('knowledge.miningSourceDeflect')}
                        </span>
                      </div>
                      {item.sample_reply && (
                        <p className="mt-1 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                          {t('knowledge.miningContext', { reply: item.sample_reply })}
                        </p>
                      )}
                      {item.status !== 'pending' && (item.reviewed_by || item.review_note) && (
                        <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[11px] text-[var(--muted-foreground)]">
                          {item.reviewed_by && (
                            <span className="rounded bg-[var(--secondary)] px-1.5 py-0.5">
                              {t('knowledge.miningReviewedBy', { reviewer: item.reviewed_by })}
                            </span>
                          )}
                          {item.review_note && <span>{item.review_note}</span>}
                        </div>
                      )}
                    </div>

                    {item.status === 'pending' ? (
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => handleOpenAdopt(item)}
                          className="cursor-pointer rounded-lg bg-[var(--primary)] px-2.5 py-1 text-[11px] font-medium text-white hover:brightness-105"
                        >
                          {isEditing ? t('knowledge.miningCollapse') : t('knowledge.miningAdopt')}
                        </button>
                        <button
                          type="button"
                          onClick={() => handleOpenIgnore(item)}
                          className="cursor-pointer rounded-lg px-2 py-1 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]/85"
                        >
                          {isIgnoring ? t('knowledge.miningCollapse') : t('knowledge.miningIgnore')}
                        </button>
                      </div>
                    ) : (
                      <span className="text-[11px] text-[var(--muted-foreground)]">
                        {item.status === 'adopted' ? t('knowledge.miningAdopted') : t('knowledge.miningIgnored')}
                      </span>
                    )}
                  </div>

                  {isEditing && (
                    <div className="mt-3 space-y-2.5 rounded-xl bg-[var(--secondary)] p-3">
                      <div className="grid grid-cols-1 gap-2 sm:grid-cols-12">
                        <input
                          value={adoptTitle}
                          onChange={(e) => setAdoptTitle(e.target.value)}
                          placeholder={t('knowledge.titleLabel')}
                          className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none sm:col-span-5"
                        />
                        <select
                          value={adoptDocKind}
                          onChange={(e) => setAdoptDocKind(e.target.value as KnowledgeDocKind)}
                          className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none sm:col-span-3"
                        >
                          <option value="rule">{t('knowledge.kindRule')}</option>
                          <option value="document">{t('knowledge.kindDocument')}</option>
                          <option value="faq">{t('knowledge.kindFaq')}</option>
                        </select>
                        <input
                          value={adoptReviewNote}
                          onChange={(e) => setAdoptReviewNote(e.target.value)}
                          placeholder={t('knowledge.miningReviewNotePlaceholder')}
                          className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none sm:col-span-4"
                        />
                      </div>
                      <textarea
                        rows={4}
                        value={adoptAnswer}
                        onChange={(e) => setAdoptAnswer(e.target.value)}
                        className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                      />
                      <div className="flex justify-end gap-2">
                        <button
                          type="button"
                          onClick={() => setAdoptingId(null)}
                          className="cursor-pointer rounded-lg px-2.5 py-1 text-xs text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
                        >
                          {t('knowledge.cancel')}
                        </button>
                        <button
                          type="button"
                          disabled={submitting || !adoptAnswer.trim()}
                          onClick={() => void handlePublishAdopt(item)}
                          className="cursor-pointer rounded-lg bg-[var(--primary)] px-3 py-1 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
                        >
                          {t('knowledge.miningPublish')}
                        </button>
                      </div>
                    </div>
                  )}

                  {isIgnoring && (
                    <div className="mt-3 flex flex-wrap items-center gap-2 rounded-xl bg-[var(--secondary)] p-3">
                      <input
                        value={ignoreReason}
                        onChange={(e) => setIgnoreReason(e.target.value)}
                        placeholder={t('knowledge.miningIgnoreReasonPlaceholder')}
                        className="min-w-[220px] flex-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                      />
                      <button
                        type="button"
                        onClick={() => setIgnoringId(null)}
                        className="cursor-pointer rounded-lg px-2.5 py-1 text-xs text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
                      >
                        {t('knowledge.cancel')}
                      </button>
                      <button
                        type="button"
                        disabled={submitting}
                        onClick={() => void handleConfirmIgnore(item)}
                        className="cursor-pointer rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1 text-xs font-medium text-[var(--foreground)] hover:bg-[var(--accent)] disabled:opacity-40"
                      >
                        {t('knowledge.miningIgnoreConfirm')}
                      </button>
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
