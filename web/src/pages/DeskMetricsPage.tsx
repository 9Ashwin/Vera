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
import type {
  AuditLogRow,
  FallbackRule,
  FeedbackRow,
  MetricsResponse,
  Principal,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskMetricsPage() {
  const { token, operator } = useOutletContext<DeskContext>()
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null)
  const [audits, setAudits] = useState<AuditLogRow[]>([])
  const [badcases, setBadcases] = useState<FeedbackRow[]>([])
  const [rules, setRules] = useState<FallbackRule[]>([])
  const [notice, setNotice] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    if (!token) return
    const [m, fb, r] = await Promise.all([
      deskApi.getMetrics(token).catch(() => null),
      deskApi.listFeedback(token, 'down', '').catch(() => ({ feedback: [] as FeedbackRow[] })),
      deskApi.listFallbackRules(token).catch(() => [] as FallbackRule[]),
    ])
    if (m) setMetrics(m)
    setBadcases(fb.feedback ?? [])
    setRules(r)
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
    const slug = `badcase-${row.id.slice(0, 8)}`
    const title = `Badcase 补充规范：${row.reason || row.id.slice(0, 8)}`
    const content = `# ${title}\n\n- 关联会话：${row.conversation_id}\n- 访客反馈原因：${row.reason || '未填写'}\n\n## 原回复参考\n${row.assistant_content}\n\n## 修订标准答复\n请在此补充更准确、完整的官方答复口径。`
    await deskApi.upsertKnowledge(token, title, slug, content)
    await deskApi.updateFeedbackStatus(token, row.id, 'resolved')
    setNotice(`已沉淀至知识库（${slug}）并标记解决`)
    await refresh()
  }

  const handlePromoteToEval = async (row: FeedbackRow) => {
    await deskApi.promoteFeedbackToEval(token, row.id)
    setNotice('已将该 Badcase 回流加入默认回归评测集（/desk/evals）')
    await refresh()
  }

  const handleToggleRule = async (rule: FallbackRule) => {
    await deskApi.toggleFallbackRule(token, rule.id, !rule.enabled)
    await refresh()
  }

  const s = metrics?.summary

  return (
    <div className="h-full overflow-y-auto p-6">
      <div className="mx-auto max-w-5xl space-y-6">
        <div>
          <h1 className="text-lg font-semibold text-slate-900">运行指标与审计日志</h1>
          <p className="mt-0.5 text-xs text-slate-500">
            由 MAF OpenTelemetry 中间件与 PostgreSQL agent_runs / audit_logs 实时采集
          </p>
        </div>

        {/* Summary Cards */}
        <div className="grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
          <MetricCard
            icon={<Activity className="h-4 w-4 text-teal-700" />}
            label="累计 AI 轮次"
            value={String(s?.total_runs ?? 0)}
            sub={`解决率 ${((s?.resolution_rate ?? 0) * 100).toFixed(1)}%`}
          />
          <MetricCard
            icon={<ShieldCheck className="h-4 w-4 text-amber-600" />}
            label="待审批 / 转人工"
            value={`${s?.awaiting_approval_runs ?? 0} / ${s?.handed_off_runs ?? 0}`}
            sub={`转人工率 ${((s?.handoff_rate ?? 0) * 100).toFixed(1)}%`}
          />
          <MetricCard
            icon={<Clock className="h-4 w-4 text-blue-600" />}
            label="平均响应延迟"
            value={`${(s?.avg_latency_ms ?? 0).toFixed(0)} ms`}
            sub={`工具调用 ${s?.total_tool_calls ?? 0} 次`}
          />
          <MetricCard
            icon={<ClipboardList className="h-4 w-4 text-indigo-600" />}
            label="工单 (待办/总计)"
            value={`${(metrics?.tickets?.open_tickets ?? 0) + (metrics?.tickets?.in_progress_tickets ?? 0)} / ${metrics?.tickets?.total_tickets ?? 0}`}
            sub={`SLA 超时 ${metrics?.tickets?.sla_breached_tickets ?? 0}`}
          />
          <MetricCard
            icon={<ThumbsUp className="h-4 w-4 text-emerald-600" />}
            label="回复好评率"
            value={
              metrics?.feedback?.total_feedback
                ? `${((s?.feedback_positive_rate ?? 0) * 100).toFixed(0)}%`
                : '—'
            }
            sub={`待复盘负反馈 ${metrics?.feedback?.open_badcases ?? 0}`}
          />
          <MetricCard
            icon={<Cpu className="h-4 w-4 text-slate-700" />}
            label="降级规则命中"
            value={String(s?.fallback_hits ?? 0)}
            sub={`Token ${s?.total_prompt_tokens ?? 0}/${s?.total_completion_tokens ?? 0}`}
          />
        </div>

        {notice && (
          <div className="rounded-lg border border-emerald-200 bg-emerald-50 px-4 py-2 text-xs text-emerald-800">
            {notice}
          </div>
        )}

        {/* Negative Feedback / Badcase Queue */}
        <div className="rounded-xl border border-slate-200 bg-white">
          <div className="flex items-center justify-between border-b border-slate-200 px-4 py-3">
            <div className="flex items-center gap-2 text-sm font-semibold text-slate-900">
              <ThumbsDown className="h-4 w-4 text-rose-600" />
              负反馈 / Badcase 复盘队列 ({badcases.length})
            </div>
            <span className="text-xs text-slate-500">支持一键沉淀到知识库形成数据闭环</span>
          </div>
          {badcases.length === 0 ? (
            <div className="p-6 text-center text-xs text-slate-400">暂无访客点踩记录</div>
          ) : (
            <div className="divide-y divide-slate-100">
              {badcases.map((row) => (
                <div key={row.id} className="flex flex-col gap-2 px-4 py-3 text-xs sm:flex-row sm:items-start sm:justify-between">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex items-center gap-2">
                      <span className="rounded bg-rose-50 px-2 py-0.5 font-medium text-rose-700">
                        原因：{row.reason || '未填写'}
                      </span>
                      <span
                        className={cn(
                          'rounded px-1.5 py-0.5 text-[10px] font-semibold',
                          row.status === 'resolved'
                            ? 'bg-emerald-100 text-emerald-800'
                            : row.status === 'reviewed'
                              ? 'bg-blue-100 text-blue-800'
                              : 'bg-amber-100 text-amber-800',
                        )}
                      >
                        {row.status}
                      </span>
                      <span className="text-[11px] text-slate-400">{formatTime(row.created_at)}</span>
                    </div>
                    <p className="line-clamp-2 text-slate-600">{row.assistant_content}</p>
                  </div>
                  {row.status !== 'resolved' && (
                    <div className="flex shrink-0 items-center gap-1.5">
                      <button
                        type="button"
                        onClick={() => void handlePromoteToEval(row)}
                        className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1 text-[11px] font-medium text-indigo-800 hover:bg-indigo-100"
                      >
                        <FlaskConical className="h-3 w-3" />
                        加入评测集
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleMarkFeedback(row.id, 'reviewed')}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-50"
                      >
                        <CheckCircle2 className="h-3 w-3" />
                        已复盘
                      </button>
                      {operator?.role === 'admin' && (
                        <button
                          type="button"
                          onClick={() => void handlePromoteToKB(row)}
                          className="inline-flex items-center gap-1 rounded-lg bg-teal-700 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-teal-800"
                        >
                          <BookPlus className="h-3 w-3" />
                          沉淀到知识库
                        </button>
                      )}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>

        {/* Deterministic Fallback Rules */}
        <div className="rounded-xl border border-slate-200 bg-white">
          <div className="flex items-center justify-between border-b border-slate-200 px-4 py-3">
            <div className="flex items-center gap-2 text-sm font-semibold text-slate-900">
              <ShieldAlert className="h-4 w-4 text-amber-600" />
              高可用降级规则链 ({rules.length})
            </div>
            <span className="text-xs text-slate-500">
              LLM 全熔断时按 关键词(ALL/PART+10x长度保护) → 菜单引导 → 自动转人工 降级
            </span>
          </div>
          <div className="divide-y divide-slate-100">
            {rules.map((rule) => (
              <div key={rule.id} className="flex items-center justify-between gap-4 px-4 py-3 text-xs">
                <div className="min-w-0 flex-1">
                  <div className="flex items-center gap-2">
                    <span className="font-semibold text-slate-900">{rule.name}</span>
                    <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] text-slate-600">
                      {rule.match_mode.toUpperCase()}
                    </span>
                    <span className="text-[11px] text-slate-500">
                      关键词：{rule.keywords.join(' / ')}
                    </span>
                  </div>
                  <p className="mt-1 line-clamp-1 text-[11px] text-slate-500">{rule.response_text}</p>
                </div>
                <div className="flex shrink-0 items-center gap-3">
                  <span className="font-mono text-[11px] text-slate-600">命中 {rule.hit_count} 次</span>
                  {operator?.role === 'admin' && (
                    <button
                      type="button"
                      onClick={() => void handleToggleRule(rule)}
                      className={cn(
                        'rounded-full px-2.5 py-1 text-[11px] font-medium transition-colors',
                        rule.enabled
                          ? 'bg-emerald-100 text-emerald-800 hover:bg-emerald-200'
                          : 'bg-slate-200 text-slate-600 hover:bg-slate-300',
                      )}
                    >
                      {rule.enabled ? '已启用' : '已停用'}
                    </button>
                  )}
                </div>
              </div>
            ))}
          </div>
        </div>

        {/* Recent Runs */}
        <div className="rounded-xl border border-slate-200 bg-white">
          <div className="border-b border-slate-200 px-4 py-3 text-sm font-semibold text-slate-900">
            近期 Assistant 运行轨迹 ({metrics?.recent_runs.length ?? 0})
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-slate-200 bg-slate-50 text-slate-500">
                <tr>
                  <th className="px-4 py-2 font-medium">时间</th>
                  <th className="px-4 py-2 font-medium">模型槽位 / 模型</th>
                  <th className="px-4 py-2 font-medium">结果</th>
                  <th className="px-4 py-2 font-medium">耗时</th>
                  <th className="px-4 py-2 font-medium">Tokens (In/Out)</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 tabular-nums">
                {(metrics?.recent_runs ?? []).map((r) => (
                  <tr key={r.id}>
                    <td className="px-4 py-2.5 text-slate-500">{formatTime(r.created_at)}</td>
                    <td className="px-4 py-2.5 font-mono text-slate-800">
                      {r.model_slot} · {r.model_name}
                    </td>
                    <td className="px-4 py-2.5 font-medium text-slate-800">{r.outcome}</td>
                    <td className="px-4 py-2.5 text-slate-600">{r.latency_ms} ms</td>
                    <td className="px-4 py-2.5 text-slate-600">
                      {r.prompt_tokens} / {r.completion_tokens}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>

        {/* Audit Logs */}
        {audits.length > 0 && (
          <div className="rounded-xl border border-slate-200 bg-white">
            <div className="border-b border-slate-200 px-4 py-3 text-sm font-semibold text-slate-900">
              工作区安全审计日志 ({audits.length})
            </div>
            <div className="divide-y divide-slate-100">
              {audits.map((a) => (
                <div key={a.id} className="flex items-center justify-between px-4 py-2.5 text-xs">
                  <div className="flex items-center gap-2.5">
                    <span className="rounded bg-slate-100 px-2 py-0.5 font-mono font-medium text-slate-700">
                      {a.action}
                    </span>
                    <span className="text-slate-600">
                      {a.actor_type}:{a.actor_id.slice(0, 8)} → {a.resource_type}:
                      {a.resource_id.slice(0, 8)}
                    </span>
                  </div>
                  <span className="text-slate-400 tabular-nums">{formatTime(a.created_at)}</span>
                </div>
              ))}
            </div>
          </div>
        )}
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
    <div className="rounded-xl border border-slate-200 bg-white p-4">
      <div className="flex items-center justify-between text-xs text-slate-500">
        <span>{label}</span>
        {icon}
      </div>
      <div className="mt-2 text-xl font-semibold text-slate-900 tabular-nums">{value}</div>
      <div className="mt-1 text-[11px] text-slate-500">{sub}</div>
    </div>
  )
}
