import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  AlertCircle,
  BellRing,
  CheckCircle2,
  Clock,
  PauseCircle,
  PlayCircle,
  Plus,
  Send,
  UserCheck,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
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

const PRIORITY_LABELS: Record<string, { label: string }> = {
  low: { label: '低' },
  normal: { label: '一般' },
  urgent: { label: '紧急' },
  critical: { label: '非常紧急' },
}

const CATEGORY_LABELS: Record<string, string> = {
  refund: '退款/售后',
  shipping: '物流理赔',
  invoice: '发票补开',
  complaint: '客诉升级',
  general: '其他咨询',
}

const TICKET_TEMPLATES = [
  {
    name: '物流破损理赔',
    title: '签收商品外包装/本体破损定损补发',
    category: 'shipping',
    priority: 'urgent',
    desc: '买家已上传开箱视频与细节照片，请核验签收 48 小时内时效并安排免费补发或全额退款。',
  },
  {
    name: '超额退款复核',
    title: '高金额订单（>¥500）售后退款财务复核',
    category: 'refund',
    priority: 'urgent',
    desc: '订单金额超过自助退款上限，需坐席核实商品完好度、物流签收记录后审批放款。',
  },
  {
    name: '电子发票补开',
    title: '企业增值税电子普通发票补开/抬头重开',
    category: 'invoice',
    priority: 'normal',
    desc: '请核对订单号、企业抬头、税号及接收邮箱，3 个工作日内推送电子发票。',
  },
  {
    name: '加急物流催促',
    title: '顺丰包裹滞留异常加急联系网点核查',
    category: 'shipping',
    priority: 'high' === 'high' ? 'urgent' : 'normal',
    desc: '物流轨迹超 48 小时无更新，请联系承运商网点加急派送并在 2 小时内回访买家。',
  },
]

export function DeskTicketsPage() {
  const { token } = useOutletContext<DeskContext>()
  const { t } = useI18n()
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
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-white">
      {/* Calm Single-Row Header with Quiet Inline Counts */}
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-zinc-200/70 bg-white px-6">
        <div className="flex items-center gap-6">
          <h1 className="text-sm font-semibold tracking-tight text-zinc-900">{t('tickets.title')}</h1>
          {stats && (
            <div className="hidden items-center gap-4 text-xs text-zinc-500 tabular-nums sm:flex">
              <span>
                {t('tickets.statAll')} <strong className="font-semibold text-zinc-900">{stats.total_tickets}</strong>
              </span>
              <span className="text-zinc-200">·</span>
              <span>
                {t('tickets.statOpen')} <strong className="font-semibold text-zinc-900">{stats.open_tickets}</strong>
              </span>
              <span className="text-zinc-200">·</span>
              <span>
                {t('tickets.statInProgress')} <strong className="font-semibold text-zinc-900">{stats.in_progress_tickets}</strong>
              </span>
              <span className="text-zinc-200">·</span>
              <span>
                {t('tickets.statResolved')} <strong className="font-semibold text-zinc-900">{stats.resolved_tickets}</strong>
              </span>
              {stats.sla_breached_tickets > 0 && (
                <>
                  <span className="text-zinc-200">·</span>
                  <span className="font-medium text-rose-600">
                    {t('tickets.statBreached')} {stats.sla_breached_tickets}
                  </span>
                </>
              )}
            </div>
          )}
        </div>
        <button
          type="button"
          onClick={() => setCreateOpen(true)}
          className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
        >
          <Plus className="h-3.5 w-3.5" />
          新建工单
        </button>
      </header>

      {/* Split Master-Detail Body */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left Calm Ticket Rail */}
        <section className="flex w-[312px] shrink-0 min-h-0 flex-col border-r border-zinc-200/70 bg-[#FAFAFA]">
          <div className="space-y-2.5 px-3.5 pt-3.5 pb-2.5">
            <div className="flex items-center gap-0.5 rounded-lg bg-zinc-200/50 p-0.5">
              {[
                { id: '', label: '全部' },
                { id: 'open', label: '待申领' },
                { id: 'in_progress', label: '处理中' },
                { id: 'resolved', label: '已完结' },
              ].map((t) => (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => setStatusFilter(t.id)}
                  className={cn(
                    'flex-1 rounded-md py-1 text-[11px] font-medium transition-all',
                    statusFilter === t.id
                      ? 'bg-white text-zinc-900 shadow-2xs'
                      : 'text-zinc-500 hover:text-zinc-800',
                  )}
                >
                  {t.label}
                </button>
              ))}
            </div>
            <div className="flex items-center justify-between px-0.5 text-[11px] text-zinc-500">
              <span className="tabular-nums">{tickets.length} 条工单</span>
              <label className="inline-flex cursor-pointer items-center gap-1.5 hover:text-zinc-800">
                <input
                  type="checkbox"
                  checked={onlyMine}
                  onChange={(e) => setOnlyMine(e.target.checked)}
                  className="rounded border-zinc-300"
                />
                仅看我受理的
              </label>
            </div>
          </div>

          <div className="flex-1 space-y-0.5 overflow-y-auto px-2 pb-4">
            {tickets.length === 0 ? (
              <div className="py-12 text-center text-xs text-zinc-400">暂无符合条件的工单</div>
            ) : (
              tickets.map((t) => {
                const st = ticketStatusVisual(t.status)
                const selected = activeId === t.id
                const isHighPriority = t.priority === 'urgent' || t.priority === 'critical'
                return (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => setActiveId(t.id)}
                    className={cn(
                      'w-full rounded-xl px-3 py-2.5 text-left transition-all',
                      selected
                        ? 'bg-white shadow-2xs ring-1 ring-zinc-200/80'
                        : 'hover:bg-zinc-200/40',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="line-clamp-1 text-[13px] font-medium text-zinc-900">
                        {t.title}
                      </span>
                      {isHighPriority && (
                        <span className="shrink-0 text-[10px] font-medium text-amber-700">
                          {t.priority === 'critical' ? '特急' : '紧急'}
                        </span>
                      )}
                    </div>
                    <div className="mt-1 flex items-center justify-between gap-2 text-[11px] text-zinc-500">
                      <span className="inline-flex items-center gap-1.5">
                        <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                        <span>{st.label}</span>
                        <span className="text-zinc-300">·</span>
                        <span className="text-zinc-400">{CATEGORY_LABELS[t.category] ?? t.category}</span>
                      </span>
                      {t.urge_count > 0 && (
                        <span className="shrink-0 text-[10px] text-zinc-400 tabular-nums">
                          催办×{t.urge_count}
                        </span>
                      )}
                    </div>
                  </button>
                )
              })
            )}
          </div>
        </section>

        {/* Right Open Editorial Detail & Timeline */}
        <section className="flex min-w-0 flex-1 flex-col overflow-hidden bg-white">
          {activeTicket ? (
            <>
              <div className="flex-1 overflow-y-auto">
                <div className="mx-auto max-w-[740px] px-10 py-8">
                  {/* Quiet Metadata + Title */}
                  <div className="flex items-center gap-2 text-[11px] text-zinc-400">
                    <span className="inline-flex items-center gap-1.5 text-zinc-600">
                      <span className={cn('h-1.5 w-1.5 rounded-full', ticketStatusVisual(activeTicket.status).dot)} />
                      {ticketStatusVisual(activeTicket.status).label}
                    </span>
                    <span>·</span>
                    <span>{CATEGORY_LABELS[activeTicket.category] ?? activeTicket.category}</span>
                    <span>·</span>
                    <span>
                      优先级：{(PRIORITY_LABELS[activeTicket.priority] ?? { label: activeTicket.priority }).label}
                    </span>
                    {activeTicket.urge_count > 0 && (
                      <>
                        <span>·</span>
                        <span className="text-zinc-600">已催办 {activeTicket.urge_count} 次</span>
                      </>
                    )}
                    {isOverdue && (
                      <>
                        <span>·</span>
                        <span className="inline-flex items-center gap-1 font-medium text-rose-600">
                          <AlertCircle className="h-3 w-3" />
                          已超时
                        </span>
                      </>
                    )}
                  </div>

                  <h2 className="mt-2 text-xl font-semibold tracking-tight text-zinc-950">
                    {activeTicket.title}
                  </h2>

                  {activeTicket.description && (
                    <p className="mt-2 text-sm leading-relaxed text-zinc-600">
                      {activeTicket.description}
                    </p>
                  )}

                  <div className="mt-3 flex items-center gap-4 text-[11px] text-zinc-400 tabular-nums">
                    <span className="inline-flex items-center gap-1">
                      <Clock className="h-3 w-3" />
                      SLA 截止 {new Date(activeTicket.sla_due_at).toLocaleString('zh-CN')}
                    </span>
                  </div>

                  {/* Single Primary CTA + Calm Ghost Secondary Actions */}
                  {activeTicket.status !== 'resolved' && (
                    <div className="mt-5 flex flex-wrap items-center gap-2 border-y border-zinc-100 py-3.5">
                      {(activeTicket.status === 'open' || activeTicket.status === 'submitted') && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void runAction(() => deskApi.claimTicket(token, activeTicket.id))}
                          className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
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
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'resolved', '问题已闭环解决'))
                          }
                          className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                        >
                          <CheckCircle2 className="h-3.5 w-3.5" />
                          完结工单
                        </button>
                      )}
                      {activeTicket.status === 'in_progress' && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'on_hold', '等待外部核实，暂挂工单'))
                          }
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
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
                          className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                        >
                          <PlayCircle className="h-3.5 w-3.5" />
                          恢复处理
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void runAction(() => deskApi.urgeTicket(token, activeTicket.id, 'SLA 催办升级'))}
                        className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
                      >
                        <BellRing className="h-3.5 w-3.5" />
                        催办
                      </button>
                      {(activeTicket.status === 'open' || activeTicket.status === 'submitted') && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'resolved', '问题已闭环解决'))
                          }
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900"
                        >
                          <CheckCircle2 className="h-3.5 w-3.5" />
                          直接完结
                        </button>
                      )}
                      {operators.length > 0 && (
                        <div className="ml-auto flex items-center gap-1.5">
                          <select
                            value={transferTarget}
                            onChange={(e) => setTransferTarget(e.target.value)}
                            className="rounded-lg border border-zinc-200 bg-white px-2 py-1 text-xs text-zinc-700"
                          >
                            <option value="">转交坐席...</option>
                            {operators.map((op) => (
                              <option key={op.id} value={op.id}>
                                {op.name}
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
                            className="rounded-lg border border-zinc-200 bg-white px-2.5 py-1 text-xs font-medium text-zinc-700 hover:bg-zinc-50 disabled:opacity-40"
                          >
                            转交
                          </button>
                        </div>
                      )}
                    </div>
                  )}

                  {errorMsg && (
                    <div className="mt-3 rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-700">
                      {errorMsg}
                    </div>
                  )}

                  {/* Clean Hairline Activity Timeline (localized Chinese labels) */}
                  <div className="mt-7">
                    <h3 className="text-xs font-medium text-zinc-400">处理动态</h3>
                    <div className="mt-3 divide-y divide-zinc-100">
                      {(detail?.events ?? []).map((ev) => (
                        <div key={ev.id} className="py-3.5 first:pt-1">
                          <div className="flex items-center justify-between text-xs">
                            <span className="font-medium text-zinc-900">
                              {ticketEventLabel(ev.event_type)}
                            </span>
                            <span className="text-[11px] text-zinc-400 tabular-nums">
                              {formatTime(ev.created_at)}
                            </span>
                          </div>
                          {ev.body && (
                            <p className="mt-1 whitespace-pre-wrap text-xs leading-relaxed text-zinc-600">
                              {ev.body}
                            </p>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                </div>
              </div>

              {/* Unified Calm Reply Composer */}
              {activeTicket.status !== 'resolved' && (
                <div className="shrink-0 bg-white px-10 pt-2 pb-5">
                  <div className="mx-auto max-w-[740px]">
                    <div className="flex items-end gap-2 rounded-2xl border border-zinc-200/90 bg-white p-2.5 shadow-2xs focus-within:border-zinc-400">
                      <textarea
                        rows={2}
                        value={replyBody}
                        onChange={(e) => setReplyBody(e.target.value)}
                        placeholder="记录工单跟进进展或处理结果..."
                        className="flex-1 resize-none bg-transparent px-2 py-1 text-sm text-zinc-900 placeholder:text-zinc-400 focus:outline-none"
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
                        className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-30"
                      >
                        <Send className="h-3.5 w-3.5" />
                        记录跟进
                      </button>
                    </div>
                  </div>
                </div>
              )}
            </>
          ) : (
            <div className="flex flex-1 items-center justify-center text-xs text-zinc-400">
              {t('tickets.selectPrompt')}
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
                <label className="mb-1.5 block font-medium text-zinc-500">快速套用工单模板</label>
                <div className="flex flex-wrap gap-1.5">
                  {TICKET_TEMPLATES.map((tpl) => (
                    <button
                      key={tpl.name}
                      type="button"
                      onClick={() => {
                        setNewTitle(tpl.title)
                        setNewCategory(tpl.category)
                        setNewPriority(tpl.priority)
                        setNewDesc(tpl.desc)
                      }}
                      className="rounded-lg border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-[11px] font-medium text-zinc-700 transition hover:border-zinc-400 hover:bg-white"
                    >
                      {tpl.name}
                    </button>
                  ))}
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">工单标题</label>
                <input
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  placeholder="例如：订单 ORD-20001 顺丰滞留理赔核实"
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-600 focus:outline-none"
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
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-600 focus:outline-none"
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
                className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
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

function ticketStatusVisual(status: string): { label: string; dot: string } {
  switch (status) {
    case 'submitted':
      return { label: '已提交', dot: 'bg-zinc-400' }
    case 'open':
      return { label: '待申领', dot: 'bg-amber-500' }
    case 'in_progress':
      return { label: '处理中', dot: 'bg-blue-500' }
    case 'on_hold':
      return { label: '已挂起', dot: 'bg-zinc-400' }
    case 'resolved':
      return { label: '已完结', dot: 'bg-emerald-500' }
    default:
      return { label: status, dot: 'bg-zinc-400' }
  }
}

function ticketEventLabel(eventType: string): string {
  switch (eventType) {
    case 'created':
      return '创建工单'
    case 'claimed':
      return '坐席申领'
    case 'replied':
      return '坐席跟进'
    case 'urged':
      return '催办升级'
    case 'transferred':
      return '转交坐席'
    case 'status_changed':
      return '状态变更'
    case 'resolved':
      return '工单完结'
    default:
      return eventType
  }
}
