import { useCallback, useEffect, useState } from 'react'
import { Loader2, Play, RotateCcw, SearchCheck } from 'lucide-react'
import { Badge, Button, type StatusTone } from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { EvalRun, JudgeInvestigationReport } from '@/lib/types'
import { formatTime } from '@/components/ui'

interface EvalJudgePanelProps {
  token: string
  runs: EvalRun[]
  onNotice: (msg: string) => void
}

const HYP_TONE: Record<string, StatusTone> = {
  verified: 'success',
  supported: 'info',
  refuted: 'warning',
  pending: 'neutral',
}

export function EvalJudgePanel({ token, runs, onNotice }: EvalJudgePanelProps) {
  const { t } = useI18n()
  const [reports, setReports] = useState<JudgeInvestigationReport[]>([])
  const [loading, setLoading] = useState(false)
  const [running, setRunning] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [evalRunId, setEvalRunId] = useState('')
  const [conversationId, setConversationId] = useState('')
  const [caseKey, setCaseKey] = useState('')
  const [runCounterfactual, setRunCounterfactual] = useState(true)

  useEffect(() => {
    if (!evalRunId && runs.length > 0 && !conversationId) {
      setEvalRunId(runs[0].id)
    }
  }, [evalRunId, runs, conversationId])

  const refresh = useCallback(async () => {
    if (!token) return
    setLoading(true)
    try {
      setReports(await deskApi.listJudgeInvestigations(token))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleRun = async () => {
    const trimmedConv = conversationId.trim()
    const trimmedRun = evalRunId.trim()
    if (!trimmedConv && !trimmedRun) {
      setError(t('evals.judgeNeedTarget'))
      return
    }
    setRunning(true)
    setError(null)
    try {
      const rep = await deskApi.runJudgeInvestigation(token, {
        conversation_id: trimmedConv || undefined,
        eval_run_id: trimmedRun || undefined,
        case_key: caseKey.trim() || undefined,
        run_counterfactual: runCounterfactual,
      })
      onNotice(rep.primary_summary)
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  const inputCls =
    'w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 py-2 text-xs text-[var(--foreground)] outline-none focus:border-[var(--primary)]'

  return (
    <div className="mx-auto max-w-5xl space-y-5">
      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="border-b border-[var(--border)] pb-3.5">
          <h2 className="flex items-center gap-1.5 text-[14px] font-semibold text-[var(--foreground)]">
            <SearchCheck className="h-4 w-4 text-[var(--foreground)]" />
            {t('evals.judgeTitle')}
          </h2>
          <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('evals.judgeDesc')}</p>
        </div>

        {error && (
          <p className="mt-3 rounded-lg border border-[var(--error-border)] bg-[var(--error-surface)] px-3 py-2 text-xs text-[var(--error-foreground)]">
            {error}
          </p>
        )}

        <div className="mt-4 grid gap-3 md:grid-cols-3">
          <label className="space-y-1 text-[11px] text-[var(--muted-foreground)]">
            <span>{t('evals.judgeEvalRunLabel')}</span>
            <select
              value={evalRunId}
              onChange={(e) => setEvalRunId(e.target.value)}
              className={inputCls}
            >
              <option value="">{t('evals.judgeNoEvalRun')}</option>
              {runs.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.candidate_name || r.id.slice(0, 8)} · {r.avg_score.toFixed(1)}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1 text-[11px] text-[var(--muted-foreground)]">
            <span>{t('evals.judgeConversationLabel')}</span>
            <input
              value={conversationId}
              onChange={(e) => setConversationId(e.target.value)}
              placeholder="UUID (optional)"
              className={inputCls}
            />
          </label>
          <label className="space-y-1 text-[11px] text-[var(--muted-foreground)]">
            <span>{t('evals.judgeCaseKeyLabel')}</span>
            <input
              value={caseKey}
              onChange={(e) => setCaseKey(e.target.value)}
              placeholder={t('evals.judgeCaseKeyPlaceholder')}
              className={inputCls}
            />
          </label>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--foreground)]/85">
            <input
              type="checkbox"
              checked={runCounterfactual}
              onChange={(e) => setRunCounterfactual(e.target.checked)}
            />
            {t('evals.judgeCounterfactualToggle')}
          </label>
          <Button variant="primary" size="sm" disabled={running} onClick={() => void handleRun()}>
            {running ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
            {t('evals.judgeRunBtn')}
          </Button>
        </div>
      </section>

      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="flex items-center justify-between border-b border-[var(--border)] pb-3">
          <h3 className="text-[13px] font-semibold text-[var(--foreground)]">
            {t('evals.judgeHistoryTitle')}
          </h3>
          <button
            type="button"
            onClick={() => void refresh()}
            className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] text-[var(--foreground)] hover:bg-[var(--secondary)]"
          >
            {loading ? <Loader2 className="h-3 w-3 animate-spin" /> : <RotateCcw className="h-3 w-3" />}
            {t('evals.optRefresh')}
          </button>
        </div>

        {reports.length === 0 ? (
          <div className="mt-4 rounded-xl border border-dashed border-[var(--input)] p-8 text-center text-xs text-[var(--muted-foreground)]">
            {t('evals.judgeEmpty')}
          </div>
        ) : (
          <div className="mt-3 space-y-4">
            {reports.map((rep) => (
              <div
                key={rep.id}
                className="rounded-xl border border-[var(--border)] bg-[var(--background)] p-4"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <Badge tone={rep.verified_bucket ? 'success' : 'neutral'} size="sm" mono>
                    {rep.verified_bucket || t('evals.judgeUnverified')}
                  </Badge>
                  <span className="font-mono text-[11px] text-[var(--muted-foreground)]">
                    {rep.id.slice(0, 8)}
                  </span>
                  <span className="ml-auto text-[11px] text-[var(--muted-foreground)]">
                    {formatTime(rep.created_at)}
                  </span>
                </div>
                <p className="mt-2 text-xs font-medium text-[var(--foreground)]">{rep.primary_summary}</p>
                <p className="mt-1 text-[11px] text-[var(--muted-foreground)]">{rep.recommended_action}</p>

                <div className="mt-3 flex flex-wrap gap-1.5">
                  {rep.stages.map((st) => (
                    <Badge
                      key={st.name}
                      tone={st.status === 'done' ? 'outline' : 'neutral'}
                      size="sm"
                      mono
                    >
                      {st.name} · {st.duration_ms}ms
                    </Badge>
                  ))}
                </div>

                {rep.hypotheses.length > 0 && (
                  <div className="mt-3 space-y-2 border-t border-[var(--border)] pt-3">
                    {rep.hypotheses.map((h) => (
                      <div key={h.id} className="rounded-lg bg-[var(--secondary)] p-3 text-xs">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge tone={HYP_TONE[h.status] || 'neutral'} size="sm" mono>
                            {h.status}
                          </Badge>
                          <Badge tone="outline" size="sm" mono>
                            {h.bucket}
                          </Badge>
                          <span className="font-medium text-[var(--foreground)]">{h.title}</span>
                          {h.evidence_ids.map((eid) => (
                            <Badge key={eid} tone="neutral" size="sm" mono>
                              {eid}
                            </Badge>
                          ))}
                          {(h.stripped_citations ?? 0) > 0 && (
                            <Badge tone="warning" size="sm">
                              {t('evals.judgeStripped', { count: h.stripped_citations ?? 0 })}
                            </Badge>
                          )}
                        </div>
                        <p className="mt-1.5 text-[11px] text-[var(--muted-foreground)]">{h.rationale}</p>
                        {h.verification?.attempted && (
                          <div className="mt-2 border-t border-[var(--border)] pt-2 text-[11px] text-[var(--foreground)]/85">
                            <span className="font-medium">{t('evals.judgeCounterfactualResult')}:</span>{' '}
                            <span>{h.verification.reason}</span>
                            {h.verification.variable_changed && (
                              <span className="ml-2 font-mono text-[10px] text-[var(--muted-foreground)]">
                                ({h.verification.variable_changed})
                              </span>
                            )}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
