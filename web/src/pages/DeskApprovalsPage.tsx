import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { Check, ShieldAlert, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { ApprovalRecord, Principal } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskApprovalsPage() {
  const { token } = useOutletContext<DeskContext>()
  const [approvals, setApprovals] = useState<ApprovalRecord[]>([])
  const [statusFilter, setStatusFilter] = useState<string>('pending')
  const [busyId, setBusyId] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    if (!token) return
    const rows = await deskApi.listApprovals(token, statusFilter)
    setApprovals(rows)
  }, [token, statusFilter])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleDecide = async (id: string, approve: boolean) => {
    setBusyId(id)
    setNotice(null)
    try {
      const res = await deskApi.decideApproval(
        token,
        id,
        approve,
        approve ? '坐席审核通过' : '坐席驳回',
      )
      if (res.uncertain) {
        setNotice('上游网关超时，账本已标记为 uncertain 并禁止自动重试，请人工核对单据。')
      } else {
        setNotice(approve ? '已批准并通过幂等账本执行。' : '已驳回该申请。')
      }
      await refresh()
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="h-full overflow-y-auto p-6">
      <div className="mx-auto max-w-5xl">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="text-lg font-semibold text-slate-900">分级审批队列</h1>
            <p className="mt-0.5 text-xs text-slate-500">
              限额内（≤¥500）由访客自助 Confirmation；超限额（&gt;¥500）由坐席在此 Approval 并落审计日志
            </p>
          </div>
          <div className="flex gap-1.5">
            {[
              { id: 'pending', label: '待处理' },
              { id: 'approved', label: '已通过' },
              { id: 'rejected', label: '已驳回' },
              { id: '', label: '全部' },
            ].map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => setStatusFilter(t.id)}
                className={cn(
                  'rounded-lg px-3 py-1.5 text-xs font-medium',
                  statusFilter === t.id
                    ? 'bg-slate-900 text-white'
                    : 'border border-slate-200 bg-white text-slate-600 hover:bg-slate-50',
                )}
              >
                {t.label}
              </button>
            ))}
          </div>
        </div>

        {notice && (
          <div className="mt-4 rounded-xl border border-teal-200 bg-teal-50 px-4 py-2.5 text-xs text-teal-900">
            {notice}
          </div>
        )}

        <div className="mt-5 space-y-3">
          {approvals.length === 0 && (
            <div className="rounded-xl border border-slate-200 bg-white p-10 text-center text-sm text-slate-400">
              暂无匹配的审批记录
            </div>
          )}
          {approvals.map((app) => (
            <div
              key={app.id}
              className="flex flex-col justify-between gap-4 rounded-xl border border-slate-200 bg-white p-4 sm:flex-row sm:items-center"
            >
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <ShieldAlert className="h-4 w-4 text-amber-600" />
                  <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-[11px] font-medium text-slate-700">
                    {app.tool_name}
                  </span>
                  <span
                    className={cn(
                      'rounded-full px-2 py-0.5 text-[11px] font-medium',
                      app.kind === 'approval'
                        ? 'bg-amber-100 text-amber-900'
                        : 'bg-teal-100 text-teal-900',
                    )}
                  >
                    {app.kind === 'approval' ? '坐席 Approval' : '访客 Confirmation'}
                  </span>
                  <span className="text-xs text-slate-400 tabular-nums">
                    {formatTime(app.created_at)}
                  </span>
                </div>
                <p className="text-sm font-medium text-slate-900">{app.summary}</p>
                <div className="font-mono text-[11px] text-slate-500">
                  会话 #{app.conversation_id.slice(0, 8)} · 状态：{app.status}
                </div>
              </div>

              {app.status === 'pending' && (
                <div className="flex shrink-0 gap-2">
                  <button
                    type="button"
                    disabled={busyId === app.id}
                    onClick={() => void handleDecide(app.id, true)}
                    className="inline-flex items-center gap-1 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-40"
                  >
                    <Check className="h-3.5 w-3.5" />
                    批准执行
                  </button>
                  <button
                    type="button"
                    disabled={busyId === app.id}
                    onClick={() => void handleDecide(app.id, false)}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                  >
                    <X className="h-3.5 w-3.5" />
                    驳回
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
