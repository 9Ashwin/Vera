import { useState } from 'react'
import { CheckCircle2, Loader2, Play, XCircle } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { MemoryAblationReport } from '@/lib/evalMemoryAblation'
import { cn } from '@/components/ui'

interface EvalMemoryAblationCardProps {
  token: string
}

export function EvalMemoryAblationCard({ token }: EvalMemoryAblationCardProps) {
  const { t } = useI18n()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [report, setReport] = useState<MemoryAblationReport | null>(null)

  const handleRun = async () => {
    if (!token || busy) return
    setBusy(true)
    setError(null)
    try {
      const res = await deskApi.runEvalMemoryAblation(token)
      setReport(res)
    } catch (e: unknown) {
      setError(e instanceof Error ? e.message : t('evals.memAblationFailedNotice'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('evals.memAblationTitle')}</h3>
          <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('evals.memAblationDesc')}</p>
        </div>
        <button
          type="button"
          disabled={!token || busy}
          onClick={() => void handleRun()}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-xs font-medium text-white transition-colors hover:brightness-105 disabled:opacity-50"
        >
          {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
          {busy ? t('evals.memAblationRunningBtn') : t('evals.memAblationRunBtn')}
        </button>
      </div>

      {error && (
        <div className="mt-3 rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-800">
          {error}
        </div>
      )}

      {report && (
        <div className="mt-4 space-y-3">
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-3">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.memAblationNullPass')}</div>
              <div className="mt-1 text-lg font-semibold tabular-nums">
                {(report.null_pass_rate * 100).toFixed(0)}%
              </div>
            </div>
            <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-3">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.memAblationOnPass')}</div>
              <div className="mt-1 text-lg font-semibold tabular-nums">
                {(report.memory_pass_rate * 100).toFixed(0)}%
              </div>
            </div>
            <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-3">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.memAblationDelta')}</div>
              <div
                className={cn(
                  'mt-1 text-lg font-semibold tabular-nums',
                  report.pass_rate_delta >= 0 ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]',
                )}
              >
                {report.pass_rate_delta >= 0 ? '+' : ''}
                {(report.pass_rate_delta * 100).toFixed(0)}%
              </div>
            </div>
            <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-3">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.memAblationChecks')}</div>
              <div className="mt-1 flex flex-wrap gap-1">
                {[
                  { label: t('evals.memAblationOverrideSafe'), ok: report.override_safe },
                  { label: t('evals.memAblationReuseGain'), ok: report.reuse_gain },
                  { label: t('evals.memAblationIsolationSafe'), ok: report.isolation_safe },
                ].map((badge) => (
                  <span
                    key={badge.label}
                    className={cn(
                      'inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium',
                      badge.ok ? 'bg-emerald-100 text-emerald-800' : 'bg-rose-100 text-rose-800',
                    )}
                  >
                    {badge.ok ? <CheckCircle2 className="h-2.5 w-2.5" /> : <XCircle className="h-2.5 w-2.5" />}
                    {badge.label}
                  </span>
                ))}
              </div>
            </div>
          </div>

          <p className="text-xs text-[var(--muted-foreground)]">{report.summary}</p>

          <div className="overflow-hidden rounded-lg border border-[var(--border)]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[var(--border)] bg-[var(--secondary)] text-[var(--muted-foreground)]">
                <tr>
                  <th className="px-3 py-2">{t('evals.memAblationColScenario')}</th>
                  <th className="px-3 py-2">{t('evals.memAblationColNull')}</th>
                  <th className="px-3 py-2">{t('evals.memAblationColOn')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border)]">
                {report.scenarios.map((sc) => (
                  <tr key={sc.id} className="align-top">
                    <td className="px-3 py-2.5">
                      <div className="font-medium text-[var(--foreground)]">{sc.name}</div>
                      <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{sc.user_message}</div>
                      {sc.seeded_memories.length > 0 && (
                        <div className="mt-1 text-[11px] text-[var(--muted-foreground)]/90">
                          {t('evals.memAblationSeededPrefix')} {sc.seeded_memories.join(' · ')}
                        </div>
                      )}
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="flex items-center gap-1.5 font-mono">
                        <span>{sc.null_arm.score.toFixed(0)}</span>
                        <span
                          className={cn(
                            'rounded px-1.5 py-0.5 text-[10px] font-semibold',
                            sc.null_arm.passed ? 'bg-emerald-100 text-emerald-800' : 'bg-rose-100 text-rose-800',
                          )}
                        >
                          {sc.null_arm.passed ? t('evals.memAblationPass') : t('evals.memAblationFail')}
                        </span>
                      </div>
                      <p className="mt-1 line-clamp-2 max-w-xs text-[11px] text-[var(--muted-foreground)]">
                        {sc.null_arm.reply}
                      </p>
                    </td>
                    <td className="px-3 py-2.5">
                      <div className="flex items-center gap-1.5 font-mono">
                        <span>{sc.memory_arm.score.toFixed(0)}</span>
                        <span
                          className={cn(
                            'rounded px-1.5 py-0.5 text-[10px] font-semibold',
                            sc.memory_arm.passed ? 'bg-emerald-100 text-emerald-800' : 'bg-rose-100 text-rose-800',
                          )}
                        >
                          {sc.memory_arm.passed ? t('evals.memAblationPass') : t('evals.memAblationFail')}
                        </span>
                      </div>
                      <p className="mt-1 line-clamp-2 max-w-xs text-[11px] text-[var(--muted-foreground)]">
                        {sc.memory_arm.reply}
                      </p>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </section>
  )
}
