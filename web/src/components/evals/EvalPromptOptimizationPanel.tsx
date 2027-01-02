import { useCallback, useEffect, useMemo, useState } from 'react'
import { FlaskConical, Loader2, Play, RotateCcw } from 'lucide-react'
import { Badge, Button, type StatusTone } from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { EvalRun, OnlineABReport, PromptExperiment } from '@/lib/types'
import { formatTime } from '@/components/ui'

interface EvalPromptOptimizationPanelProps {
  token: string
  activeDatasetId: string
  runs: EvalRun[]
  onNotice: (msg: string) => void
  onRunsChanged: () => Promise<void>
}

const VERDICT_TONE: Record<string, StatusTone> = {
  PROMOTE: 'success',
  RETEST: 'warning',
  REJECT: 'danger',
  PENDING: 'neutral',
}

const STATUS_TONE: Record<string, StatusTone> = {
  draft: 'neutral',
  validated: 'outline',
  approved: 'info',
  experiment_running: 'info',
  promoted: 'success',
  rejected: 'danger',
  rolled_back: 'warning',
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
  const [abReports, setAbReports] = useState<Record<string, OnlineABReport>>({})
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

  const act = async (id: string, kind: 'approve' | 'reject' | 'promote' | 'rollback' | 'start-ab' | 'stop-ab' | 'ab-report') => {
    setBusy(`${kind}:${id}`)
    setError(null)
    try {
      if (kind === 'approve') await deskApi.reviewPromptOptimization(token, id, true)
      if (kind === 'reject') await deskApi.reviewPromptOptimization(token, id, false)
      if (kind === 'promote') await deskApi.promotePromptOptimization(token, id)
      if (kind === 'rollback') await deskApi.rollbackPromptOptimization(token, id)
      if (kind === 'start-ab') await deskApi.startPromptOnlineAB(token, id)
      if (kind === 'stop-ab') await deskApi.stopPromptOnlineAB(token, id)
      if (kind === 'ab-report') {
        const rep = await deskApi.getPromptOnlineABReport(token, id)
        setAbReports((prev) => ({ ...prev, [id]: rep }))
        return
      }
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
          <p className="mt-3 rounded-lg border border-[var(--error-border)] bg-[var(--error-surface)] px-3 py-2 text-xs text-[var(--error-foreground)]">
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
          <Button
            variant="primary"
            size="sm"
            disabled={busy !== null || !activeDatasetId}
            onClick={() => void runOptimize()}
          >
            {busy === 'create' ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Play className="h-3.5 w-3.5" />
            )}
            {t('evals.optRunBtn')}
          </Button>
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
                  <Badge tone={VERDICT_TONE[exp.verdict || 'PENDING'] || 'neutral'} size="sm" mono>
                    {exp.verdict || 'PENDING'}
                  </Badge>
                  <Badge tone={STATUS_TONE[exp.status] || 'neutral'} size="sm">
                    {exp.status}
                  </Badge>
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
                    <Button
                      variant="primary"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'approve')}
                    >
                      {busy === `approve:${exp.id}` ? '…' : t('evals.optApprove')}
                    </Button>
                  )}
                  {exp.status === 'validated' && (
                    <Button
                      variant="danger-outline"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'reject')}
                    >
                      {busy === `reject:${exp.id}` ? '…' : t('evals.optReject')}
                    </Button>
                  )}
                  {exp.status === 'approved' && (
                    <Button
                      variant="brand"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'promote')}
                    >
                      {busy === `promote:${exp.id}` ? '…' : t('evals.optPromote')}
                    </Button>
                  )}
                  {(exp.status === 'validated' || exp.status === 'approved') && exp.verdict === 'PROMOTE' && (
                    <Button
                      variant="secondary"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'start-ab')}
                    >
                      {busy === `start-ab:${exp.id}` ? '…' : t('evals.optStartAB')}
                    </Button>
                  )}
                  {exp.status === 'experiment_running' && (
                    <Button
                      variant="secondary"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'stop-ab')}
                    >
                      {busy === `stop-ab:${exp.id}` ? '…' : t('evals.optStopAB')}
                    </Button>
                  )}
                  {(exp.status === 'experiment_running' || exp.status === 'promoted' || exp.status === 'approved' || exp.status === 'validated') && (
                    <Button
                      variant="ghost"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'ab-report')}
                    >
                      {busy === `ab-report:${exp.id}` ? '…' : t('evals.optViewABReport')}
                    </Button>
                  )}
                  {exp.status === 'promoted' && (
                    <Button
                      variant="secondary"
                      size="xs"
                      disabled={busy !== null}
                      onClick={() => void act(exp.id, 'rollback')}
                    >
                      {busy === `rollback:${exp.id}` ? '…' : t('evals.optRollback')}
                    </Button>
                  )}
                </div>
                {abReports[exp.id] && (
                  <div className="mt-2.5 rounded-lg bg-[var(--secondary)] p-2.5 text-[11px] tabular-nums text-[var(--foreground)]/85">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge
                        tone={
                          abReports[exp.id].recommended_variant === 'B'
                            ? 'success'
                            : abReports[exp.id].recommended_variant === 'A'
                              ? 'warning'
                              : 'neutral'
                        }
                        size="sm"
                        mono
                      >
                        {t('evals.optABRecommend', { variant: abReports[exp.id].recommended_variant })}
                      </Badge>
                      <span className="text-[var(--muted-foreground)]">
                        {abReports[exp.id].recommendation_reason}
                      </span>
                    </div>
                    <p className="mt-1.5 font-mono text-[10px]">
                      {t('evals.optABVariantLine', {
                        variant: 'A',
                        convs: abReports[exp.id].variant_a.conversations,
                        turns: abReports[exp.id].variant_a.assistant_turns,
                        handoff: abReports[exp.id].variant_a.handoff_rate.toFixed(1),
                        qa: abReports[exp.id].variant_a.avg_qa_score.toFixed(1),
                      })}
                    </p>
                    <p className="font-mono text-[10px]">
                      {t('evals.optABVariantLine', {
                        variant: 'B',
                        convs: abReports[exp.id].variant_b.conversations,
                        turns: abReports[exp.id].variant_b.assistant_turns,
                        handoff: abReports[exp.id].variant_b.handoff_rate.toFixed(1),
                        qa: abReports[exp.id].variant_b.avg_qa_score.toFixed(1),
                      })}
                    </p>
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
