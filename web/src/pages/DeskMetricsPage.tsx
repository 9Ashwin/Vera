import { useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { Activity, Clock, Cpu, ShieldCheck } from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { AuditLogRow, MetricsResponse, Principal } from '@/lib/types'
import { formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskMetricsPage() {
  const { token, operator } = useOutletContext<DeskContext>()
  const [metrics, setMetrics] = useState<MetricsResponse | null>(null)
  const [audits, setAudits] = useState<AuditLogRow[]>([])

  useEffect(() => {
    if (!token) return
    deskApi.getMetrics(token).then(setMetrics).catch(() => {})
    if (operator?.role === 'admin') {
      deskApi.listAuditLogs(token, 30).then(setAudits).catch(() => {})
    }
  }, [token, operator?.role])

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
        <div className="grid gap-3 sm:grid-cols-4">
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
            icon={<Cpu className="h-4 w-4 text-slate-700" />}
            label="Token 消耗 (In/Out)"
            value={`${s?.total_prompt_tokens ?? 0} / ${s?.total_completion_tokens ?? 0}`}
            sub="支持按模型槽位核算成本"
          />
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
