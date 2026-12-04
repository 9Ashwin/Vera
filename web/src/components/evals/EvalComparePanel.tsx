import { useEffect, useState } from 'react'
import { ArrowRightLeft } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { EvalCompareResult, EvalRun } from '@/lib/types'
import { cn } from '@/components/ui'

interface EvalComparePanelProps {
  token: string
  runs: EvalRun[]
}

export function EvalComparePanel({ token, runs }: EvalComparePanelProps) {
  const { t } = useI18n()
  const [runAId, setRunAId] = useState('')
  const [runBId, setRunBId] = useState('')
  const [compareResult, setCompareResult] = useState<EvalCompareResult | null>(null)

  useEffect(() => {
    if (runs.length >= 2 && !runAId && !runBId) {
      setRunAId(runs[1].id)
      setRunBId(runs[0].id)
    }
  }, [runs, runAId, runBId])

  const handleCompare = async () => {
    if (!runAId || !runBId) return
    const res = await deskApi.compareEvalRuns(token, runAId, runBId)
    setCompareResult(res)
  }

  return (
    <div className="mx-auto max-w-5xl space-y-4">
      <div className="flex flex-wrap items-center gap-3 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
        <div className="flex items-center gap-2">
          <span className="font-medium text-[var(--muted-foreground)]">{t('evals.compareBaseline')}</span>
          <select
            value={runAId}
            onChange={(e) => setRunAId(e.target.value)}
            className="rounded-lg border border-[var(--input)] px-2.5 py-1.5"
          >
            <option value="">{t('evals.compareSelectA')}</option>
            {runs.map((r) => (
              <option key={r.id} value={r.id}>
                {r.candidate_name} ({r.avg_score.toFixed(1)} · {r.decision})
              </option>
            ))}
          </select>
        </div>
        <ArrowRightLeft className="h-4 w-4 text-[var(--muted-foreground)]" />
        <div className="flex items-center gap-2">
          <span className="font-medium text-[var(--muted-foreground)]">{t('evals.compareCandidate')}</span>
          <select
            value={runBId}
            onChange={(e) => setRunBId(e.target.value)}
            className="rounded-lg border border-[var(--input)] px-2.5 py-1.5"
          >
            <option value="">{t('evals.compareSelectB')}</option>
            {runs.map((r) => (
              <option key={r.id} value={r.id}>
                {r.candidate_name} ({r.avg_score.toFixed(1)} · {r.decision})
              </option>
            ))}
          </select>
        </div>
        <button
          type="button"
          disabled={!runAId || !runBId}
          onClick={() => void handleCompare()}
          className="cursor-pointer rounded-lg bg-[#0F172A] px-4 py-1.5 font-medium text-white transition-colors hover:brightness-105 disabled:opacity-40"
        >
          {t('evals.compareBtn')}
        </button>
      </div>

      {compareResult && (
        <>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareDeltaTitle')}</div>
              <div
                className={cn(
                  'mt-1 text-xl font-semibold tabular-nums',
                  compareResult.avg_score_delta >= 0 ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]',
                )}
              >
                {compareResult.avg_score_delta >= 0 ? '+' : ''}
                {compareResult.avg_score_delta.toFixed(1)}
              </div>
            </div>
            <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareTrendTitle')}</div>
              <div className="mt-1 text-lg font-semibold tabular-nums">
                <span className="text-[var(--success-foreground)]">{compareResult.improved_count}</span> /{' '}
                <span className="text-[var(--error-foreground)]">{compareResult.regressed_count}</span> /{' '}
                <span className="text-[var(--muted-foreground)]">{compareResult.unchanged_count}</span>
              </div>
            </div>
            <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareGateA')}</div>
              <div className="mt-1 font-mono text-base font-bold">{compareResult.run_a.decision}</div>
            </div>
            <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareGateB')}</div>
              <div className="mt-1 font-mono text-base font-bold">{compareResult.run_b.decision}</div>
            </div>
          </div>

          <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[var(--border)] bg-[var(--secondary)] text-[var(--muted-foreground)]">
                <tr>
                  <th className="px-4 py-2.5">{t('evals.colCase')}</th>
                  <th className="px-4 py-2.5">Run A</th>
                  <th className="px-4 py-2.5">Run B</th>
                  <th className="px-4 py-2.5">Delta</th>
                  <th className="px-4 py-2.5">{t('evals.colChange')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[var(--border)] tabular-nums">
                {(compareResult.cases ?? []).map((c) => (
                  <tr key={c.case_key}>
                    <td className="px-4 py-3">
                      <div className="font-mono font-semibold text-[var(--foreground)]">{c.case_key}</div>
                      <div className="line-clamp-1 text-[11px] text-[var(--muted-foreground)]">{c.input_message}</div>
                    </td>
                    <td className="px-4 py-3 font-mono">{c.score_a.toFixed(0)}</td>
                    <td className="px-4 py-3 font-mono">{c.score_b.toFixed(0)}</td>
                    <td
                      className={cn(
                        'px-4 py-3 font-mono font-semibold',
                        c.delta > 0 ? 'text-[var(--success-foreground)]' : c.delta < 0 ? 'text-[var(--error-foreground)]' : 'text-[var(--muted-foreground)]',
                      )}
                    >
                      {c.delta > 0 ? '+' : ''}
                      {c.delta.toFixed(0)}
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={cn(
                          'rounded px-2 py-0.5 text-[10px] font-semibold',
                          c.status === 'improved'
                            ? 'bg-emerald-100 text-emerald-800'
                            : c.status === 'regressed'
                              ? 'bg-rose-100 text-rose-800'
                              : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                        )}
                      >
                        {c.status}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </div>
  )
}
