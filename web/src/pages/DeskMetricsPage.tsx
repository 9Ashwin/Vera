import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  Activity,
  BookPlus,
  CheckCircle2,
  ClipboardList,
  Clock,
  Cpu,
  FlaskConical,
  ShieldAlert,
  ShieldCheck,
  ThumbsDown,
  ThumbsUp,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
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
  const { t } = useI18n()
  const [tab, setTab] = useState<'overview' | 'qa'>('overview')
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null)
  const [audits, setAudits] = useState<AuditLogRow[]>([])
  const [badcases, setBadcases] = useState<FeedbackRow[]>([])
  const [rules, setRules] = useState<FallbackRule[]>([])
  const [qaReports, setQaReports] = useState<QAReport[]>([])
  const [qaSummary, setQaSummary] = useState<QASummary | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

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
    if (operator?.role === 'admin') {
      deskApi.listAuditLogs(token, 30).then(setAudits).catch(() => {})
    }
  }, [token, operator?.role])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleMarkFeedback = async (id: string, status: 'reviewed' | 'resolved') => {
    await deskApi.updateFeedbackStatus(token, id, status)
    setNotice('已更新反馈复盘状态')
    await refresh()
  }

  const handlePromoteToKB = async (row: FeedbackRow) => {
    const slug = `feedback-${row.id.slice(0, 8)}`
    const title = `服务答复补充：${row.reason || row.id.slice(0, 8)}`
    const content = `# ${title}\n\n- 关联会话：${row.conversation_id}\n- 客户反馈原因：${row.reason || '未填写'}\n\n## 原回复参考\n${row.assistant_content}\n\n## 修订标准答复\n请在此补充更准确、完整的官方答复口径。`
    await deskApi.upsertKnowledge(token, title, slug, content)
    await deskApi.updateFeedbackStatus(token, row.id, 'resolved')
    setNotice('已沉淀至知识库并标记为已解决')
    await refresh()
  }

  const handlePromoteToEval = async (row: FeedbackRow) => {
    await deskApi.promoteFeedbackToEval(token, row.id)
    setNotice('已将该差评案例加入质量评测题库')
    await refresh()
  }

  const handleToggleRule = async (rule: FallbackRule) => {
    await deskApi.toggleFallbackRule(token, rule.id, !rule.enabled)
    await refresh()
  }

  const s = metrics?.summary

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-white">
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-zinc-200/70 bg-white px-6">
        <div className="flex items-center gap-6">
          <h1 className="text-sm font-semibold tracking-tight text-zinc-900">{t('metrics.title')}</h1>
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
                  'relative py-4 text-xs font-medium transition-colors',
                  tab === item.id
                    ? 'text-zinc-950 after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-zinc-900'
                    : 'text-zinc-500 hover:text-zinc-900',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        <span className="text-[11px] text-zinc-400">
          {tab === 'qa'
            ? '会话解决后自动全量质检：政策准确性 · 安全合规 · 承诺兑现度 · 服务礼仪'
            : '实时统计接待量、自动解决率与服务质量'}
        </span>
      </header>

      <div className="flex-1 overflow-y-auto px-8 py-6">
        <div className="mx-auto max-w-[1000px] space-y-8">
          {tab === 'qa' && (
            <>
              <div className="grid grid-cols-2 divide-y divide-zinc-100 rounded-2xl border border-zinc-200/70 bg-[#FAFAFA]/60 sm:grid-cols-4 sm:divide-x sm:divide-y-0">
                <MetricCard
                  icon={<ShieldCheck className="h-3.5 w-3.5 text-zinc-400" />}
                  label="已质检会话"
                  value={String(qaSummary?.total_inspected ?? 0)}
                  sub={`待复核 ${qaSummary?.flagged_count ?? 0} 条`}
                />
                <MetricCard
                  icon={<Activity className="h-3.5 w-3.5 text-zinc-400" />}
                  label="质检均分"
                  value={(qaSummary?.avg_score ?? 0).toFixed(1)}
                  sub="满分 100 分"
                />
                <MetricCard
                  icon={<CheckCircle2 className="h-3.5 w-3.5 text-zinc-400" />}
                  label="质检合格率"
                  value={`${((qaSummary?.pass_rate ?? 0) * 100).toFixed(1)}%`}
                  sub="≥ 80 分判定合格"
                />
                <MetricCard
                  icon={<ShieldAlert className="h-3.5 w-3.5 text-zinc-400" />}
                  label="承诺兑现率"
                  value={`${((qaSummary?.promise_fulfill_rate ?? 0) * 100).toFixed(1)}%`}
                  sub="核验口头承诺与真实工具执行"
                />
              </div>

              <section>
                <div className="mb-3 flex items-center justify-between">
                  <h2 className="text-xs font-semibold text-zinc-900">全量质检明细</h2>
                  {notice && <span className="text-xs text-emerald-700">{notice}</span>}
                </div>
                {qaReports.length === 0 ? (
                  <div className="rounded-2xl border border-dashed border-zinc-200 py-14 text-center text-xs text-zinc-400">
                    暂无已解决会话质检记录；当坐席标记任意会话「已解决」后，系统将自动完成质检打分
                  </div>
                ) : (
                  <div className="divide-y divide-zinc-100 rounded-2xl border border-zinc-200/80 bg-white">
                    {qaReports.map((rep) => (
                      <div key={rep.id} className="p-4">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex items-center gap-2.5">
                            <span
                              className={cn(
                                'inline-flex h-7 w-10 items-center justify-center rounded-lg text-xs font-semibold tabular-nums',
                                rep.overall_score >= 85
                                  ? 'bg-emerald-50 text-emerald-700'
                                  : rep.overall_score >= 70
                                    ? 'bg-amber-50 text-amber-700'
                                    : 'bg-rose-50 text-rose-700',
                              )}
                            >
                              {rep.overall_score}
                            </span>
                            <div>
                              <div className="flex items-center gap-2">
                                <span className="text-xs font-semibold text-zinc-900">
                                  {rep.visitor_name}
                                </span>
                                <span className="font-mono text-[10px] text-zinc-400">
                                  #{rep.conversation_id.slice(0, 8)}
                                </span>
                                {!rep.promise_fulfilled && (
                                  <span className="rounded-full bg-rose-50 px-2 py-0.5 text-[10px] font-medium text-rose-700">
                                    承诺未兑现风险
                                  </span>
                                )}
                              </div>
                              <div className="mt-0.5 text-[11px] text-zinc-500">{rep.summary}</div>
                            </div>
                          </div>

                          <div className="flex items-center gap-2">
                            <span className="text-[11px] text-zinc-400 tabular-nums">
                              政策 {rep.policy_score} · 安全 {rep.safety_score} · 礼仪{' '}
                              {rep.etiquette_score} · 解决 {rep.resolution_score}
                            </span>
                            {rep.reviewer_status === 'flagged' ? (
                              <button
                                type="button"
                                onClick={async () => {
                                  await deskApi.markQAReviewed(token, rep.id)
                                  setNotice('已标记该质检报告为人工已复核')
                                  await refresh()
                                }}
                                className="rounded-lg bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-zinc-800"
                              >
                                标记已复核
                              </button>
                            ) : (
                              <span className="rounded-full bg-zinc-100 px-2 py-0.5 text-[10px] text-zinc-500">
                                {rep.reviewer_status === 'reviewed' ? '已复核' : '自动通过'}
                              </span>
                            )}
                          </div>
                        </div>
                        <p className="mt-2 rounded-lg bg-zinc-50 px-3 py-1.5 text-[11px] text-zinc-600">
                          质检建议：{rep.coaching_tip}
                        </p>
                      </div>
                    ))}
                  </div>
                )}
              </section>
            </>
          )}

          {tab === 'overview' && (
            <>
          {/* Calm Monochrome KPI Strip */}
          <div className="grid grid-cols-2 divide-y divide-zinc-100 rounded-2xl border border-zinc-200/70 bg-[#FAFAFA]/60 sm:grid-cols-3 sm:divide-x sm:divide-y-0 lg:grid-cols-6">
            <MetricCard
              icon={<Activity className="h-3.5 w-3.5 text-zinc-400" />}
              label="AI 轮次"
              value={String(s?.total_runs ?? 0)}
              sub={`解决率 ${((s?.resolution_rate ?? 0) * 100).toFixed(1)}%`}
            />
            <MetricCard
              icon={<ShieldCheck className="h-3.5 w-3.5 text-zinc-400" />}
              label="审批 / 转人工"
              value={`${s?.awaiting_approval_runs ?? 0} / ${s?.handed_off_runs ?? 0}`}
              sub={`转人工 ${((s?.handoff_rate ?? 0) * 100).toFixed(1)}%`}
            />
            <MetricCard
              icon={<Clock className="h-3.5 w-3.5 text-zinc-400" />}
              label="平均延迟"
              value={`${(s?.avg_latency_ms ?? 0).toFixed(0)} ms`}
              sub={`工具 ${s?.total_tool_calls ?? 0} 次`}
            />
            <MetricCard
              icon={<ClipboardList className="h-3.5 w-3.5 text-zinc-400" />}
              label="工单待办"
              value={`${(metrics?.tickets?.open_tickets ?? 0) + (metrics?.tickets?.in_progress_tickets ?? 0)} / ${metrics?.tickets?.total_tickets ?? 0}`}
              sub={`超时 ${metrics?.tickets?.sla_breached_tickets ?? 0}`}
            />
            <MetricCard
              icon={<ThumbsUp className="h-3.5 w-3.5 text-zinc-400" />}
              label="回复好评率"
              value={
                metrics?.feedback?.total_feedback
                  ? `${((s?.feedback_positive_rate ?? 0) * 100).toFixed(0)}%`
                  : '—'
              }
              sub={`待复盘 ${metrics?.feedback?.open_badcases ?? 0}`}
            />
            <MetricCard
              icon={<Cpu className="h-3.5 w-3.5 text-zinc-400" />}
              label="降级命中"
              value={String(s?.fallback_hits ?? 0)}
              sub={`Token ${s?.total_prompt_tokens ?? 0}/${s?.total_completion_tokens ?? 0}`}
            />
          </div>

          {notice && (
            <div className="rounded-lg bg-[#FAFAFA] px-4 py-2 text-xs text-zinc-700 ring-1 ring-zinc-200/70">
              {notice}
            </div>
          )}

          {/* Negative Feedback / Badcase Queue */}
          <section>
            <div className="flex items-center justify-between border-b border-zinc-100 pb-3">
              <div className="flex items-center gap-2 text-sm font-medium text-zinc-900">
                <ThumbsDown className="h-4 w-4 text-zinc-400" />
                客户差评复盘 ({badcases.length})
              </div>
              <span className="text-xs text-zinc-400">一键沉淀为评测用例或知识文档</span>
            </div>
            {badcases.length === 0 ? (
              <div className="py-8 text-center text-xs text-zinc-400">暂无访客点踩记录</div>
            ) : (
              <div className="divide-y divide-zinc-100">
                {badcases.map((row) => (
                  <div key={row.id} className="flex flex-col gap-2 py-3.5 text-xs sm:flex-row sm:items-start sm:justify-between">
                    <div className="min-w-0 flex-1 space-y-1">
                      <div className="flex items-center gap-2 text-[11px] text-zinc-500">
                        <span className="font-medium text-zinc-800">{row.reason || '未填写原因'}</span>
                        <span className="text-zinc-300">·</span>
                        <span>{row.status === 'resolved' ? '已闭环' : row.status === 'reviewed' ? '已复盘' : '待处理'}</span>
                        <span className="text-zinc-300">·</span>
                        <span className="tabular-nums text-zinc-400">{formatTime(row.created_at)}</span>
                      </div>
                      <p className="line-clamp-2 text-zinc-600">{row.assistant_content}</p>
                    </div>
                    {row.status !== 'resolved' && (
                      <div className="flex shrink-0 items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => void handlePromoteToEval(row)}
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
                        >
                          <FlaskConical className="h-3 w-3" />
                          加入评测集
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleMarkFeedback(row.id, 'reviewed')}
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
                        >
                          <CheckCircle2 className="h-3 w-3" />
                          已复盘
                        </button>
                        {operator?.role === 'admin' && (
                          <button
                            type="button"
                            onClick={() => void handlePromoteToKB(row)}
                            className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-zinc-800"
                          >
                            <BookPlus className="h-3 w-3" />
                            沉淀知识库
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
          <section>
            <div className="flex items-center justify-between border-b border-zinc-100 pb-3">
              <div className="flex items-center gap-2 text-sm font-medium text-zinc-900">
                <ShieldAlert className="h-4 w-4 text-zinc-400" />
                高可用降级规则 ({rules.length})
              </div>
              <span className="text-xs text-zinc-400">兜底问答 → 菜单引导 → 自动转人工</span>
            </div>
            <div className="divide-y divide-zinc-100">
              {rules.map((rule) => (
                <div key={rule.id} className="flex items-center justify-between gap-4 py-3 text-xs">
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-zinc-900">{rule.name}</span>
                      <span className="text-[11px] text-zinc-400">
                        关键词：{rule.keywords.join(' / ')}
                      </span>
                    </div>
                    <p className="mt-1 line-clamp-1 text-[11px] text-zinc-500">{rule.response_text}</p>
                  </div>
                  <div className="flex shrink-0 items-center gap-3">
                    <span className="text-[11px] text-zinc-400 tabular-nums">命中 {rule.hit_count} 次</span>
                    {operator?.role === 'admin' && (
                      <button
                        type="button"
                        onClick={() => void handleToggleRule(rule)}
                        className={cn(
                          'rounded-lg px-2.5 py-1 text-[11px] font-medium transition-colors',
                          rule.enabled
                            ? 'bg-zinc-900/[0.06] text-zinc-900 hover:bg-zinc-200/70'
                            : 'text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700',
                        )}
                      >
                        {rule.enabled ? '已启用' : '已停用'}
                      </button>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </section>

          {/* Recent Runs */}
          <section>
            <div className="border-b border-zinc-100 pb-3 text-sm font-medium text-zinc-900">
              近期接待记录 ({metrics?.recent_runs.length ?? 0})
            </div>
            <div className="overflow-x-auto">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-zinc-100 text-[11px] text-zinc-400">
                  <tr>
                    <th className="py-2.5 pr-4 font-medium">时间</th>
                    <th className="py-2.5 pr-4 font-medium">模型</th>
                    <th className="py-2.5 pr-4 font-medium">状态</th>
                    <th className="py-2.5 pr-4 font-medium">耗时</th>
                    <th className="py-2.5 font-medium">Tokens</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-100 tabular-nums">
                  {(metrics?.recent_runs ?? []).map((r) => (
                    <tr key={r.id}>
                      <td className="py-2.5 pr-4 text-zinc-400">{formatTime(r.created_at)}</td>
                      <td className="py-2.5 pr-4 font-mono text-zinc-700">
                        {r.model_name}
                      </td>
                      <td className="py-2.5 pr-4 text-zinc-700">{r.outcome}</td>
                      <td className="py-2.5 pr-4 text-zinc-500">{r.latency_ms} ms</td>
                      <td className="py-2.5 text-zinc-500">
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
            <section>
              <div className="border-b border-zinc-100 pb-3 text-sm font-medium text-zinc-900">
                安全审计日志 ({audits.length})
              </div>
              <div className="divide-y divide-zinc-100">
                {audits.map((a) => (
                  <div key={a.id} className="flex items-center justify-between py-2.5 text-xs">
                    <div className="flex items-center gap-2.5">
                      <span className="font-mono text-[11px] font-medium text-zinc-800">
                        {a.action}
                      </span>
                      <span className="text-zinc-500">
                        {a.actor_type}:{a.actor_id.slice(0, 8)} → {a.resource_type}:{a.resource_id.slice(0, 8)}
                      </span>
                    </div>
                    <span className="text-zinc-400 tabular-nums">{formatTime(a.created_at)}</span>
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
    <div className="px-4 py-3.5">
      <div className="flex items-center justify-between text-[11px] text-zinc-500">
        <span>{label}</span>
        {icon}
      </div>
      <div className="mt-1.5 text-lg font-semibold text-zinc-950 tabular-nums">{value}</div>
      <div className="mt-0.5 text-[11px] text-zinc-400">{sub}</div>
    </div>
  )
}
