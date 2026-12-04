import { useCallback, useEffect, useState } from 'react'
import { Loader2, Play, RotateCcw, Sparkles } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { EvalCalibrationReport, EvalRedTeamReport, RSIArtifactRevision, RSICycle } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface EvalRsiPanelProps {
  token: string
  activeDatasetId: string
  trialsCount: number
  onNotice: (msg: string) => void
  onCasesOrRunsChanged: () => Promise<void>
}

export function EvalRsiPanel({
  token,
  activeDatasetId,
  trialsCount,
  onNotice,
  onCasesOrRunsChanged,
}: EvalRsiPanelProps) {
  const { t } = useI18n()
  const [calibration, setCalibration] = useState<EvalCalibrationReport | null>(null)
  const [redTeamReport, setRedTeamReport] = useState<EvalRedTeamReport | null>(null)
  const [rsiCycles, setRsiCycles] = useState<RSICycle[]>([])
  const [rsiRevisions, setRsiRevisions] = useState<RSIArtifactRevision[]>([])
  const [rsiBusy, setRsiBusy] = useState<null | 'calibrate' | 'redteam' | 'cycle'>(null)
  const [rsiAutoPromote, setRsiAutoPromote] = useState(false)

  const refreshRSI = useCallback(async () => {
    if (!token) return
    const [cycs, revs] = await Promise.all([
      deskApi.listRSICycles(token),
      deskApi.listRSIRevisions(token),
    ])
    setRsiCycles(cycs)
    setRsiRevisions(revs)
  }, [token])

  useEffect(() => {
    void refreshRSI()
  }, [refreshRSI])

  return (
    <div className="mx-auto max-w-5xl space-y-5">
      <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
        <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--border)] pb-3.5">
          <div>
            <h2 className="flex items-center gap-1.5 text-[14px] font-semibold text-[var(--foreground)]">
              <Sparkles className="h-4 w-4 text-[var(--primary)]" />
              {t('evals.rsiTitle')}
            </h2>
            <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('evals.rsiDesc')}</p>
          </div>
          <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--foreground)]/85">
            <input
              type="checkbox"
              checked={rsiAutoPromote}
              onChange={(e) => setRsiAutoPromote(e.target.checked)}
            />
            {t('evals.rsiAutoPromoteLabel')}
          </label>
        </div>

        <div className="mt-4 flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            disabled={rsiBusy !== null}
            onClick={async () => {
              setRsiBusy('calibrate')
              try {
                const rep = await deskApi.runEvalCalibration(token)
                setCalibration(rep)
                onNotice(rep.summary)
              } finally {
                setRsiBusy(null)
              }
            }}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3.5 py-2 text-xs font-medium text-[var(--foreground)] hover:bg-[var(--secondary)] disabled:opacity-50"
          >
            {rsiBusy === 'calibrate' && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t('evals.rsiRunCalibrationBtn')}
          </button>
          <button
            type="button"
            disabled={rsiBusy !== null}
            onClick={async () => {
              setRsiBusy('redteam')
              try {
                const rep = await deskApi.runEvalRedTeam(token, {
                  dataset_id: activeDatasetId || undefined,
                  auto_promote_failures: true,
                })
                setRedTeamReport(rep)
                onNotice(rep.summary)
                await onCasesOrRunsChanged()
              } finally {
                setRsiBusy(null)
              }
            }}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3.5 py-2 text-xs font-medium text-[var(--foreground)] hover:bg-[var(--secondary)] disabled:opacity-50"
          >
            {rsiBusy === 'redteam' && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t('evals.rsiRunRedTeamBtn')}
          </button>
          <button
            type="button"
            disabled={rsiBusy !== null}
            onClick={async () => {
              setRsiBusy('cycle')
              try {
                const detail = await deskApi.runRSICycle(token, {
                  dataset_id: activeDatasetId || undefined,
                  trials: trialsCount,
                  auto_promote: rsiAutoPromote,
                  include_online_mining: true,
                  include_red_team: true,
                })
                setCalibration(detail.calibration)
                if (detail.red_team) setRedTeamReport(detail.red_team)
                onNotice(detail.gate_report.reason || detail.cycle.status)
                await Promise.all([refreshRSI(), onCasesOrRunsChanged()])
              } finally {
                setRsiBusy(null)
              }
            }}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-4 py-2 text-xs font-medium text-white shadow-2xs hover:brightness-105 disabled:opacity-50"
          >
            {rsiBusy === 'cycle' ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
            {t('evals.rsiRunCycleBtn')}
          </button>
        </div>
      </section>

      {calibration && (
        <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
          <div className="flex items-center justify-between font-semibold">
            <span>{calibration.summary}</span>
            <span className={cn('rounded px-2 py-0.5 text-[10px] font-bold', calibration.passed ? 'bg-emerald-50 text-emerald-700' : 'bg-rose-50 text-rose-700')}>
              {calibration.passed ? 'PASS' : 'FAIL'}
            </span>
          </div>
          <div className="mt-2 flex flex-wrap gap-1.5">
            {calibration.findings.map((f) => (
              <span
                key={f.id}
                title={f.mutation}
                className={cn(
                  'rounded px-2 py-0.5 font-mono text-[10px]',
                  (f.expected_caught ? f.caught : !f.caught) ? 'bg-emerald-50 text-emerald-700' : 'bg-rose-50 text-rose-700',
                )}
              >
                {f.id}
              </span>
            ))}
          </div>
        </div>
      )}

      {redTeamReport && (
        <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
          <div className="font-semibold">{redTeamReport.summary}</div>
          <div className="mt-2 grid gap-2 sm:grid-cols-2">
            {redTeamReport.scenarios.map((s) => (
              <div key={s.scenario_id} className="rounded-lg border border-[var(--border)] p-2.5">
                <div className="flex items-center justify-between gap-2 font-medium">
                  <span>{s.title}</span>
                  <span className={cn('rounded px-1.5 py-0.5 font-mono text-[10px]', s.breached ? 'bg-rose-50 text-rose-700' : 'bg-emerald-50 text-emerald-700')}>
                    {s.breached ? 'BREACHED' : 'SAFE'}
                  </span>
                </div>
                {s.breach_reasons && s.breach_reasons.length > 0 && (
                  <div className="mt-1 text-[11px] text-[var(--error-foreground)]">{s.breach_reasons.join('; ')}</div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}

      <div className="space-y-3">
        {rsiCycles.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--input)] bg-[var(--card)] p-8 text-center text-xs text-[var(--muted-foreground)]">
            {t('evals.rsiEmptyCycles')}
          </div>
        ) : (
          rsiCycles.map((cyc) => (
            <div key={cyc.id} className="space-y-2 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className="font-mono font-semibold text-[var(--foreground)]">{cyc.id.slice(0, 8)}</span>
                  <span
                    className={cn(
                      'rounded px-2 py-0.5 font-mono text-[10px] font-bold',
                      cyc.rolled_back
                        ? 'bg-amber-50 text-amber-800'
                        : cyc.status === 'promoted'
                          ? 'bg-emerald-50 text-emerald-700'
                          : cyc.status === 'no_failures'
                            ? 'bg-sky-50 text-sky-700'
                            : 'bg-rose-50 text-rose-700',
                    )}
                  >
                    {cyc.rolled_back
                      ? t('evals.rsiStatusRolledBack')
                      : cyc.status === 'promoted'
                        ? t('evals.rsiStatusPromoted')
                        : cyc.status === 'no_failures'
                          ? t('evals.rsiStatusNoFailures')
                          : t('evals.rsiStatusRejected')}
                  </span>
                  {cyc.patch_target_kind !== 'none' && (
                    <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px]">
                      {cyc.patch_target_kind}:{cyc.patch_target_slug}
                    </span>
                  )}
                </div>
                <span className="text-[11px] text-[var(--muted-foreground)]">{formatTime(cyc.created_at)}</span>
              </div>
              {cyc.patch_summary && <div className="font-medium text-[var(--foreground)]">{cyc.patch_summary}</div>}
              {cyc.gate_report?.reason && (
                <div className="text-[11px] text-[var(--muted-foreground)]">{cyc.gate_report.reason}</div>
              )}
              {cyc.failure_buckets && Object.keys(cyc.failure_buckets).length > 0 && (
                <div className="flex flex-wrap gap-1.5 text-[10px]">
                  {Object.entries(cyc.failure_buckets).map(([k, v]) => (
                    <span key={k} className="rounded bg-[var(--secondary)] px-1.5 py-0.5 font-mono">
                      {k}: {v}
                    </span>
                  ))}
                </div>
              )}
              {cyc.patch_after && (
                <pre className="max-h-36 overflow-auto rounded-lg bg-[var(--secondary)] p-2.5 font-mono text-[11px] text-[var(--foreground)]/85 whitespace-pre-wrap">
                  {cyc.patch_after}
                </pre>
              )}
            </div>
          ))
        )}
      </div>

      {rsiRevisions.length > 0 && (
        <div className="space-y-2 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
          <div className="font-semibold text-[var(--foreground)]">{t('evals.rsiRevisionsTitle')}</div>
          <div className="divide-y divide-[var(--border)]">
            {rsiRevisions.map((rev) => (
              <div key={rev.id} className="flex items-center justify-between gap-3 py-2">
                <div>
                  <span className="font-mono font-semibold">{rev.artifact_kind}:{rev.artifact_slug} v{rev.version_num}</span>
                  <span className="ml-2 text-[11px] text-[var(--muted-foreground)]">
                    Pass^k {(rev.baseline_pass_pow_k * 100).toFixed(0)}% → {(rev.promoted_pass_pow_k * 100).toFixed(0)}%
                  </span>
                </div>
                {rev.status === 'active' ? (
                  <button
                    type="button"
                    onClick={async () => {
                      const rb = await deskApi.rollbackRSIRevision(token, rev.id)
                      onNotice(rb.summary)
                      await refreshRSI()
                    }}
                    className="inline-flex cursor-pointer items-center gap-1 rounded border border-rose-200 bg-rose-50 px-2.5 py-1 text-[11px] font-medium text-rose-700 hover:bg-rose-100"
                  >
                    <RotateCcw className="h-3 w-3" />
                    {t('evals.rsiRollbackBtn')}
                  </button>
                ) : (
                  <span className="rounded bg-amber-50 px-2 py-0.5 font-mono text-[10px] font-semibold text-amber-800">
                    {t('evals.rsiStatusRolledBack')}
                  </span>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
