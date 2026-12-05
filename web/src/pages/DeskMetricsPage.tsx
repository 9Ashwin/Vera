import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useOutletContext } from 'react-router-dom'
import {
  Activity,
  BookPlus,
  CheckCircle2,
  ClipboardList,
  Clock,
  Cpu,
  DollarSign,
  FlaskConical,
  Play,
  ShieldAlert,
  ShieldCheck,
  Star,
  ThumbsDown,
  ThumbsUp,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatAuditActionLabel, formatExecutionStatus, formatQARiskFlagLabel } from '@/lib/labels'
import type {
  AuditLogRow,
  FallbackRule,
  FeedbackRow,
  MetricsResponse,
  Principal,
  QAReport,
  QASummary,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskMetricsPage() {
  const { token, operator } = useOutletContext<DeskContext>()
  const navigate = useNavigate()
  const { locale, t } = useI18n()
  const [tab, setTab] = useState<'overview' | 'qa'>('overview')
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null)
  const [audits, setAudits] = useState<AuditLogRow[]>([])
  const [badcases, setBadcases] = useState<FeedbackRow[]>([])
  const [rules, setRules] = useState<FallbackRule[]>([])
  const [qaReports, setQaReports] = useState<QAReport[]>([])
  const [qaSummary, setQaSummary] = useState<QASummary | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const isAdmin = operator?.role === 'owner' || operator?.role === 'admin'

  const refresh = useCallback(async () => {
    if (!token) return
    const [m, fb, r, qa] = await Promise.all([
      deskApi.getMetrics(token).catch(() => null),
      deskApi.listFeedback(token, 'down', '').catch(() => ({ feedback: [] as FeedbackRow[] })),
      deskApi.listFallbackRules(token).catch(() => [] as FallbackRule[]),
      deskApi.listQAReports(token).catch(() => ({ reports: [] as QAReport[], summary: null })),
    ])
    if (m) setMetrics(m)
    setBadcases(fb.feedback ?? [])
    setRules(r)
    setQaReports(qa.reports ?? [])
    if (qa.summary) setQaSummary(qa.summary)
    if (isAdmin) {
      deskApi.listAuditLogs(token, 30).then(setAudits).catch(() => {})
    }
  }, [token, isAdmin])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleMarkFeedback = async (id: string, status: 'reviewed' | 'resolved') => {
    await deskApi.updateFeedbackStatus(token, id, status)
    setNotice(t('metrics.badcaseUpdated'))
    await refresh()
  }

  const handlePromoteToKB = async (row: FeedbackRow) => {
    const slug = `feedback-${row.id.slice(0, 8)}`
    const title = `FAQ Update: ${row.reason || row.id.slice(0, 8)}`
    const content = `# ${title}\n\n- Conversation: ${row.conversation_id}\n- Feedback: ${row.reason || 'n/a'}\n\n## Previous Reply\n${row.assistant_content}\n\n## Verified Policy Answer\n`
    await deskApi.upsertKnowledge(token, title, slug, content)
    await deskApi.updateFeedbackStatus(token, row.id, 'resolved')
    setNotice(t('metrics.badcasePromotedKB'))
    await refresh()
  }

  const handlePromoteToEval = async (row: FeedbackRow) => {
    await deskApi.promoteFeedbackToEval(token, row.id)
    setNotice(t('metrics.badcasePromotedEval'))
    await refresh()
  }

  const handleToggleRule = async (rule: FallbackRule) => {
    await deskApi.toggleFallbackRule(token, rule.id, !rule.enabled)
    await refresh()
  }

  const s = metrics?.summary

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-[rgba(16,27,30,0.09)] bg-[var(--card)] px-4 sm:px-6">
        <div className="flex items-center gap-6 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[#101B1E]">
            {t('metrics.title')}
          </h1>
          <div className="flex items-center gap-5 self-stretch">
            {[
              { id: 'overview' as const, label: t('metrics.tabOverview') },
              {
                id: 'qa' as const,
                label: t('metrics.tabQA', { count: qaSummary?.total_inspected ?? qaReports.length }),
              },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={cn(
                  'relative shrink-0 cursor-pointer py-4 text-[13px] font-medium transition-colors',
                  tab === item.id
                    ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        <span className="hidden text-[12px] text-[#64767E] md:inline">
          {tab === 'qa' ? t('metrics.qaSubtitle') : t('metrics.overviewSubtitle')}
        </span>
      </header>

      <div className="flex-1 overflow-y-auto bg-[var(--card)] px-4 py-6 sm:px-8">
        <div className="mx-auto max-w-[1040px] space-y-6">
          {tab === 'qa' && (
            <>
              <div className="grid grid-cols-2 divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] bg-[var(--card)] sm:grid-cols-4 sm:divide-x sm:divide-y-0">
                <MetricCard
                  icon={<ShieldCheck className="h-4 w-4 text-[var(--primary)]" />}
                  label={t('metrics.qaInspected')}
                  value={String(qaSummary?.total_inspected ?? 0)}
                  sub={t('metrics.qaFlaggedSub', { count: qaSummary?.flagged_count ?? 0 })}
                />
                <MetricCard
                  icon={<Activity className="h-4 w-4 text-[var(--primary)]" />}
                  label={t('metrics.qaAvgScore')}
                  value={(qaSummary?.avg_score ?? 0).toFixed(1)}
                  sub={t('metrics.qaOutOf')}
                />
                <MetricCard
                  icon={<CheckCircle2 className="h-4 w-4 text-emerald-600" />}
                  label={t('metrics.qaPassRate')}
                  value={`${((qaSummary?.pass_rate ?? 0) * 100).toFixed(1)}%`}
                  sub={t('metrics.qaPassRule')}
                />
                <MetricCard
                  icon={<ShieldAlert className="h-4 w-4 text-amber-600" />}
                  label={t('metrics.qaPromiseRate')}
                  value={`${((qaSummary?.promise_fulfill_rate ?? 0) * 100).toFixed(1)}%`}
                  sub={t('metrics.qaPromiseSub')}
                />
              </div>

              <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <h2 className="text-[14px] font-semibold text-[#101B1E]">{t('metrics.qaDetailTitle')}</h2>
                    {qaSummary && (qaSummary.care_sampled_count ?? 0) > 0 && (
                      <span className="rounded-full bg-[var(--secondary)] px-2.5 py-0.5 text-[11px] font-medium text-[#4A5A60] tabular-nums">
                        {t('metrics.qaCareBucketSub', {
                          high: qaSummary.care_high_risk_count ?? 0,
                          mid: qaSummary.care_borderline_count ?? 0,
                          sampled: qaSummary.care_sampled_count ?? 0,
                        })}
                      </span>
                    )}
                  </div>
                  {notice && <span className="text-xs font-medium text-[#0F7B55]">{notice}</span>}
                </div>
                {qaReports.length === 0 ? (
                  <div className="py-14 text-center text-[13px] text-[#64767E]">
                    {t('metrics.qaEmpty')}
                  </div>
                ) : (
                  <div className="divide-y divide-[rgba(16,27,30,0.09)]">
                    {qaReports.map((rep) => (
                      <div key={rep.id} className="py-4 first:pt-1 last:pb-1">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-2.5">
                            <span
                              className={cn(
                                'inline-flex h-7 w-10 items-center justify-center rounded-lg text-xs font-semibold tabular-nums',
                                rep.overall_score >= 85
                                  ? 'bg-emerald-50 text-[#0F7B55]'
                                  : rep.overall_score >= 70
                                    ? 'bg-amber-50 text-[#B45309]'
                                    : 'bg-rose-50 text-[#C82838]',
                              )}
                            >
                              {rep.overall_score}
                            </span>
                            <div>
                              <div className="flex items-center gap-2">
                                <span className="text-[13px] font-semibold text-[#101B1E]">
                                  {rep.visitor_name}
                                </span>
                                <span className="font-mono text-[11px] text-[#64767E]">
                                  #{rep.conversation_id.slice(0, 8)}
                                </span>
                                {!rep.promise_fulfilled && (
                                  <span className="rounded-full bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-[#C82838]">
                                    {t('metrics.qaPromiseRisk')}
                                  </span>
                                )}
                              </div>
                              <div className="mt-0.5 text-[12px] text-[#4A5A60]">{rep.summary}</div>
                            </div>
                          </div>

                          <div className="flex items-center gap-2">
                            <span className="text-[12px] text-[#64767E] tabular-nums">
                              {t('metrics.qaScoreBreakdown', {
                                policy: rep.policy_score,
                                safety: rep.safety_score,
                                etiquette: rep.etiquette_score,
                                resolution: rep.resolution_score,
                              })}
                            </span>
                            {rep.reviewer_status === 'flagged' ? (
                              <button
                                type="button"
                                onClick={async () => {
                                  await deskApi.markQAReviewed(token, rep.id)
                                  setNotice(t('metrics.qaReviewedNotice'))
                                  await refresh()
                                }}
                                className="cursor-pointer rounded-lg bg-[#0F172A] px-2.5 py-1 text-[12px] font-medium text-white transition-colors hover:brightness-105"
                              >
                                {t('metrics.qaMarkReviewed')}
                              </button>
                            ) : (
                              <span className="rounded-full bg-[#EEF1F4] px-2.5 py-0.5 text-[11px] text-[#4A5A60]">
                                {rep.reviewer_status === 'reviewed'
                                  ? t('metrics.qaStatusReviewed')
                                  : t('metrics.qaStatusAuto')}
                              </span>
                            )}
                          </div>
                        </div>
                        <p className="mt-2 rounded-lg bg-[#F6F7F9] px-3 py-1.5 text-[12px] text-[#4A5A60]">
                          {t('metrics.qaCoaching', { tip: rep.coaching_tip })}
                        </p>
                        {rep.risk_flags?.length > 0 && (
                          <div className="mt-2 flex flex-wrap gap-1.5">
                            {rep.risk_flags.map((flag) => (
                              <span
                                key={flag}
                                className="rounded-md bg-rose-50 px-2 py-0.5 text-[11px] font-medium text-[#C82838]"
                              >
                                {formatQARiskFlagLabel(flag, locale)}
                              </span>
                            ))}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>
            </>
          )}

          {tab === 'overview' && (
            <>
              <div className="grid grid-cols-2 divide-y divide-[var(--border)] rounded-2xl border border-[var(--border)] bg-[var(--card)] sm:grid-cols-3 sm:divide-x sm:divide-y-0 lg:grid-cols-6">
                <MetricCard
                  icon={<Activity className="h-3.5 w-3.5 text-[var(--primary)]" />}
                  label={t('metrics.kpiRuns')}
                  value={String(s?.total_runs ?? 0)}
                  sub={t('metrics.kpiResolution', { rate: ((s?.resolution_rate ?? 0) * 100).toFixed(1) })}
                />
                <MetricCard
                  icon={<ShieldCheck className="h-3.5 w-3.5 text-[var(--primary)]" />}
                  label={t('metrics.kpiApprovalHandoff')}
                  value={`${s?.awaiting_approval_runs ?? 0} / ${s?.handed_off_runs ?? 0}`}
                  sub={
                    metrics?.wow_kpis && metrics.wow_kpis.total_turns > 0
                      ? t('metrics.kpiWOWHandoffTools', {
                          rate: ((s?.handoff_rate ?? 0) * 100).toFixed(1),
                          tools: metrics.wow_kpis.avg_tool_calls.toFixed(1),
                        })
                      : t('metrics.kpiHandoffRate', { rate: ((s?.handoff_rate ?? 0) * 100).toFixed(1) })
                  }
                />
                <MetricCard
                  icon={<Clock className="h-3.5 w-3.5 text-[#64767E]" />}
                  label={t('metrics.kpiLatency')}
                  value={`${(s?.avg_latency_ms ?? 0).toFixed(0)} ms`}
                  sub={t('metrics.kpiTools', {
                    ttft: (s?.avg_ttft_ms ?? 0).toFixed(0),
                    p95: (s?.p95_ttft_ms ?? 0).toFixed(0),
                    count: s?.total_tool_calls ?? 0,
                  })}
                />
                <MetricCard
                  icon={<ClipboardList className="h-3.5 w-3.5 text-[#64767E]" />}
                  label={t('metrics.kpiTickets')}
                  value={`${(metrics?.tickets?.open_tickets ?? 0) + (metrics?.tickets?.in_progress_tickets ?? 0)} / ${metrics?.tickets?.total_tickets ?? 0}`}
                  sub={t('metrics.kpiOverdue', { count: metrics?.tickets?.sla_breached_tickets ?? 0 })}
                />
                <MetricCard
                  icon={<ThumbsUp className="h-3.5 w-3.5 text-[#0F7B55]" />}
                  label={t('metrics.kpiPositive')}
                  value={
                    metrics?.feedback?.total_feedback
                      ? `${((s?.feedback_positive_rate ?? 0) * 100).toFixed(0)}%`
                      : '-'
                  }
                  sub={t('metrics.kpiOpenBadcases', { count: metrics?.feedback?.open_badcases ?? 0 })}
                />
                <MetricCard
                  icon={<Cpu className="h-3.5 w-3.5 text-[#64767E]" />}
                  label={t('metrics.kpiFallbacks')}
                  value={String(s?.fallback_hits ?? 0)}
                  sub={`Token ${s?.total_prompt_tokens ?? 0}/${s?.total_completion_tokens ?? 0}`}
                />
              </div>

              <div className="grid gap-4 md:grid-cols-2">
                <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                  <div className="flex items-center justify-between border-b border-[rgba(16,27,30,0.09)] pb-3">
                    <div className="flex items-center gap-2 text-[14px] font-semibold text-[#101B1E]">
                      <DollarSign className="h-4 w-4 text-[var(--primary)]" />
                      {t('metrics.costCacheTitle')}
                    </div>
                    <span className="text-[12px] text-[#64767E] tabular-nums">
                      {t('metrics.cacheHitRate', { rate: ((s?.cache_hit_rate ?? 0) * 100).toFixed(1) })}
                    </span>
                  </div>
                  <div className="mt-4 grid grid-cols-3 gap-3 text-xs">
                    <div>
                      <div className="text-[#64767E]">{t('metrics.totalCostLabel')}</div>
                      <div className="mt-1 text-base font-semibold text-[#101B1E] tabular-nums">
                        ${(s?.total_cost_usd ?? 0).toFixed(4)}
                      </div>
                    </div>
                    <div>
                      <div className="text-[#64767E]">{t('metrics.todayCostLabel')}</div>
                      <div className="mt-1 text-base font-semibold text-[#101B1E] tabular-nums">
                        ${(s?.today_cost_usd ?? 0).toFixed(4)}
                      </div>
                      <div className="text-[11px] text-[#64767E] tabular-nums">
                        {t('metrics.todayTokens', { count: s?.today_tokens ?? 0 })}
                      </div>
                    </div>
                    <div>
                      <div className="text-[#64767E]">{t('metrics.cacheHitsLabel')}</div>
                      <div className="mt-1 text-base font-semibold text-[#101B1E] tabular-nums">
                        {s?.cache_hits ?? 0}
                      </div>
                      <div className="text-[11px] text-[#64767E] tabular-nums">
                        {t('metrics.todayRuns', { count: s?.today_runs ?? 0 })}
                      </div>
                    </div>
                  </div>
                </section>

                <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                  <div className="flex items-center justify-between border-b border-[rgba(16,27,30,0.09)] pb-3">
                    <div className="flex items-center gap-2 text-[14px] font-semibold text-[#101B1E]">
                      <Star className="h-4 w-4 text-amber-500" />
                      {t('metrics.csatTitle')}
                    </div>
                    <span className="text-[12px] text-[#64767E] tabular-nums">
                      {t('metrics.csatResponseRate', {
                        submitted: metrics?.csat?.submitted ?? 0,
                        invited: metrics?.csat?.invited ?? 0,
                        rate: ((metrics?.csat?.response_rate ?? 0) * 100).toFixed(0),
                      })}
                    </span>
                  </div>
                  <div className="mt-4 grid grid-cols-3 gap-3 text-xs">
                    <div>
                      <div className="text-[#64767E]">{t('metrics.csatAvgScore')}</div>
                      <div className="mt-1 text-base font-semibold text-[#101B1E] tabular-nums">
                        {metrics?.csat?.submitted ? `${metrics.csat.avg_score.toFixed(2)} / 5` : '-'}
                      </div>
                    </div>
                    <div>
                      <div className="text-[#64767E]">{t('metrics.csatPositiveRate')}</div>
                      <div className="mt-1 text-base font-semibold text-[#0F7B55] tabular-nums">
                        {metrics?.csat?.submitted ? `${(metrics.csat.positive_rate * 100).toFixed(0)}%` : '-'}
                      </div>
                    </div>
                    <div>
                      <div className="text-[#64767E]">{t('metrics.csatSubmittedLabel')}</div>
                      <div className="mt-1 text-base font-semibold text-[#101B1E] tabular-nums">
                        {metrics?.csat?.submitted ?? 0}
                      </div>
                    </div>
                  </div>
                  {metrics?.csat?.recent && metrics.csat.recent.length > 0 && (
                    <div className="mt-3 space-y-1.5 border-t border-[rgba(16,27,30,0.08)] pt-2.5 text-[12px]">
                      {metrics.csat.recent.slice(0, 3).map((item) => (
                        <div key={item.id} className="flex items-center justify-between gap-2 text-[#4A5A60]">
                          <span className="truncate">
                            ★{item.score ?? '-'} · {item.comment || t('metrics.csatNoComment')}
                          </span>
                          <span className="shrink-0 font-mono text-[11px] text-[#64767E]">
                            #{item.conversation_id.slice(0, 8)}
                          </span>
                        </div>
                      ))}
                    </div>
                  )}
                </section>
              </div>

              {notice && (
                <div className="rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-2.5 text-[13px] text-[var(--foreground)]">
                  {notice}
                </div>
              )}

              {/* Negative Feedback / Badcase Queue */}
              <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[rgba(16,27,30,0.09)] pb-3">
                  <div className="flex items-center gap-2 text-[14px] font-semibold text-[#101B1E]">
                    <ThumbsDown className="h-4 w-4 text-[#64767E]" />
                    {t('metrics.badcaseTitle', { count: badcases.length })}
                  </div>
                  <span className="text-[12px] text-[#64767E]">{t('metrics.badcaseSub')}</span>
                </div>
                {badcases.length === 0 ? (
                  <div className="py-8 text-center text-[13px] text-[#64767E]">{t('metrics.badcaseEmpty')}</div>
                ) : (
                  <div className="divide-y divide-[rgba(16,27,30,0.09)]">
                    {badcases.map((row) => (
                      <div
                        key={row.id}
                        className="flex flex-col gap-2 py-3.5 text-xs sm:flex-row sm:items-start sm:justify-between"
                      >
                        <div className="min-w-0 flex-1 space-y-1">
                          <div className="flex flex-wrap items-center gap-2 text-[12px] text-[#64767E]">
                            <span className="font-medium text-[#101B1E]">
                              {row.reason || t('metrics.badcaseNoReason')}
                            </span>
                            <span className="text-[rgba(16,27,30,0.22)]">·</span>
                            <span>
                              {row.status === 'resolved'
                                ? t('metrics.badcaseResolved')
                                : row.status === 'reviewed'
                                  ? t('metrics.badcaseReviewed')
                                  : t('metrics.badcaseOpen')}
                            </span>
                            <span className="text-[rgba(16,27,30,0.22)]">·</span>
                            <span className="tabular-nums text-[#64767E]">{formatTime(row.created_at)}</span>
                          </div>
                          <p className="line-clamp-2 text-[13px] text-[#4A5A60]">{row.assistant_content}</p>
                        </div>
                        {row.status !== 'resolved' && (
                          <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                            <button
                              type="button"
                              onClick={() =>
                                navigate(`/desk/evals?replay=${encodeURIComponent(row.conversation_id)}`)
                              }
                              className="inline-flex cursor-pointer items-center gap-1 rounded-lg px-2.5 py-1 text-[12px] font-medium text-[var(--primary)] transition-colors hover:bg-[var(--primary)]/10"
                            >
                              <Play className="h-3.5 w-3.5" />
                              {t('metrics.badcaseSafeReplay')}
                            </button>
                            <button
                              type="button"
                              onClick={() => void handlePromoteToEval(row)}
                              className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[12px] font-medium text-[#4A5A60] transition-colors hover:bg-[#EEF1F4] hover:text-[#101B1E]"
                            >
                              <FlaskConical className="h-3.5 w-3.5" />
                              {t('metrics.badcaseToEval')}
                            </button>
                            <button
                              type="button"
                              onClick={() => void handleMarkFeedback(row.id, 'reviewed')}
                              className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[12px] font-medium text-[#4A5A60] transition-colors hover:bg-[#EEF1F4] hover:text-[#101B1E]"
                            >
                              <CheckCircle2 className="h-3.5 w-3.5" />
                              {t('metrics.badcaseMarkReviewed')}
                            </button>
                            {isAdmin && (
                              <button
                                type="button"
                                onClick={() => void handlePromoteToKB(row)}
                                className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-2.5 py-1 text-[12px] font-medium text-white transition-colors hover:brightness-105"
                              >
                                <BookPlus className="h-3.5 w-3.5" />
                                {t('metrics.badcaseToKB')}
                              </button>
                            )}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>

              {/* Deterministic Fallback Rules */}
              <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[rgba(16,27,30,0.09)] pb-3">
                  <div className="flex items-center gap-2 text-[14px] font-semibold text-[#101B1E]">
                    <ShieldAlert className="h-4 w-4 text-[#64767E]" />
                    {t('metrics.fallbackTitle', { count: rules.length })}
                  </div>
                  <span className="text-[12px] text-[#64767E]">{t('metrics.fallbackSub')}</span>
                </div>
                <div className="divide-y divide-[rgba(16,27,30,0.09)]">
                  {rules.map((rule) => (
                    <div key={rule.id} className="flex items-center justify-between gap-4 py-3 text-xs">
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-[13px] font-medium text-[#101B1E]">{rule.name}</span>
                          <span className="text-[12px] text-[#64767E]">
                            {t('metrics.fallbackKeywords', { kw: rule.keywords.join(' / ') })}
                          </span>
                        </div>
                        <p className="mt-1 line-clamp-1 text-[12px] text-[#4A5A60]">{rule.response_text}</p>
                      </div>
                      <div className="flex shrink-0 items-center gap-3">
                        <span className="text-[12px] text-[#64767E] tabular-nums">
                          {t('metrics.fallbackHits', { count: rule.hit_count })}
                        </span>
                        {isAdmin && (
                          <button
                            type="button"
                            onClick={() => void handleToggleRule(rule)}
                            className={cn(
                              'rounded-lg px-2.5 py-1 text-[12px] font-medium transition-colors',
                              rule.enabled
                                ? 'bg-[var(--primary)]/10 text-[var(--primary)] hover:bg-[#DBEAFE]'
                                : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                            )}
                          >
                            {rule.enabled ? t('metrics.fallbackEnabled') : t('metrics.fallbackDisabled')}
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              </section>

              {/* Recent Runs */}
              <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                <div className="border-b border-[rgba(16,27,30,0.09)] pb-3 text-[14px] font-semibold text-[#101B1E]">
                  {t('metrics.recentRunsTitle', { count: metrics?.recent_runs.length ?? 0 })}
                </div>
                <div className="overflow-x-auto">
                  <table className="w-full text-left text-[13px]">
                    <thead className="border-b border-[rgba(16,27,30,0.09)] text-[12px] text-[#64767E]">
                      <tr>
                        <th className="py-2.5 pr-4 font-medium">{t('metrics.colTime')}</th>
                        <th className="py-2.5 pr-4 font-medium">{t('metrics.colModel')}</th>
                        <th className="py-2.5 pr-4 font-medium">{t('metrics.colStatus')}</th>
                        <th className="py-2.5 pr-4 font-medium">{t('metrics.colLatency')}</th>
                        <th className="py-2.5 font-medium">{t('metrics.colTokens')}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[rgba(16,27,30,0.08)] tabular-nums">
                      {(metrics?.recent_runs ?? []).map((r) => (
                        <tr key={r.id}>
                          <td className="py-2.5 pr-4 text-[#64767E]">{formatTime(r.created_at)}</td>
                          <td className="py-2.5 pr-4 font-mono text-[12px] text-[#101B1E]">{r.model_name}</td>
                          <td className="py-2.5 pr-4 text-[#101B1E]">{formatExecutionStatus(r.outcome, locale)}</td>
                          <td className="py-2.5 pr-4 text-[#4A5A60]">{r.latency_ms} ms</td>
                          <td className="py-2.5 text-[#4A5A60]">
                            {r.prompt_tokens} / {r.completion_tokens}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </section>

              {/* Audit Logs */}
              {audits.length > 0 && (
                <section className="rounded-2xl border border-[rgba(16,27,30,0.09)] bg-[var(--card)] p-5">
                  <div className="border-b border-[rgba(16,27,30,0.09)] pb-3 text-[14px] font-semibold text-[#101B1E]">
                    {t('metrics.auditTitle', { count: audits.length })}
                  </div>
                  <div className="divide-y divide-[rgba(16,27,30,0.08)]">
                    {audits.map((a) => (
                      <div key={a.id} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-xs">
                        <div className="flex flex-wrap items-center gap-2.5">
                          <span className="text-[12px] font-medium text-[#101B1E]">{formatAuditActionLabel(a.action, locale)}</span>
                          <span className="text-[#4A5A60]">
                            {a.actor_type}:{a.actor_id.slice(0, 8)} → {a.resource_type}:{a.resource_id.slice(0, 8)}
                          </span>
                        </div>
                        <span className="text-[#64767E] tabular-nums">{formatTime(a.created_at)}</span>
                      </div>
                    ))}
                  </div>
                </section>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  )
}

function MetricCard({
  icon,
  label,
  value,
  sub,
}: {
  icon: React.ReactNode
  label: string
  value: string
  sub: string
}) {
  return (
    <div className="px-4 py-4">
      <div className="flex items-center justify-between text-[12px] text-[#64767E]">
        <span>{label}</span>
        {icon}
      </div>
      <div className="mt-1.5 text-[20px] font-semibold text-[#101B1E] tabular-nums">{value}</div>
      <div className="mt-0.5 text-[12px] text-[#64767E]">{sub}</div>
    </div>
  )
}
