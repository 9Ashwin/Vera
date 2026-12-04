import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  AlertCircle,
  ArrowLeft,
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

export function DeskTicketsPage() {
  const { token } = useOutletContext<DeskContext>()
  const { locale, t } = useI18n()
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
  const [nowTs, setNowTs] = useState(() => Date.now())
  const [mobilePane, setMobilePane] = useState<'list' | 'detail'>('list')

  const priorityLabel = (p: string) => {
    switch (p) {
      case 'low':
        return t('tickets.priorityLow')
      case 'urgent':
        return t('tickets.priorityUrgent')
      case 'critical':
        return t('tickets.priorityCritical')
      default:
        return t('tickets.priorityNormal')
    }
  }

  const categoryLabel = (c: string) => {
    switch (c) {
      case 'refund':
        return t('tickets.catRefund')
      case 'shipping':
        return t('tickets.catShipping')
      case 'invoice':
        return t('tickets.catInvoice')
      case 'complaint':
        return t('tickets.catComplaint')
      default:
        return t('tickets.catGeneral')
    }
  }

  const ticketStatusVisual = (status: string): { label: string; dot: string } => {
    switch (status) {
      case 'open':
      case 'submitted':
        return { label: t('tickets.statusOpen'), dot: 'bg-amber-500' }
      case 'in_progress':
        return { label: t('tickets.statusInProgress'), dot: 'bg-blue-500' }
      case 'on_hold':
        return { label: t('tickets.statusOnHold'), dot: 'bg-zinc-400' }
      case 'resolved':
        return { label: t('tickets.statusResolved'), dot: 'bg-emerald-500' }
      default:
        return { label: status, dot: 'bg-zinc-400' }
    }
  }

  const ticketTemplates = [
    {
      name: t('tickets.tplDamageName'),
      title: t('tickets.tplDamageTitle'),
      category: 'shipping',
      priority: 'urgent',
      desc: t('tickets.tplDamageDesc'),
    },
    {
      name: t('tickets.tplRefundName'),
      title: t('tickets.tplRefundTitle'),
      category: 'refund',
      priority: 'urgent',
      desc: t('tickets.tplRefundDesc'),
    },
    {
      name: t('tickets.tplInvoiceName'),
      title: t('tickets.tplInvoiceTitle'),
      category: 'invoice',
      priority: 'normal',
      desc: t('tickets.tplInvoiceDesc'),
    },
    {
      name: t('tickets.tplShippingName'),
      title: t('tickets.tplShippingTitle'),
      category: 'shipping',
      priority: 'urgent',
      desc: t('tickets.tplShippingDesc'),
    },
  ]

  const refreshList = useCallback(async () => {
    if (!token) return
    const res = await deskApi.listTickets(token, { status: statusFilter, mine: onlyMine })
    const list = res.tickets ?? []
    setTickets(list)
    setStats(res.stats ?? null)
    setNowTs(Date.now())
    if (list.length > 0 && (!activeId || !list.some((tk) => tk.id === activeId))) {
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
      setErrorMsg(e instanceof Error ? e.message : t('tickets.actionFailed'))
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
    new Date(activeTicket.sla_due_at).getTime() < nowTs

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      {/* Calm Single-Row Header */}
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-[rgba(16,27,30,0.09)] bg-[var(--card)] px-4 sm:px-6">
        <div className="flex items-center gap-6">
          <h1 className="text-[15px] font-semibold tracking-tight text-[#101B1E]">{t('tickets.title')}</h1>
          {stats && (
            <div className="hidden items-center gap-4 text-[13px] text-[#64767E] tabular-nums sm:flex">
              <span>
                {t('tickets.statAll')} <strong className="font-semibold text-[#101B1E]">{stats.total_tickets}</strong>
              </span>
              <span className="text-[rgba(16,27,30,0.18)]">·</span>
              <span>
                {t('tickets.statOpen')} <strong className="font-semibold text-[#101B1E]">{stats.open_tickets}</strong>
              </span>
              <span className="text-[rgba(16,27,30,0.18)]">·</span>
              <span>
                {t('tickets.statInProgress')}{' '}
                <strong className="font-semibold text-[#101B1E]">{stats.in_progress_tickets}</strong>
              </span>
              <span className="text-[rgba(16,27,30,0.18)]">·</span>
              <span>
                {t('tickets.statResolved')}{' '}
                <strong className="font-semibold text-[#101B1E]">{stats.resolved_tickets}</strong>
              </span>
              {stats.sla_breached_tickets > 0 && (
                <>
                  <span className="text-[rgba(16,27,30,0.18)]">·</span>
                  <span className="font-medium text-[#C82838]">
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
          className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105"
        >
          <Plus className="h-3.5 w-3.5" />
          {t('tickets.newTicket')}
        </button>
      </header>

      {/* Split Master-Detail Body */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left Calm Ticket Rail */}
        <section
          className={cn(
            'min-h-0 w-full shrink-0 flex-col border-r border-[var(--border)] bg-[var(--sidebar)] lg:flex lg:w-[312px]',
            mobilePane === 'list' ? 'flex' : 'hidden',
          )}
        >
          <div className="space-y-2.5 px-3.5 pt-3.5 pb-2.5">
            <div className="flex items-center gap-0.5 rounded-lg bg-[var(--accent)] p-0.5">
              {[
                { id: '', label: t('tickets.filterAll') },
                { id: 'open', label: t('tickets.filterOpen') },
                { id: 'in_progress', label: t('tickets.filterInProgress') },
                { id: 'resolved', label: t('tickets.filterResolved') },
              ].map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => setStatusFilter(item.id)}
                  className={cn(
                    'flex-1 cursor-pointer rounded-md py-1 text-[12px] font-medium transition-colors',
                    statusFilter === item.id
                      ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  {item.label}
                </button>
              ))}
            </div>
            <div className="flex items-center justify-between px-0.5 text-[12px] text-[var(--muted-foreground)]">
              <span className="tabular-nums">{t('tickets.countLabel', { count: tickets.length })}</span>
              <label className="inline-flex cursor-pointer items-center gap-1.5 hover:text-[var(--foreground)]">
                <input
                  type="checkbox"
                  checked={onlyMine}
                  onChange={(e) => setOnlyMine(e.target.checked)}
                  className="rounded border-[var(--input)] accent-[var(--primary)]"
                />
                {t('tickets.onlyMine')}
              </label>
            </div>
          </div>

          <div className="flex-1 space-y-0.5 overflow-y-auto px-2.5 pb-4">
            {tickets.length === 0 ? (
              <div className="py-12 text-center text-[13px] text-[var(--muted-foreground)]">{t('tickets.emptyList')}</div>
            ) : (
              tickets.map((tk) => {
                const st = ticketStatusVisual(tk.status)
                const selected = activeId === tk.id
                const isHighPriority = tk.priority === 'urgent' || tk.priority === 'critical'
                return (
                  <button
                    key={tk.id}
                    type="button"
                    onClick={() => {
                      setActiveId(tk.id)
                      setMobilePane('detail')
                    }}
                    className={cn(
                      'w-full cursor-pointer rounded-xl px-3 py-2.5 text-left transition-colors',
                      selected
                        ? 'bg-[var(--sidebar-row-selected)] shadow-2xs ring-1 ring-[var(--border)]'
                        : 'hover:bg-[var(--sidebar-row-hover)]',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span
                        className={cn(
                          'line-clamp-1 text-[13px]',
                          selected ? 'font-semibold text-[var(--foreground)]' : 'font-medium text-[var(--foreground)]',
                        )}
                      >
                        {tk.title}
                      </span>
                      {isHighPriority && (
                        <span className="shrink-0 text-[11px] font-medium text-[#B45309]">
                          {priorityLabel(tk.priority)}
                        </span>
                      )}
                    </div>
                    <div className="mt-1 flex items-center justify-between gap-2 text-[12px] text-[#64767E]">
                      <span className="inline-flex items-center gap-1.5">
                        <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                        <span>{st.label}</span>
                        <span className="text-[rgba(16,27,30,0.2)]">·</span>
                        <span>{categoryLabel(tk.category)}</span>
                      </span>
                      {tk.urge_count > 0 && (
                        <span className="shrink-0 text-[11px] text-[#64767E] tabular-nums">
                          {t('tickets.urgeCount', { count: tk.urge_count })}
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
        <section
          className={cn(
            'min-w-0 flex-1 flex-col overflow-hidden bg-[var(--card)] lg:flex',
            mobilePane === 'detail' ? 'flex' : 'hidden',
          )}
        >
          {activeTicket ? (
            <>
              <div className="flex-1 overflow-y-auto">
                <div className="mx-auto max-w-[740px] px-4 py-6 sm:px-10 sm:py-8">
                  <button
                    type="button"
                    onClick={() => setMobilePane('list')}
                    className="mb-4 inline-flex items-center gap-1.5 rounded-lg border border-[rgba(16,27,30,0.16)] px-2.5 py-1 text-[12px] font-medium text-[#4A5A60] transition-colors hover:bg-[#EEF1F4] hover:text-[#101B1E] lg:hidden"
                  >
                    <ArrowLeft className="h-3.5 w-3.5" />
                    {t('tickets.title')}
                  </button>
                  <div className="flex items-center gap-2 text-[11px] text-[var(--muted-foreground)]">
                    <span className="inline-flex items-center gap-1.5 text-[var(--muted-foreground)]">
                      <span
                        className={cn('h-1.5 w-1.5 rounded-full', ticketStatusVisual(activeTicket.status).dot)}
                      />
                      {ticketStatusVisual(activeTicket.status).label}
                    </span>
                    <span>·</span>
                    <span>{categoryLabel(activeTicket.category)}</span>
                    <span>·</span>
                    <span>{t('tickets.priorityMeta', { label: priorityLabel(activeTicket.priority) })}</span>
                    {activeTicket.urge_count > 0 && (
                      <>
                        <span>·</span>
                        <span className="text-[var(--muted-foreground)]">
                          {t('tickets.urgedMeta', { count: activeTicket.urge_count })}
                        </span>
                      </>
                    )}
                    {isOverdue && (
                      <>
                        <span>·</span>
                        <span className="inline-flex items-center gap-1 font-medium text-[var(--error-foreground)]">
                          <AlertCircle className="h-3 w-3" />
                          {t('tickets.overdue')}
                        </span>
                      </>
                    )}
                  </div>

                  <h2 className="mt-2 text-xl font-semibold tracking-tight text-[var(--foreground)]">
                    {activeTicket.title}
                  </h2>

                  {activeTicket.description && (
                    <p className="mt-2 text-sm leading-relaxed text-[var(--muted-foreground)]">{activeTicket.description}</p>
                  )}

                  <div className="mt-3 flex items-center gap-4 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                    <span className="inline-flex items-center gap-1">
                      <Clock className="h-3 w-3" />
                      {t('tickets.slaDue', {
                        time: new Date(activeTicket.sla_due_at).toLocaleString(locale === 'en' ? 'en-US' : 'zh-CN'),
                      })}
                    </span>
                  </div>

                  {activeTicket.status !== 'resolved' && (
                    <div className="mt-5 flex flex-wrap items-center gap-2 border-y border-[var(--border)] py-3.5">
                      {(activeTicket.status === 'open' || activeTicket.status === 'submitted') && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => void runAction(() => deskApi.claimTicket(token, activeTicket.id))}
                          className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
                        >
                          <UserCheck className="h-3.5 w-3.5" />
                          {t('tickets.claim')}
                        </button>
                      )}
                      {activeTicket.status === 'in_progress' && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'resolved', 'Resolved'))
                          }
                          className="inline-flex items-center gap-1.5 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
                        >
                          <CheckCircle2 className="h-3.5 w-3.5" />
                          {t('tickets.resolve')}
                        </button>
                      )}
                      {activeTicket.status === 'in_progress' && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'on_hold', 'On hold'))
                          }
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                        >
                          <PauseCircle className="h-3.5 w-3.5" />
                          {t('tickets.hold')}
                        </button>
                      )}
                      {activeTicket.status === 'on_hold' && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'in_progress', 'Resumed'))
                          }
                          className="inline-flex items-center gap-1 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105"
                        >
                          <PlayCircle className="h-3.5 w-3.5" />
                          {t('tickets.resume')}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => void runAction(() => deskApi.urgeTicket(token, activeTicket.id, 'SLA escalation'))}
                        className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                      >
                        <BellRing className="h-3.5 w-3.5" />
                        {t('tickets.urge')}
                      </button>
                      {(activeTicket.status === 'open' || activeTicket.status === 'submitted') && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void runAction(() => deskApi.updateTicketStatus(token, activeTicket.id, 'resolved', 'Resolved'))
                          }
                          className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                        >
                          <CheckCircle2 className="h-3.5 w-3.5" />
                          {t('tickets.resolve')}
                        </button>
                      )}
                      {operators.length > 0 && (
                        <div className="ml-auto flex items-center gap-1.5">
                          <select
                            value={transferTarget}
                            onChange={(e) => setTransferTarget(e.target.value)}
                            className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 py-1 text-xs text-[var(--foreground)]/85"
                          >
                            <option value="">{t('tickets.transferPlaceholder')}</option>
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
                            className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-xs font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)] disabled:opacity-40"
                          >
                            {t('tickets.transferBtn')}
                          </button>
                        </div>
                      )}
                    </div>
                  )}

                  {errorMsg && (
                    <div className="mt-3 rounded-lg bg-rose-50 px-3 py-2 text-xs text-[var(--error-foreground)]">{errorMsg}</div>
                  )}

                  <div className="mt-7">
                    <h3 className="text-xs font-medium text-[var(--muted-foreground)]">{t('tickets.timelineTitle')}</h3>
                    <div className="mt-3 divide-y divide-[var(--border)]">
                      {(detail?.events ?? []).map((ev) => (
                        <div key={ev.id} className="py-3.5 first:pt-1">
                          <div className="flex items-center justify-between text-xs">
                            <span className="font-mono text-[11px] font-medium text-[var(--foreground)]">
                              {ev.event_type}
                            </span>
                            <span className="text-[11px] text-[var(--muted-foreground)] tabular-nums">
                              {formatTime(ev.created_at)}
                            </span>
                          </div>
                          {ev.body && (
                            <p className="mt-1 whitespace-pre-wrap text-xs leading-relaxed text-[var(--muted-foreground)]">
                              {ev.body}
                            </p>
                          )}
                        </div>
                      ))}
                    </div>
                  </div>
                </div>
              </div>

              {activeTicket.status !== 'resolved' && (
                <div className="shrink-0 bg-[var(--card)] px-4 pt-2 pb-5 sm:px-10">
                  <div className="mx-auto max-w-[740px]">
                    <div className="flex items-end gap-2 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-2.5 transition-colors focus-within:border-[var(--ring)] focus-within:ring-2 focus-within:ring-[var(--ring)]/20">
                      <textarea
                        rows={2}
                        value={replyBody}
                        onChange={(e) => setReplyBody(e.target.value)}
                        placeholder={t('tickets.replyPlaceholder')}
                        className="flex-1 resize-none bg-transparent px-2 py-1 text-sm text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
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
                        className="inline-flex cursor-pointer items-center gap-1.5 rounded-xl bg-[var(--primary)] px-3.5 py-2 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-30"
                      >
                        <Send className="h-3.5 w-3.5" />
                        {t('tickets.replySend')}
                      </button>
                    </div>
                  </div>
                </div>
              )}
            </>
          ) : (
            <div className="flex flex-1 items-center justify-center text-xs text-[var(--muted-foreground)]">
              {t('tickets.selectPrompt')}
            </div>
          )}
        </section>
      </div>

      {/* Create Ticket Modal */}
      {createOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('tickets.createModalTitle')}</h3>
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="rounded p-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-3 text-xs">
              <div>
                <label className="mb-1.5 block font-medium text-[var(--muted-foreground)]">{t('tickets.quickTemplates')}</label>
                <div className="flex flex-wrap gap-1.5">
                  {ticketTemplates.map((tpl) => (
                    <button
                      key={tpl.name}
                      type="button"
                      onClick={() => {
                        setNewTitle(tpl.title)
                        setNewCategory(tpl.category)
                        setNewPriority(tpl.priority)
                        setNewDesc(tpl.desc)
                      }}
                      className="rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 transition hover:border-zinc-400 hover:bg-[var(--accent)]"
                    >
                      {tpl.name}
                    </button>
                  ))}
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--muted-foreground)]">{t('tickets.fieldTitle')}</label>
                <input
                  value={newTitle}
                  onChange={(e) => setNewTitle(e.target.value)}
                  className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block font-medium text-[var(--muted-foreground)]">{t('tickets.fieldCategory')}</label>
                  <select
                    value={newCategory}
                    onChange={(e) => setNewCategory(e.target.value)}
                    className="w-full rounded-lg border border-[var(--border)] px-2.5 py-2 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                  >
                    <option value="refund">{t('tickets.catRefund')}</option>
                    <option value="shipping">{t('tickets.catShipping')}</option>
                    <option value="invoice">{t('tickets.catInvoice')}</option>
                    <option value="complaint">{t('tickets.catComplaint')}</option>
                    <option value="general">{t('tickets.catGeneral')}</option>
                  </select>
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[var(--muted-foreground)]">{t('tickets.fieldPriority')}</label>
                  <select
                    value={newPriority}
                    onChange={(e) => setNewPriority(e.target.value)}
                    className="w-full rounded-lg border border-[var(--border)] px-2.5 py-2 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                  >
                    <option value="low">{t('tickets.priorityLow')}</option>
                    <option value="normal">{t('tickets.priorityNormal')}</option>
                    <option value="urgent">{t('tickets.priorityUrgent')}</option>
                    <option value="critical">{t('tickets.priorityCritical')}</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--muted-foreground)]">{t('tickets.fieldDesc')}</label>
                <textarea
                  rows={3}
                  value={newDesc}
                  onChange={(e) => setNewDesc(e.target.value)}
                  className="w-full rounded-lg border border-[var(--border)] px-3 py-2 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setCreateOpen(false)}
                className="cursor-pointer rounded-lg border border-[var(--border)] px-3.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--secondary)]"
              >
                {t('common.cancel')}
              </button>
              <button
                type="button"
                disabled={busy || !newTitle.trim()}
                onClick={() => void handleCreate()}
                className="cursor-pointer rounded-lg bg-[var(--primary)] px-4 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
              >
                {t('tickets.createSubmit')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
