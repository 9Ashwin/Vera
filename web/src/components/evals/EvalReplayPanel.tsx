import { useEffect, useState } from 'react'
import { Loader2, Play } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatToolLabel } from '@/lib/labels'
import type { EvalReplayResponse } from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn } from '@/components/ui'

interface EvalReplayPanelProps {
  token: string
  initialConversationId: string
  onNotice: (msg: string | null) => void
}

export function EvalReplayPanel({ token, initialConversationId, onNotice }: EvalReplayPanelProps) {
  const { locale, t } = useI18n()
  const [replayConvId, setReplayConvId] = useState(initialConversationId)
  const [replayPrompt, setReplayPrompt] = useState('')
  const [replayProfileSlug, setReplayProfileSlug] = useState('')
  const [replayMaxTurns, setReplayMaxTurns] = useState(5)
  const [replayBusy, setReplayBusy] = useState(false)
  const [replayResult, setReplayResult] = useState<EvalReplayResponse | null>(null)

  useEffect(() => {
    if (initialConversationId) {
      setReplayConvId(initialConversationId)
    }
  }, [initialConversationId])

  const handleSafeReplay = async () => {
    if (!token || !replayConvId.trim() || replayBusy) return
    setReplayBusy(true)
    onNotice(null)
    try {
      const res = await deskApi.replayEvalConversation(token, {
        conversation_id: replayConvId.trim(),
        candidate_prompt: replayPrompt.trim() || undefined,
        candidate_profile_slug: replayProfileSlug.trim() || undefined,
        max_turns: Math.max(1, Math.min(20, Number(replayMaxTurns) || 5)),
      })
      setReplayResult(res)
    } catch (e: unknown) {
      onNotice(e instanceof Error ? e.message : t('evals.replayFailedNotice'))
    } finally {
      setReplayBusy(false)
    }
  }

  return (
    <div className="mx-auto max-w-5xl space-y-5 px-4 py-6 sm:px-6">
      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="flex flex-wrap items-start justify-between gap-2 border-b border-[var(--border)] pb-3">
          <div>
            <h2 className="text-[14px] font-semibold text-[var(--foreground)]">{t('evals.replayTitle')}</h2>
            <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('evals.replayDesc')}</p>
          </div>
          <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700">
            {t('evals.replayZeroSideEffectsBadge')}
          </span>
        </div>

        <div className="mt-4 grid gap-3 sm:grid-cols-3">
          <div className="sm:col-span-2">
            <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
              {t('evals.replayConvIdLabel')}
            </label>
            <input
              value={replayConvId}
              onChange={(e) => setReplayConvId(e.target.value)}
              placeholder={t('evals.replayConvIdPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 font-mono text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                {t('evals.replayProfileLabel')}
              </label>
              <input
                value={replayProfileSlug}
                onChange={(e) => setReplayProfileSlug(e.target.value)}
                placeholder="after-sales-specialist"
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                {t('evals.replayMaxTurnsLabel')}
              </label>
              <input
                type="number"
                min={1}
                max={20}
                value={replayMaxTurns}
                onChange={(e) => setReplayMaxTurns(Number(e.target.value) || 5)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
          </div>
        </div>

        <div className="mt-3">
          <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
            {t('evals.replayPromptLabel')}
          </label>
          <textarea
            rows={3}
            value={replayPrompt}
            onChange={(e) => setReplayPrompt(e.target.value)}
            placeholder={t('evals.promptOverridePlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs focus:border-[var(--ring)] focus:outline-none"
          />
        </div>

        <div className="mt-3 flex justify-end">
          <button
            type="button"
            disabled={!replayConvId.trim() || replayBusy}
            onClick={() => void handleSafeReplay()}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-4 py-2 text-xs font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-40"
          >
            {replayBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
            {replayBusy ? t('evals.replayingBtn') : t('evals.replayRunBtn')}
          </button>
        </div>
      </section>

      {replayResult && (
        <div className="space-y-3">
          <div className="grid grid-cols-3 gap-3 rounded-2xl border border-[var(--border)] bg-[var(--card)] px-4 py-3 text-xs">
            <div>
              <div className="text-[var(--muted-foreground)]">{t('evals.replaySummaryTurns')}</div>
              <div className="mt-0.5 text-base font-semibold text-[var(--foreground)] tabular-nums">
                {replayResult.summary.total_turns}
              </div>
            </div>
            <div>
              <div className="text-[var(--muted-foreground)]">{t('evals.replaySummaryChanged')}</div>
              <div className="mt-0.5 text-base font-semibold text-[var(--primary)] tabular-nums">
                {replayResult.summary.changed_turns}
              </div>
            </div>
            <div>
              <div className="text-[var(--muted-foreground)]">{t('evals.replaySummarySimulated')}</div>
              <div className="mt-0.5 text-base font-semibold text-amber-700 tabular-nums">
                {replayResult.summary.simulated_tools}
              </div>
            </div>
          </div>

          {replayResult.turns.map((turn) => (
            <div
              key={turn.turn_index}
              className="space-y-3 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-semibold text-[var(--foreground)]">
                  #{turn.turn_index} · {turn.visitor_message}
                </span>
                <div className="flex items-center gap-1.5">
                  {turn.simulated_write_tools.map((tool, i) => (
                    <span
                      key={`${tool.tool_name}-${i}`}
                      className="rounded-full bg-amber-50 px-2 py-0.5 font-mono text-[11px] font-medium text-amber-800"
                    >
                      {t('evals.replaySimulatedTag', { name: formatToolLabel(tool.tool_name, locale) })}
                    </span>
                  ))}
                  <span
                    className={cn(
                      'rounded px-2 py-0.5 text-[11px] font-medium',
                      turn.changed ? 'bg-sky-50 text-sky-700' : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                    )}
                  >
                    {turn.changed ? t('evals.replayChangedBadge') : t('evals.replayUnchangedBadge')}
                  </span>
                </div>
              </div>

              <div className="grid gap-3 md:grid-cols-2">
                <div className="rounded-xl border border-[var(--border)] bg-[var(--background)] p-3">
                  <div className="mb-1.5 text-[11px] font-semibold text-[var(--muted-foreground)]">
                    {t('evals.replayOriginalCol')}
                  </div>
                  <MarkdownBody content={turn.original_assistant || t('evals.emptyReply')} />
                </div>
                <div className="rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/5 p-3">
                  <div className="mb-1.5 text-[11px] font-semibold text-[var(--primary)]">
                    {t('evals.replayCandidateCol')}
                  </div>
                  <MarkdownBody content={turn.replay_assistant || t('evals.emptyReply')} />
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
