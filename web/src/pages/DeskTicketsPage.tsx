import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  AlertCircle,
  BellRing,
  CheckCircle2,
  ClipboardList,
  Clock,
  PauseCircle,
  PlayCircle,
  Plus,
  Send,
  UserCheck,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type {
  Principal,
  TicketEvent,
  TicketRecord,
  TicketStats,
  WorkspaceOperator,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

const STATUS_LABELS: Record<string, { label: string; tone: string }> = {
  submitted: { label: '已提交', tone: 'bg-slate-100 text-slate-700' },
  open: { label: '待申领', tone: 'bg-amber-100 text-amber-800' },
  in_progress: { label: '处理中', tone: 'bg-blue-100 text-blue-800' },
  on_hold: { label: '已挂起', tone: 'bg-purple-100 text-purple-800' },
  resolved: { label: '已完结', tone: 'bg-emerald-100 text-emerald-800' },
}

const PRIORITY_LABELS: Record<string, { label: string; tone: string }> = {
  low: { label: '低', tone: 'bg-slate-100 text-slate-600' },
  normal: { label: '一般', tone: 'bg-sky-50 text-sky-700' },
  urgent: { label: '紧急', tone: 'bg-amber-100 text-amber-800' },
  critical: { label: '非常紧急', tone: 'bg-rose-100 text-rose-800' },
}

const CATEGORY_LABELS: Record<string, string> = {
  refund: '退款/售后',
  shipping: '物流理赔',
  invoice: '发票补开',
  complaint: '客诉升级',
  general: '其他咨询',
}

export function DeskTicketsPage() {
  const { token } = useOutletContext<DeskContext>()
  const [statusFilter, setStatusFilter] = useState('')
  const [onlyMine, setOnlyMine] = useState(false)
  const [tickets, setTickets] = useState<TicketRecord[]>([])
  const [stats, setStats] = useState<TicketStats | null>(null)
  const [operators, setOperators] = useState<WorkspaceOperator[]>([])
  const [activeId, setActiveId] = useState('')
  const [detail, setDetail] = useState<{ ticket: TicketRecord; events: TicketEvent[] } | null>(null)
  const [replyBody, setReplyBody] = useState('')
  const [transferTarget, setTransferTarget] = useState('')
  const [busy, setBusy] = useState(false)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [newTitle, setNewTitle] = useState('')
  const [newDesc, setNewDesc] = useState('')
  const [newCategory, setNewCategory] = useState('refund')
  const [newPriority, setNewPriority] = useState('normal')

  const refreshList = useCallback(async () => {
    if (!token) return
    const res = await deskApi.listTickets(token, { status: statusFilter, mine: onlyMine })
    const list = res.tickets ?? []
    setTickets(list)
    setStats(res.stats ?? null)
    if (list.length > 0 && (!activeId || !list.some((t) => t.id === activeId))) {
      setActiveId(list[0].id)
    }
  }, [token, statusFilter, onlyMine, activeId])

  const refreshDetail = useCallback(
    async (id: string) => {
      if (!token || !id) return
      const d = await deskApi.getTicket(token, id)
      setDetail(d)
    },
    [token],
  )

  useEffect(() => {
    void refreshList()
  }, [refreshList])

  useEffect(() => {
    if (token) {
      deskApi.listOperators(token).then(setOperators).catch(() => {})
    }
  }, [token])

  useEffect(() => {
    if (activeId) void refreshDetail(activeId)
  }, [activeId, refreshDetail])

  const runAction = async (fn: () => Promise<unknown>) => {
    setBusy(true)
    setErrorMsg(null)
    try {
      await fn()
      await Promise.all([refreshList(), activeId ? refreshDetail(activeId) : Promise.resolve()])
    } catch (e: unknown) {
      setErrorMsg(e instanceof Error ? e.message : '操作失败')
    } finally {
      setBusy(false)
    }
  }

  const handleCreate = async () => {
    if (!newTitle.trim()) return
    await runAction(async () => {
      const created = await deskApi.createTicket(token, {
        title: newTitle.trim(),
        description: newDesc.trim(),
        category: newCategory,
        priority: newPriority,
      })
      setCreateOpen(false)
      setNewTitle('')
      setNewDesc('')
      setActiveId(created.id)
    })
  }

  const activeTicket = detail?.ticket ?? null
  const isOverdue =
    activeTicket &&
    activeTicket.status !== 'resolved' &&
    new Date(activeTicket.sla_due_at).getTime() < Date.now()

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-slate-50">
      {/* Header + KPI Strip */}
      <header className="border-b border-slate-200 bg-white px-6 py-4">
        <div className="flex items-center justify-between">
          <div>
            <h1 className="flex items-center gap-2 text-base font-semibold text-slate-900">
              <ClipboardList className="h-5 w-5 text-teal-700" />
              工单管理中心
            </h1>
            <p className="mt-0.5 text-xs text-slate-500">
              支持唯一键幂等创建、Redis 分布式锁防并发抢单、SLA 催办升级与全链路时间线审计
            </p>
          </div>
          <button
            type="button"
            onClick={() => setCreateOpen(true)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800"
          >
            <Plus className="h-4 w-4" />
            新建工单
          </button>
        </div>

        {stats && (
          <div className="mt-4 grid grid-cols-5 gap-3">
            {[
              { label: '总工单', value: stats.total_tickets, tone: 'text-slate-900' },
              { label: '待申领', value: stats.open_tickets, tone: 'text-amber-700' },
              { label: '处理中', value: stats.in_progress_tickets, tone: 'text-blue-700' },
              { label: '已完结', value: stats.resolved_tickets, tone: 'text-emerald-700' },
              { label: 'SLA 超时', value: stats.sla_breached_tickets, tone: 'text-rose-700' },
            ].map((k) => (
              <div key={k.label} className="rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5">
                <div className="text-[11px] text-slate-500">{k.label}</div>
                <div className={cn('mt-0.5 text-xl font-semibold tabular-nums', k.tone)}>{k.value}</div>
              </div>
            ))}
          </div>
        )}
      </header>

      {/* Split Master-Detail Body */}
      <div className="grid min-h-0 flex-1 grid-cols-12 overflow-hidden">
        {/* Left List */}
        <section className="col-span-4 flex min-h-0 flex-col border-r border-slate-200 bg-white">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 px-4 py-2.5">
            <div className="flex flex-wrap gap-1">
              {[
                { id: '', label: '全部' },
                { id: 'open', label: '待申领' },
                { id: 'in_progress', label: '处理中' },
                { id: 'on_hold', label: '已挂起' },
                { id: 'resolved', label: '已完结' },
              ].map((t) => (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setStatusFilter(t.id)}
                  className={cn(
                    'rounded-md px-2 py-1 text-[11px] font-medium',
                    statusFilter === t.id
                      ? 'bg-slate-900 text-white'
                      : 'bg-slate-100 text-slate-600 hover:bg-slate-200',
                  )}
                >
                  {t.label}
                </button>
              ))}
            </div>
            <label className="flex items-center gap-1.5 text-[11px] text-slate-600">
              <input
                type="checkbox"
                checked={onlyMine}
                onChange={(e) => setOnlyMine(e.target.checked)}
                className="rounded border-slate-300"
              />
              我受理的
            </label>
          </div>

          <div className="flex-1 divide-y divide-slate-100 overflow-y-auto">
            {tickets.length === 0 ? (
              <div className="p-8 text-center text-xs text-slate-400">暂无符合条件的工单</div>
            ) : (
              tickets.map((t) => {
                const st = STATUS_LABELS[t.status] ?? { label: t.status, tone: 'bg-slate-100 text-slate-700' }
                const pr = PRIORITY_LABELS[t.priority] ?? { label: t.priority, tone: 'bg-slate-100 text-slate-700' }
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => setActiveId(t.id)}
                    className={cn(
                      'w-full px-4 py-3 text-left transition-colors',
                      activeId === t.id ? 'bg-teal-50/70' : 'hover:bg-slate-50',
                    )}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <span className="line-clamp-1 text-xs font-semibold text-slate-900">{t.title}</span>
                      <span className={cn('shrink-0 rounded px-1.5 py-0.5 text-[10px] font-semibold', pr.tone)}>
                        {pr.label}
                      </span>
                    </div>
                    <div className="mt-1.5 flex items-center justify-between text-[11px] text-slate-500">
                      <span>{CATEGORY_LABELS[t.category] ?? t.category}</span>
                      <div className="flex items-center gap-1.5">
                        {t.urge_count > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 text-[10px] font-medium text-rose-700">
                            催办×{t.urge_count}
                          </span>
                        )}
                        <span className={cn('rounded px-1.5 py-0.5 text-[10px] font-medium', st.tone)}>
                          {st.label}
                        </span>
                      </div>
                    </div>
                  </button>
                )
              })
            )}
          </div>
        </section>

        {/* Right Detail & Timeline */}
        <section className="col-span-8 flex min-h-0 flex-col overflow-hidden bg-slate-50">
          {activeTicket ? (
            <>
              <div className="border-b border-slate-200 bg-white px-6 py-4">
                <div className="flex items-start justify-between gap-4">
                  <div>
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-xs text-slate-400">#{activeTicket.id.slice(0, 8)}</span>
                      <span
                        className={cn(
                          'rounded px-2 py-0.5 text-[11px] font-semibold',
                          (STATUS_LABELS[activeTicket.status] ?? { tone: 'bg-slate-100' }).tone,
                        )}
                      >
                        {(STATUS_LABELS[activeTicket.status] ?? { label: activeTicket.status }).label}
                      </span>
                      <span
                        className={cn(
                          'rounded px-2 py-0.5 text-[11px] font-semibold',
                          (PRIORITY_LABELS[activeTicket.priority] ?? { tone: 'bg-slate-100' }).tone,
                        )}
                      >
                        优先级: {(PRIORITY_LABELS[activeTicket.priority] ?? { label: activeTicket.priority }).label}
                      </span>
                      {isOverdue && (
                        <span className="inline-flex items-center gap-1 rounded bg-rose-100 px-2 py-0.5 text-[11px] font-semibold text-rose-700">
                          <AlertCircle className="h-3 w-3" />
                          SLA 已超时
                        </span>
                      )}
                    </div>
                    <h2 className="mt-1.5 text-base font-semibold text-slate-900">{activeTicket.title}</h2>
                    {activeTicket.description && (
                      <p className="mt-1 text-xs leading-relaxed text-slate-600">{activeTicket.description}</p>
                    )}
                    <div className="mt-2 flex flex-wrap items-center gap-4 text-[11px] text-slate-500">
                      <span className="inline-flex items-center gap-1">
                        <Clock className="h-3.5 w-3.5" />
                        SLA 截止：{new Date(activeTicket.sla_due_at).toLocaleString('zh-CN')}
                      </span>
                      <span>分类：{CATEGORY_LABELS[activeTicket.category] ?? activeTicket.category}</span>
                      {activeTicket.urge_count > 0 && (
                        <span className="font-medium text-rose-700">已催办 {activeTicket.urge_count} 次</span>
                      )}
                    </div>
                  </div>
                </div>

                {/* Lifecycle Action Bar */}
                <div className="mt-3.5 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3">
                  {(activeTicket.status === 'open' || activeTicket.status === 'submitted') && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void runAction(() => deskApi.claimTicket(token, activeTicket.id))}
                      className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-blue-700 disabled:opacity-40"
                    >
                      <UserCheck className="h-3.5 w-3.5" />
                      申领工单
                    </button>
                  )}
                  {activeTicket.status === 'in_progress' && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'on_hold', '等待外部核实，暂挂工单'))
                      }
                      className="inline-flex items-center gap-1 rounded-lg border border-purple-200 bg-purple-50 px-3 py-1.5 text-xs font-medium text-purple-800 hover:bg-purple-100"
                    >
                      <PauseCircle className="h-3.5 w-3.5" />
                      挂起
                    </button>
                  )}
                  {activeTicket.status === 'on_hold' && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'in_progress', '恢复处理工单'))
                      }
                      className="inline-flex items-center gap-1 rounded-lg border border-blue-200 bg-blue-50 px-3 py-1.5 text-xs font-medium text-blue-800 hover:bg-blue-100"
                    >
                      <PlayCircle className="h-3.5 w-3.5" />
                      恢复处理
                    </button>
                  )}
                  {activeTicket.status !== 'resolved' && (
                    <>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void runAction(() => deskApi.urgeTicket(token, activeTicket.id, 'SLA 催办升级'))}
                        className="inline-flex items-center gap-1 rounded-lg border border-amber-300 bg-amber-50 px-3 py-1.5 text-xs font-medium text-amber-800 hover:bg-amber-100"
                      >
                        <BellRing className="h-3.5 w-3.5" />
                        催办升级
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'resolved', '问题已闭环解决'))
                        }
                        className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700"
                      >
                        <CheckCircle2 className="h-3.5 w-3.5" />
                        完结工单
                      </button>
                      {operators.length > 0 && (
                        <div className="ml-auto flex items-center gap-1.5">
                          <select
                            value={transferTarget}
                            onChange={(e) => setTransferTarget(e.target.value)}
                            className="rounded-lg border border-slate-300 bg-white px-2 py-1 text-xs"
                          >
                            <option value="">转交坐席...</option>
                            {operators.map((op) => (
                              <option key={op.id} value={op.id}>
                                {op.name} ({op.role})
                              </option>
                            ))}
                          </select>
                          <button
                            type="button"
                            disabled={busy || !transferTarget}
                            onClick={() =>
                              void runAction(async () => {
                                await deskApi.transferTicket(token, activeTicket.id, transferTarget)
                                setTransferTarget('')
                              })
                            }
                            className="rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-40"
                          >
                            转交
                          </button>
                        </div>
                      )}
                    </>
                  )}
                </div>
                {errorMsg && (
                  <div className="mt-2 rounded-lg border border-rose-200 bg-rose-50 px-3 py-1.5 text-xs text-rose-700">
                    {errorMsg}
                  </div>
                )}
              </div>

              {/* Timeline */}
              <div className="flex-1 space-y-3 overflow-y-auto p-6">
                {(detail?.events ?? []).map((ev) => (
                  <div key={ev.id} className="rounded-xl border border-slate-200 bg-white p-3.5 text-xs">
                    <div className="flex items-center justify-between text-[11px] text-slate-500">
                      <span className="font-mono font-semibold text-teal-800">{ev.event_type}</span>
                      <span>{formatTime(ev.created_at)}</span>
                    </div>
                    <div className="mt-1.5 whitespace-pre-wrap text-slate-800">{ev.body}</div>
                  </div>
                ))}
              </div>

              {/* Reply Composer */}
              {activeTicket.status !== 'resolved' && (
                <div className="border-t border-slate-200 bg-white p-4">
                  <div className="flex gap-2">
                    <textarea
                      rows={2}
                      value={replyBody}
                      onChange={(e) => setReplyBody(e.target.value)}
                      placeholder="记录工单跟进进展或处理结果..."
                      className="flex-1 resize-none rounded-xl border border-slate-300 bg-slate-50 px-3 py-2 text-sm focus:border-teal-600 focus:bg-white focus:outline-none"
                    />
                    <button
                      type="button"
                      disabled={busy || !replyBody.trim()}
                      onClick={() =>
                        void runAction(async () => {
                          await deskApi.replyTicket(token, activeTicket.id, replyBody.trim())
                          setReplyBody('')
                        })
                      }
                      className="inline-flex items-center gap-1.5 self-end rounded-xl bg-teal-700 px-4 py-2.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-40"
                    >
                      <Send className="h-3.5 w-3.5" />
                      追加跟进
                    </button>
                  </div>
                </div>
              )}
            </>
          ) : (
            <div className="flex flex-1 items-center justify-center text-sm text-slate-400">
              从左侧选择一个工单查看详情与时间线
            </div>
          )}
        </section>
      </div>

      {/* Create Ticket Modal */}
      {createOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">新建售后工单</h3>
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded p-1 text-slate-400 hover:bg-slate-100"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-3 text-xs">
              <div>
                <label className="mb-1 block font-medium text-slate-700">工单标题</label>
                <input
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="例如：订单 ORD-20001 顺丰滞留理赔核实"
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-teal-600 focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block font-medium text-slate-700">分类</label>
                  <select
                    value={newCategory}
                    onChange={(e) => setNewCategory(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-2 text-xs"
                  >
                    <option value="refund">退款/售后</option>
                    <option value="shipping">物流理赔</option>
                    <option value="invoice">发票补开</option>
                    <option value="complaint">客诉升级</option>
                    <option value="general">其他咨询</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium text-slate-700">优先级</label>
                  <select
                    value={newPriority}
                    onChange={(e) => setNewPriority(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-2 text-xs"
                  >
                    <option value="low">低</option>
                    <option value="normal">一般</option>
                    <option value="urgent">紧急</option>
                    <option value="critical">非常紧急</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">问题描述</label>
                <textarea
                  rows={3}
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-teal-600 focus:outline-none"
                />
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded-lg border border-slate-300 px-3.5 py-1.5 text-xs font-medium text-slate-700"
              >
                取消
              </button>
              <button
                type="button"
                disabled={busy || !newTitle.trim()}
                onClick={() => void handleCreate()}
                className="rounded-lg bg-teal-700 px-4 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-40"
              >
                确认创建
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
