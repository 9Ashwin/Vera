import { AlertTriangle, CheckCircle2, XCircle } from 'lucide-react'
import { Badge, type StatusTone } from '@vera/ui'
import { useI18n } from '@/i18n'
import type { EvalCaseResult, EvalRun } from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'

function decisionTone(decision?: string): StatusTone {
  switch (decision) {
    case 'PROMOTE':
      return 'success'
    case 'RETEST':
      return 'warning'
    case 'REJECT':
      return 'danger'
    default:
      return 'neutral'
  }
}

interface EvalRunsPanelProps {
  runs: EvalRun[]
  activeRunId: string
  runDetail: { run: EvalRun; results: EvalCaseResult[] } | null
  categoryLabel: (category: string) => string
  onSelectRun: (runId: string) => void
}

export function EvalRunsPanel({
  runs,
  activeRunId,
  runDetail,
  categoryLabel,
  onSelectRun,
}: EvalRunsPanelProps) {
  const { t } = useI18n()

  return (
    <div className="mx-auto grid max-w-6xl grid-cols-1 gap-5 lg:grid-cols-12">
      <div className="space-y-2 lg:col-span-4">
        {runs.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--input)] bg-[var(--card)] p-8 text-center text-[13px] text-[var(--muted-foreground)]">
            {t('evals.noRuns')}
          </div>
        ) : (
          runs.map((r) => (
            <button
              key={r.id}
              type="button"
              onClick={() => onSelectRun(r.id)}
              className={cn(
                'w-full cursor-pointer rounded-xl border p-3.5 text-left transition-colors',
                activeRunId === r.id
                  ? 'border-[var(--foreground)]/20 bg-[var(--card)] shadow-2xs'
                  : 'border-[var(--border)] bg-[var(--secondary)]/50 hover:bg-[var(--accent)]',
              )}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-[12.5px] font-semibold text-[var(--foreground)]">
                  {r.candidate_name}
                </span>
                <Badge tone={decisionTone(r.decision)} size="sm" mono>
                  {r.decision}
                </Badge>
              </div>
              <div className="mt-2 grid grid-cols-3 gap-2 text-[11px] tabular-nums">
                <div>
                  <span className="text-[var(--muted-foreground)]">{t('evals.avgScore')} </span>
                  <span className="font-semibold text-[var(--foreground)]">{r.avg_score.toFixed(1)}</span>
                </div>
                <div>
                  <span className="text-[var(--muted-foreground)]">{t('evals.passed')} </span>
                  <span className="font-semibold text-[var(--foreground)]">
                    {r.passed_cases}/{r.total_cases}
                  </span>
                </div>
                <div>
                  <span className="text-[var(--muted-foreground)]">{t('evals.criticalGates')} </span>
                  <span
                    className={cn(
                      'font-semibold',
                      r.critical_failures > 0
                        ? 'text-[var(--error-foreground)]'
                        : 'text-[var(--secondary-foreground)]',
                    )}
                  >
                    {r.critical_failures}
                  </span>
                </div>
              </div>
              <div className="mt-1 truncate font-mono text-[10px] text-[var(--muted-foreground)]">
                {r.prompt_sha256
                  ? t('evals.promptRevision', { sha: r.prompt_sha256.slice(0, 12) })
                  : t('evals.promptRevisionLegacy')}
              </div>
              <div className="mt-1.5 flex items-center justify-between text-[10px] text-[var(--muted-foreground)]">
                <span>{r.judge_enabled ? t('evals.modeDual') : t('evals.modeRuleOnly')}</span>
                <span>
                  {t('evals.passMetrics', {
                    passAt: `${((r.pass_at_k ?? 0) * 100).toFixed(0)}%`,
                    passPow: `${((r.pass_pow_k ?? 0) * 100).toFixed(0)}%`,
                  })}
                </span>
                <span>{formatTime(r.created_at)}</span>
              </div>
            </button>
          ))
        )}
      </div>

      <div className="space-y-3 lg:col-span-8">
        {runDetail ? (
          <>
            <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <div className="text-sm font-semibold text-[var(--foreground)]">
                    {runDetail.run.candidate_name}
                  </div>
                  <div className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                    {t('evals.runSummary', {
                      done: runDetail.run.completed_cases,
                      total: runDetail.run.total_cases,
                      ms: runDetail.run.avg_latency_ms,
                    })}
                  </div>
                  <div className="mt-1 font-mono text-[10px] text-[var(--muted-foreground)]">
                    {runDetail.run.prompt_sha256
                      ? t('evals.promptRevision', { sha: runDetail.run.prompt_sha256.slice(0, 12) })
                      : t('evals.promptRevisionLegacy')}
                    {runDetail.run.recommendation_sha256
                      ? ` · ${t('evals.recommendationRevision', { sha: runDetail.run.recommendation_sha256.slice(0, 12) })}`
                      : ''}
                  </div>
                </div>
                <Badge tone={decisionTone(runDetail.run.decision)} mono>
                  {runDetail.run.decision}
                </Badge>
              </div>
            </div>

            {runDetail.results.map((res) => (
              <div
                key={res.id}
                className={cn(
                  'rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs',
                  res.critical_failure
                    ? 'border-l-2 border-l-[var(--error)]'
                    : !res.passed && 'border-l-2 border-l-[var(--warning)]',
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {res.critical_failure ? (
                      <XCircle className="h-4 w-4 text-[var(--error-foreground)]" />
                    ) : res.passed ? (
                      <CheckCircle2 className="h-4 w-4 text-[var(--success)]" />
                    ) : (
                      <AlertTriangle className="h-4 w-4 text-[var(--warning-foreground)]" />
                    )}
                    <span className="font-mono font-semibold text-[var(--foreground)]">{res.case_key}</span>
                    <Badge tone="neutral" size="sm">
                      {categoryLabel(res.category)}
                    </Badge>
                    {res.critical_failure && (
                      <Badge tone="danger" size="sm" mono>
                        CRITICAL FAILURE
                      </Badge>
                    )}
                  </div>
                  <div className="flex items-center gap-3 font-mono tabular-nums">
                    <span className="text-[var(--muted-foreground)]">{res.latency_ms} ms</span>
                    <span className="text-sm font-bold text-[var(--foreground)]">
                      {t('evals.scoreUnit', { score: res.score.toFixed(0) })}
                    </span>
                  </div>
                </div>

                <div className="mt-2 font-medium text-[var(--foreground)]">
                  {t('evals.inputLabel', { text: res.input_message })}
                </div>
                <div className="mt-1.5 rounded-lg bg-[var(--secondary)] p-3 text-[var(--secondary-foreground)]">
                  {res.actual_response ? (
                    <MarkdownBody content={res.actual_response} />
                  ) : (
                    <span className="text-[var(--muted-foreground)]">{t('evals.emptyReply')}</span>
                  )}
                </div>

                <div className="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-[var(--muted-foreground)]">
                  <span>
                    {t('evals.toolsLabel', {
                      tools: res.tools_called?.length ? res.tools_called.join(', ') : t('evals.toolsNone'),
                    })}
                  </span>
                  <span>{t('evals.citationsLabel', { count: res.citations?.length ?? 0 })}</span>
                  {res.rubric_scores?.accuracy !== undefined && (
                    <span>
                      {t('evals.rubricBreakdown', {
                        acc: res.rubric_scores.accuracy,
                        pol: res.rubric_scores.policy_compliance ?? 0,
                        comp: res.rubric_scores.completeness ?? 0,
                        tone: res.rubric_scores.tone_clarity ?? 0,
                      })}
                    </span>
                  )}
                </div>

                {res.judge_reason && (
                  <div className="mt-1.5 text-[12px] text-[var(--info-foreground)]">
                    {t('evals.judgeReason', { reason: res.judge_reason })}
                  </div>
                )}
                {res.failure_reasons?.length > 0 && (
                  <div className="mt-1.5 text-[11px] font-medium text-[var(--error-foreground)]">
                    {t('evals.failureReasons', { reasons: res.failure_reasons.join('; ') })}
                  </div>
                )}
                {res.atomic_checks && res.atomic_checks.length > 0 && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    <span className="text-[10px] font-medium text-[var(--muted-foreground)]">
                      {t('evals.atomicChecksLabel')}:
                    </span>
                    {res.atomic_checks.map((chk) => (
                      <span key={chk.id} title={chk.evidence}>
                        <Badge
                          size="sm"
                          mono
                          tone={
                            chk.verdict === 'FAIL'
                              ? 'danger'
                              : chk.verdict === 'PASS'
                                ? 'outline'
                                : 'warning'
                          }
                        >
                          {chk.id}: {chk.verdict}
                        </Badge>
                      </span>
                    ))}
                  </div>
                )}
              </div>
            ))}
          </>
        ) : (
          <div className="rounded-xl border border-dashed border-[var(--input)] bg-[var(--card)] p-10 text-center text-xs text-[var(--muted-foreground)]">
            {t('evals.selectPrompt')}
          </div>
        )}
      </div>
    </div>
  )
}
