import { useCallback, useEffect, useMemo, useState } from 'react'
import { FlaskConical, Loader2, Play, RotateCcw } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { EvalRun, PromptExperiment } from '@/lib/types'
import { formatTime } from '@/components/ui'

interface EvalPromptOptimizationPanelProps {
  token: string
  activeDatasetId: string
  runs: EvalRun[]
  onNotice: (msg: string) => void
  onRunsChanged: () => Promise<void>
}

const VERDICT_STYLE: Record<string, string> = {
  PROMOTE: 'bg-emerald-50 text-[#0F7B55] border-emerald-200',
  RETEST: 'bg-amber-50 text-[#B45309] border-amber-200',
  REJECT: 'bg-rose-50 text-[#C82838] border-rose-200',
  PENDING: 'bg-[#EEF1F4] text-[#4A5A60] border-[rgba(16,27,30,0.12)]',
}

const STATUS_STYLE: Record<string, string> = {
  draft: 'bg-[#EEF1F4] text-[#4A5A60]',
  validated: 'bg-sky-50 text-sky-700',
  approved: 'bg-indigo-50 text-indigo-700',
  promoted: 'bg-emerald-50 text-[#0F7B55]',
  rejected: 'bg-rose-50 text-[#C82838]',
  rolled_back: 'bg-amber-50 text-[#B45309]',
}

function metricSummary(
  exp: PromptExperiment,
  t: ReturnType<typeof useI18n>['t'],
): string {
  const b = exp.baseline_metrics
  const c = exp.candidate_metrics
  if (!b && !c) return ''
  const fmt = (key: 'evals.optBaselineMetrics' | 'evals.optCandidateMetrics', m?: typeof b) =>
    m
      ? t(key, {
          score: m.avg_score.toFixed(1),
          passed: m.pass_count,
          sample: m.sample_count,
          critical: m.critical_failures,
        })
      : t(key, { score: '—', passed: '—', sample: '—', critical: '—' })
  return `${fmt('evals.optBaselineMetrics', b)}  →  ${fmt('evals.optCandidateMetrics', c)}`
}

export function EvalPromptOptimizationPanel({
  token,
  activeDatasetId,
  runs,
  onNotice,
  onRunsChanged,
}: EvalPromptOptimizationPanelProps) {
  const { t } = useI18n()
  const [experiments, setExperiments] = useState<PromptExperiment[]>([])
  const [loading, setLoading] = useState(false)
  const [busy, setBusy] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [baselineRunId, setBaselineRunId] = useState('')
  const [candidateName, setCandidateName] = useState('')
  const [objective, setObjective] = useState('')
  const [candidatePrompt, setCandidatePrompt] = useState('')
  const [judgeEnabled, setJudgeEnabled] = useState(false)

  const datasetRuns = useMemo(
    () => runs.filter((r) => !activeDatasetId || r.dataset_id === activeDatasetId),
    [runs, activeDatasetId],
  )

  useEffect(() => {
    if (!baselineRunId && datasetRuns.length > 0) {
      setBaselineRunId(datasetRuns[0].id)
    }
  }, [baselineRunId, datasetRuns])

  const refresh = useCallback(async () => {
    if (!token) return
    setLoading(true)
    try {
      setExperiments(await deskApi.listPromptOptimizations(token))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setLoading(false)
    }
  }, [token])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const runOptimize = async () => {
    if (!activeDatasetId) {
      setError(t('evals.optNeedDataset'))
      return
    }
    setBusy('create')
    setError(null)
    try {
      const res = await deskApi.optimizePrompt(token, {
        dataset_id: activeDatasetId,
        baseline_run_id: baselineRunId || undefined,
        candidate_name: candidateName.trim() || undefined,
        objective: objective.trim() || undefined,
        candidate_prompt: candidatePrompt.trim() || undefined,
        judge_enabled: judgeEnabled,
        trials: 1,
      })
      const verdict = res.experiment.verdict || 'PENDING'
      onNotice(t('evals.optCreatedNotice', { verdict, badcases: res.badcases }))
      await refresh()
      await onRunsChanged()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(null)
    }
  }

  const act = async (id: string, kind: 'approve' | 'reject' | 'promote' | 'rollback') => {
    setBusy(`${kind}:${id}`)
    setError(null)
    try {
      if (kind === 'approve') await deskApi.reviewPromptOptimization(token, id, true)
      if (kind === 'reject') await deskApi.reviewPromptOptimization(token, id, false)
      if (kind === 'promote') await deskApi.promotePromptOptimization(token, id)
      if (kind === 'rollback') await deskApi.rollbackPromptOptimization(token, id)
      await refresh()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(null)
    }
  }

  const inputCls =
    'w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 py-2 text-xs text-[var(--foreground)] outline-none focus:border-[var(--primary)]'

  return (
    <div className="mx-auto max-w-5xl space-y-5">
      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="border-b border-[var(--border)] pb-3.5">
          <h2 className="flex items-center gap-1.5 text-[14px] font-semibold text-[var(--foreground)]">
            <FlaskConical className="h-4 w-4 text-[var(--primary)]" />
            {t('evals.optTitle')}
          </h2>
          <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('evals.optDesc')}</p>
        </div>

        {error && (
          <p className="mt-3 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-[#C82838]">
            {error}
          </p>
        )}

        <div className="mt-4 grid gap-3 md:grid-cols-2">
          <label className="space-y-1 text-[11px] text-[var(--muted-foreground)]">
            <span>{t('evals.optBaselineRun')}</span>
            <select
              value={baselineRunId}
              onChange={(e) => setBaselineRunId(e.target.value)}
              className={inputCls}
            >
              <option value="">{t('evals.optBaselineAuto')}</option>
              {datasetRuns.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.candidate_name || r.id.slice(0, 8)} · {formatTime(r.created_at)}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1 text-[11px] text-[var(--muted-foreground)]">
            <span>{t('evals.optCandidateName')}</span>
            <input
              value={candidateName}
              onChange={(e) => setCandidateName(e.target.value)}
              placeholder={t('evals.optCandidateNamePlaceholder')}
              className={inputCls}
            />
          </label>
        </div>

        <label className="mt-3 block space-y-1 text-[11px] text-[var(--muted-foreground)]">
          <span>{t('evals.optObjective')}</span>
          <input
            value={objective}
            onChange={(e) => setObjective(e.target.value)}
            placeholder={t('evals.optObjectivePlaceholder')}
            className={inputCls}
          />
        </label>

        <label className="mt-3 block space-y-1 text-[11px] text-[var(--muted-foreground)]">
          <span>{t('evals.optCandidatePrompt')}</span>
          <textarea
            value={candidatePrompt}
            onChange={(e) => setCandidatePrompt(e.target.value)}
            rows={4}
            placeholder={t('evals.optCandidatePromptPlaceholder')}
            className={inputCls}
          />
        </label>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
          <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--foreground)]/85">
            <input
              type="checkbox"
              checked={judgeEnabled}
              onChange={(e) => setJudgeEnabled(e.target.checked)}
            />
            {t('evals.optJudgeLabel')}
          </label>
          <button
            type="button"
            disabled={busy !== null || !activeDatasetId}
            onClick={() => void runOptimize()}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-3.5 py-2 text-xs font-medium text-[var(--primary-foreground)] hover:opacity-90 disabled:opacity-50"
          >
            {busy === 'create' ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Play className="h-3.5 w-3.5" />
            )}
            {t('evals.optRunBtn')}
          </button>
        </div>
      </section>

      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="flex items-center justify-between border-b border-[var(--border)] pb-3">
          <h3 className="text-[13px] font-semibold text-[var(--foreground)]">
            {t('evals.optHistoryTitle')}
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

        {experiments.length === 0 ? (
          <div className="mt-4 rounded-xl border border-dashed border-[var(--input)] p-8 text-center text-xs text-[var(--muted-foreground)]">
            {t('evals.optEmpty')}
          </div>
        ) : (
          <div className="mt-3 space-y-3">
            {experiments.map((exp) => (
              <div
                key={exp.id}
                className="rounded-xl border border-[var(--border)] bg-[var(--background)] p-3.5"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <span
                    className={`rounded-md border px-1.5 py-0.5 text-[10px] font-semibold ${
                      VERDICT_STYLE[exp.verdict || 'PENDING'] || VERDICT_STYLE.PENDING
                    }`}
                  >
                    {exp.verdict || 'PENDING'}
                  </span>
                  <span
                    className={`rounded-md px-1.5 py-0.5 text-[10px] font-medium ${
                      STATUS_STYLE[exp.status] || STATUS_STYLE.draft
                    }`}
                  >
                    {exp.status}
                  </span>
                  <span className="font-mono text-[11px] text-[var(--muted-foreground)]">
                    {exp.id}
                  </span>
                  <span className="ml-auto text-[11px] text-[var(--muted-foreground)]">
                    {formatTime(exp.updated_at)}
                  </span>
                </div>
                {exp.objective && (
                  <p className="mt-2 text-xs text-[var(--foreground)]">{exp.objective}</p>
                )}
                <p className="mt-1.5 font-mono text-[10px] text-[var(--muted-foreground)]">
                  {t('evals.optBaselineHash', { hash: exp.baseline.sha256.slice(0, 12) || '—' })} ·{' '}
                  {t('evals.optCandidateHash', { hash: exp.candidate.sha256.slice(0, 12) || '—' })}
                </p>
                {metricSummary(exp, t) && (
                  <p className="mt-1 text-[11px] tabular-nums text-[var(--foreground)]/80">
                    {metricSummary(exp, t)}
                  </p>
                )}
                {exp.verdict_reason && (
                  <p className="mt-1 text-[11px] text-[var(--muted-foreground)]">
                    {exp.verdict_reason}
                  </p>
                )}
                <div className="mt-2.5 flex flex-wrap gap-2">
                  {exp.status === 'validated' && exp.verdict === 'PROMOTE' && (
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'approve')}
                      className="cursor-pointer rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-[11px] font-medium text-[#0F7B55] hover:bg-emerald-100 disabled:opacity-50"
                    >
                      {busy === `approve:${exp.id}` ? '…' : t('evals.optApprove')}
                    </button>
                  )}
                  {exp.status === 'validated' && (
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'reject')}
                      className="cursor-pointer rounded-lg border border-rose-200 bg-rose-50 px-2.5 py-1 text-[11px] font-medium text-[#C82838] hover:bg-rose-100 disabled:opacity-50"
                    >
                      {busy === `reject:${exp.id}` ? '…' : t('evals.optReject')}
                    </button>
                  )}
                  {exp.status === 'approved' && (
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'promote')}
                      className="cursor-pointer rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-[11px] font-medium text-indigo-700 hover:bg-indigo-100 disabled:opacity-50"
                    >
                      {busy === `promote:${exp.id}` ? '…' : t('evals.optPromote')}
                    </button>
                  )}
                  {exp.status === 'promoted' && (
                    <button
                      type="button"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'rollback')}
                      className="cursor-pointer rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-1 text-[11px] font-medium text-[#B45309] hover:bg-amber-100 disabled:opacity-50"
                    >
                      {busy === `rollback:${exp.id}` ? '…' : t('evals.optRollback')}
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  )
}
