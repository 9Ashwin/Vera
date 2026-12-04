import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useOutletContext } from 'react-router-dom'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  ArrowUp,
  Brain,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ClipboardList,
  Clock,
  Database,
  Headphones,
  History,
  Loader2,
  Lock,
  Package,
  PanelRight,
  Pencil,
  Plus,
  RotateCcw,
  Scissors,
  Search,
  Sparkles,
  Trash2,
  Wand2,
  X,
  Zap,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useDeskPreferences } from '@/lib/prefs'
import type {
  AssistSuggestion,
  ChatMessage,
  Conversation,
  CRMProfileResponse,
  DeskMacro,
  HandoffPackage,
  OperatorProfile,
  Principal,
  SkillGroup,
  ToolExecutionRecord,
  UploadedAttachment,
  VisitorInsightsBundle,
  VisitorMemory,
} from '@/lib/types'
import { FloatingToast, Kbd, ModalDialog, PopoverPanel, Switch, UserAvatar, cn, formatTime } from '@vera/ui'
import {
  AssistantWorkLog,
  MessageMetaBar,
  ScrollToBottomButton,
  TimelineDayDivider,
  formatDayDividerLabel,
  isDifferentDay,
  type CitationMeta,
  type ToolStepMeta,
} from '@/components/ConversationTimeline'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { OrderCard } from '@/components/OrderCard'
import { StructuredCard } from '@/components/StructuredCard'
import { TimelineMinimap, buildTimelineTurns } from '@/components/TimelineMinimap'

interface DeskContext {
  token: string
  operator: Principal | null
  profile?: OperatorProfile | null
}

const CANNED_REPLIES_ZH = [
  '您好，人工坐席已接手处理，正在为您核实单据。',
  '已为您加急联系物流核查，结果将在 2 小时内同步您。',
  '您的退款审批已通过，款项将在 1-3 个工作日原路退回。',
]

const CANNED_REPLIES_EN = [
  'Hello! A human support specialist has taken over and is reviewing your order details now.',
  'We have escalated your shipment with the carrier hub and will update you within 2 hours.',
  'Your refund has been approved and will return to your original payment method within 1-3 business days.',
]

export function DeskWorkbenchPage() {
  const { token, profile } = useOutletContext<DeskContext>()
  const { locale, t } = useI18n()
  const cannedReplies = locale === 'en' ? CANNED_REPLIES_EN : CANNED_REPLIES_ZH
  const { prefs } = useDeskPreferences()
  const [filter, setFilter] = useState<string>('')
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [activeId, setActiveId] = useState<string>('')
  const [activeConv, setActiveConv] = useState<Conversation | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [handoffPkg, setHandoffPkg] = useState<HandoffPackage | null>(null)
  const [toolTrace, setToolTrace] = useState<ToolExecutionRecord[]>([])
  const [crm, setCrm] = useState<CRMProfileResponse | null>(null)
  const [rightTab, setRightTab] = useState<'copilot' | 'crm' | 'context'>('crm')
  const [inspectorOpen, setInspectorOpen] = useState(() =>
    typeof window !== 'undefined'
      ? window.innerWidth >= 1280 && prefs.defaultInspectorOpen
      : prefs.defaultInspectorOpen,
  )
  const [mobilePane, setMobilePane] = useState<'list' | 'detail'>('list')
  const [queueSearch, setQueueSearch] = useState('')
  const [cannedOpen, setCannedOpen] = useState(false)
  const [addingMemory, setAddingMemory] = useState(false)
  const [showAllTickets, setShowAllTickets] = useState(false)
  const [showAllOrders, setShowAllOrders] = useState(false)
  const [assist, setAssist] = useState<AssistSuggestion | null>(null)
  const [assistLoading, setAssistLoading] = useState(false)
  const [ticketModalOpen, setTicketModalOpen] = useState(false)
  const [ticketTitle, setTicketTitle] = useState('')
  const [ticketDesc, setTicketDesc] = useState('')
  const [ticketCategory, setTicketCategory] = useState('refund')
  const [ticketPriority, setTicketPriority] = useState('normal')
  const [ticketNotice, setTicketNotice] = useState<string | null>(null)
  const [showTrace, setShowTrace] = useState(true)
  const [composer, setComposer] = useState('')
  const [visibility, setVisibility] = useState<'public' | 'internal'>('public')
  const [busy, setBusy] = useState(false)
  const [memories, setMemories] = useState<VisitorMemory[]>([])
  const [pendingMemories, setPendingMemories] = useState<VisitorMemory[]>([])
  const [memoryHistory, setMemoryHistory] = useState<VisitorMemory[]>([])
  const [showMemoryHistory, setShowMemoryHistory] = useState(false)
  const [visitorMemoryEnabled, setVisitorMemoryEnabled] = useState(true)
  const [editingMemId, setEditingMemId] = useState<string | null>(null)
  const [editMemCat, setEditMemCat] = useState<VisitorMemory['category']>('fact')
  const [editMemText, setEditMemText] = useState('')
  const [insights, setInsights] = useState<VisitorInsightsBundle | null>(null)
  const [newMemCat, setNewMemCat] = useState<VisitorMemory['category']>('preference')
  const [newMemText, setNewMemText] = useState('')
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)
  const [activeCitation, setActiveCitation] = useState<CitationMeta | null>(null)
  const timelineRef = useRef<HTMLDivElement>(null)
  const [showScrollBottom, setShowScrollBottom] = useState(false)
  const [activeTurnId, setActiveTurnId] = useState<string | null>(null)
  const [highlightedTurnId, setHighlightedTurnId] = useState<string | null>(null)
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [currentSkillGroup, setCurrentSkillGroup] = useState<string>('general')
  const [cannedItems, setCannedItems] = useState<import('../lib/types').CannedResponseRecord[]>([])
  const [cannedIdx, setCannedIdx] = useState(0)
  const [macros, setMacros] = useState<DeskMacro[]>([])
  const [macroMenuOpen, setMacroMenuOpen] = useState(false)
  const [macroRunningId, setMacroRunningId] = useState<string | null>(null)
  const [snoozeMenuOpen, setSnoozeMenuOpen] = useState(false)

  useEffect(() => {
    if (!token) return
    deskApi.listSkillGroups(token).then(setSkillGroups).catch(() => {})
    deskApi.listCannedResponses(token).then(setCannedItems).catch(() => {})
    deskApi.listMacros(token).then(setMacros).catch(() => {})
  }, [token])

  const effectiveCanned =
    cannedItems.length > 0
      ? cannedItems
      : cannedReplies.map((content, i) => ({
          id: `fallback-${i}`,
          short_code: `q${i + 1}`,
          title: content.slice(0, 18),
          content,
          category: 'general',
          updated_at: '',
        }))

  const slashFilter = composer.startsWith('/') ? composer.slice(1).trim().toLowerCase() : ''
  const filteredCanned = slashFilter
    ? effectiveCanned.filter(
        (item) =>
          item.short_code.toLowerCase().includes(slashFilter) ||
          item.title.toLowerCase().includes(slashFilter) ||
          item.content.toLowerCase().includes(slashFilter),
      )
    : effectiveCanned

  // Keyboard shortcut ⌘. / Ctrl+. to toggle right inspector
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key === '.') {
        e.preventDefault()
        setInspectorOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const timelineTurns = useMemo(() => buildTimelineTurns(messages), [messages])

  const updateActiveTurnFromScroll = useCallback(() => {
    const container = timelineRef.current
    if (!container) return
    const nodes = container.querySelectorAll<HTMLElement>('[data-turn-id]')
    if (nodes.length === 0) return
    const containerTop = container.getBoundingClientRect().top
    let bestId: string | null = nodes[0]?.dataset.turnId ?? null
    for (const node of nodes) {
      const offset = node.getBoundingClientRect().top - containerTop
      if (offset <= 120) {
        bestId = node.dataset.turnId ?? bestId
      } else {
        break
      }
    }
    setActiveTurnId(bestId)
  }, [])

  const handleJumpToTurn = useCallback((turnId: string) => {
    const container = timelineRef.current
    if (!container) return
    const target = container.querySelector<HTMLElement>(`[data-turn-id="${turnId}"]`)
    if (!target) return
    target.scrollIntoView({ behavior: 'smooth', block: 'start' })
    setActiveTurnId(turnId)
    setHighlightedTurnId(turnId)
    window.setTimeout(() => {
      setHighlightedTurnId((cur) => (cur === turnId ? null : cur))
    }, 1000)
  }, [])

  const scrollToBottom = useCallback((behavior: ScrollBehavior = 'smooth') => {
    const el = timelineRef.current
    if (!el) return
    el.scrollTo({ top: el.scrollHeight, behavior })
  }, [])

  useEffect(() => {
    scrollToBottom('auto')
    setShowScrollBottom(false)
  }, [activeId, scrollToBottom])

  useEffect(() => {
    if (!showScrollBottom) {
      scrollToBottom('smooth')
    }
  }, [messages.length, showScrollBottom, scrollToBottom])

  const refreshList = useCallback(async () => {
    if (!token) return
    const rows = await deskApi.listConversations(token, filter)
    setConversations(rows)
    if (!activeId && rows.length > 0) {
      setActiveId(rows[0].id)
    }
  }, [token, filter, activeId])

  const refreshDetail = useCallback(
    async (convId: string) => {
      if (!token || !convId) return
      const [detail, trace, crmData, memBundle, insightData] = await Promise.all([
        deskApi.getConversation(token, convId),
        deskApi.listToolExecutions(token, convId),
        deskApi.getConversationCRM(token, convId).catch(() => null),
        deskApi.listConversationMemories(token, convId).catch(() => ({
          memories: [] as VisitorMemory[],
          pending: [] as VisitorMemory[],
          history: [] as VisitorMemory[],
          visitor_memory_enabled: true,
          generation: 1,
          workspace_mode: 'auto' as const,
        })),
        deskApi.getConversationInsights(token, convId).catch(() => null),
      ])
      setActiveConv(detail.conversation)
      setMessages(detail.messages ?? [])
      setHandoffPkg(detail.handoff_package ?? null)
      setToolTrace(trace)
      setCrm(crmData)
      setMemories(memBundle.memories)
      setPendingMemories(memBundle.pending)
      setVisitorMemoryEnabled(memBundle.visitor_memory_enabled)
      setInsights(insightData)
    },
    [token],
  )

  const handleGenerateAssist = async () => {
    if (!token || !activeId || assistLoading) return
    setAssistLoading(true)
    setInspectorOpen(true)
    setRightTab('copilot')
    try {
      const res = await deskApi.generateCopilotAssist(token, activeId)
      setAssist(res)
    } finally {
      setAssistLoading(false)
    }
  }

  const handleOpenTicketModal = () => {
    const lastVisitorMsg = [...messages].reverse().find((m) => m.role === 'visitor')
    setTicketTitle(
      handoffPkg?.intent
        ? handoffPkg.intent.slice(0, 60)
        : `会话 #${activeId.slice(0, 8)} 售后跟进`,
    )
    setTicketDesc(
      lastVisitorMsg?.content || handoffPkg?.suggested_next_step || '由人工坐席从会话一键转入工单跟进。',
    )
    setTicketNotice(null)
    setTicketModalOpen(true)
  }

  const handleCreateTicket = async () => {
    if (!token || !activeId || !ticketTitle.trim()) return
    setBusy(true)
    try {
      await deskApi.createTicket(token, {
        conversation_id: activeId,
        title: ticketTitle.trim(),
        description: ticketDesc.trim(),
        category: ticketCategory,
        priority: ticketPriority,
      })
      setTicketModalOpen(false)
      setTicketNotice('工单已创建并关联到当前会话')
      await refreshDetail(activeId)
    } catch (e: unknown) {
      setTicketNotice(e instanceof Error ? e.message : '创建工单失败')
    } finally {
      setBusy(false)
    }
  }

  const handleExecuteMacro = async (macro: DeskMacro) => {
    if (!token || !activeId || macroRunningId) return
    setMacroRunningId(macro.id)
    setMacroMenuOpen(false)
    try {
      const res = await deskApi.executeMacro(token, activeId, macro.id)
      setTicketNotice(
        t('wb.macrosRunSuccess', { name: res.macro_name, count: res.executed_steps.length }),
      )
      await Promise.all([refreshList(), refreshDetail(activeId)])
    } catch {
      setTicketNotice(t('wb.macrosRunFailed'))
    } finally {
      setMacroRunningId(null)
    }
  }

  const handleSnooze = async (durationMinutes: number) => {
    if (!token || !activeId || busy) return
    setBusy(true)
    setSnoozeMenuOpen(false)
    try {
      await deskApi.snoozeConversation(token, activeId, durationMinutes)
      setTicketNotice(durationMinutes > 0 ? t('wb.snoozeSuccess') : t('wb.snoozeCleared'))
      await Promise.all([refreshList(), refreshDetail(activeId)])
    } catch {
      setTicketNotice(t('wb.snoozeFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleClearContext = async () => {
    if (!token || !activeId || busy) return
    setBusy(true)
    try {
      await deskApi.clearContext(token, activeId)
      setTicketNotice(t('wb.clearContextDone'))
      await refreshDetail(activeId)
    } catch {
      setTicketNotice(t('wb.clearContextFailed'))
    } finally {
      setBusy(false)
    }
  }

  const minutesUntilTomorrowNine = () => {
    const now = new Date()
    const target = new Date(now)
    target.setDate(now.getDate() + 1)
    target.setHours(9, 0, 0, 0)
    return Math.max(60, Math.round((target.getTime() - now.getTime()) / 60000))
  }

  useEffect(() => {
    void refreshList()
  }, [refreshList])

  useEffect(() => {
    setAssist(null)
    setTicketNotice(null)
    setShowMemoryHistory(false)
    setMemoryHistory([])
    setEditingMemId(null)
    if (activeId) void refreshDetail(activeId)
  }, [activeId, refreshDetail])

  // Subscribe to workspace real-time SSE stream.
  useEffect(() => {
    if (!token) return
    const es = new EventSource(`/api/v1/desk/events?token=${encodeURIComponent(token)}`)
    es.onmessage = () => {
      void refreshList()
      if (activeId) void refreshDetail(activeId)
    }
    return () => es.close()
  }, [token, activeId, refreshList, refreshDetail])

  const handleReply = async () => {
    if (!activeId || !composer.trim() || busy) return
    setBusy(true)
    try {
      await deskApi.reply(token, activeId, composer.trim(), visibility)
      setComposer('')
      await refreshDetail(activeId)
    } finally {
      setBusy(false)
    }
  }

  const handleAction = async (action: 'claim' | 'return' | 'resolve') => {
    if (!activeId || busy) return
    setBusy(true)
    try {
      if (action === 'claim') await deskApi.claim(token, activeId)
      if (action === 'return') await deskApi.returnToAI(token, activeId)
      if (action === 'resolve') await deskApi.resolve(token, activeId, 'operator_resolved')
      await Promise.all([refreshList(), refreshDetail(activeId)])
    } finally {
      setBusy(false)
    }
  }

  const visibleConversations = conversations.filter((c) => {
    const q = queueSearch.trim().toLowerCase()
    if (!q) return true
    return (
      (c.visitor_display_name || '').toLowerCase().includes(q) ||
      (c.visitor_external_id || '').toLowerCase().includes(q) ||
      c.id.toLowerCase().includes(q)
    )
  })

  const visibleOrders = showAllOrders ? (crm?.orders ?? []) : (crm?.orders ?? []).slice(0, 2)
  const visibleTickets = showAllTickets ? (crm?.tickets ?? []) : (crm?.tickets ?? []).slice(0, 2)
  const activeStatusMeta = activeConv
    ? conversationStatusMeta(activeConv.status, activeConv.assigned_operator_id, locale)
    : null
  const isWaitingForHuman =
    activeConv?.status === 'human_handling' && !activeConv.assigned_operator_id
  const isClaimedByHuman =
    activeConv?.status === 'human_handling' && Boolean(activeConv.assigned_operator_id)
  const showMinimap = prefs.showTimelineMinimap && timelineTurns.length >= 2
  const activeVisitorName =
    activeConv?.visitor_display_name ||
    crm?.visitor.display_name ||
    activeConv?.visitor_external_id ||
    crm?.visitor.external_id ||
    '访客'

  return (
    <div className="flex h-full min-h-0 overflow-hidden bg-[var(--background)] text-[var(--foreground)]">
      {/* Col 1: Quiet Conversation List */}
      <section
        className={cn(
          'min-h-0 w-full shrink-0 flex-col overflow-hidden border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] lg:flex lg:w-[272px]',
          mobilePane === 'list' ? 'flex' : 'hidden',
        )}
      >
        <div className="px-3 pb-2.5 pt-3.5">
          <div className="flex items-center justify-between px-1">
            <h2 className="text-[13.5px] font-semibold tracking-[-0.015em] text-[var(--foreground)]">
              {t('wb.title')}
            </h2>
            <span className="text-[11.5px] text-[var(--muted-foreground)] tabular-nums">
              {visibleConversations.length}
            </span>
          </div>
          <div className="relative mt-2.5">
            <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-[var(--muted-foreground)]" />
            <input
              value={queueSearch}
              onChange={(e) => setQueueSearch(e.target.value)}
              placeholder={t('wb.searchPlaceholder')}
              className="h-8 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] pl-8 pr-2.5 text-[12.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
            />
          </div>
          <div className="mt-2 flex items-center gap-0.5 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5">
            {[
              { id: '', label: t('wb.filterAll') },
              { id: 'human_handling', label: t('wb.filterHuman') },
              { id: 'awaiting_approval', label: t('wb.filterApproval') },
              { id: 'resolved', label: t('wb.filterResolved') },
            ].map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setFilter(tab.id)}
                className={cn(
                  'flex-1 cursor-pointer rounded-md py-1 text-[11.5px] font-medium transition-colors',
                  filter === tab.id
                    ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/60'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {tab.label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex-1 space-y-0.5 overflow-y-auto px-2.5 pb-3">
          {visibleConversations.length === 0 && (
            <div className="py-12 text-center text-[12.5px] text-[var(--muted-foreground)]">
              {t('wb.emptyQueue')}
            </div>
          )}
          {visibleConversations.map((c) => {
            const st = conversationStatusMeta(c.status, c.assigned_operator_id, locale)
            const selected = activeId === c.id
            return (
              <button
                key={c.id}
                type="button"
                onClick={() => {
                  setActiveId(c.id)
                  setShowAllTickets(false)
                  setShowAllOrders(false)
                  setMobilePane('detail')
                }}
                className={cn(
                  'w-full cursor-pointer rounded-lg px-2.5 py-2 text-left transition-colors',
                  selected
                    ? 'bg-[var(--sidebar-row-selected)] shadow-2xs ring-1 ring-[var(--border)]/80 dark:shadow-none dark:ring-white/[0.07]'
                    : 'hover:bg-[var(--sidebar-row-hover)]',
                )}
              >
                <div className="flex items-center gap-2.5">
                  <UserAvatar
                    name={c.visitor_display_name || c.visitor_external_id || '访客'}
                    size="sm"
                  />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center justify-between gap-2">
                      <span
                        className={cn(
                          'truncate text-[13px]',
                          selected
                            ? 'font-medium text-[var(--foreground)]'
                            : 'font-normal text-[var(--foreground)]/90',
                        )}
                      >
                        {c.visitor_display_name || c.visitor_external_id || c.id.slice(0, 8)}
                      </span>
                      <span className="shrink-0 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                        {formatTime(c.updated_at)}
                      </span>
                    </div>
                    <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                      <span className="inline-flex items-center gap-1.5">
                        <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                        <span>{st.label}</span>
                      </span>
                      <span className="opacity-45">·</span>
                      <span>{channelBadgeLabel(c.channel_kind, locale)}</span>
                      {c.snoozed_until && (
                        <>
                          <span className="opacity-45">·</span>
                          <span className="inline-flex items-center gap-0.5 text-[var(--warning-foreground)]">
                            <Clock className="h-3 w-3" />
                            {t('wb.snoozedBadge')}
                          </span>
                        </>
                      )}
                    </div>
                  </div>
                </div>
              </button>
            )
          })}
        </div>
      </section>

      {/* Col 2: Open-Canvas Conversation Stage */}
      <section
        className={cn(
          'min-w-0 flex-1 flex-col overflow-hidden bg-[var(--background)] lg:flex',
          mobilePane === 'detail' ? 'flex' : 'hidden',
        )}
      >
        {activeConv ? (
          <>
            {/* Floating Borderless 52px Breadcrumb Header */}
            <header className="surface-glass z-20 flex min-h-[52px] shrink-0 items-center justify-between gap-2 px-3 py-1.5 sm:px-5">
              <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
                <button
                  type="button"
                  onClick={() => setMobilePane('list')}
                  className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] lg:hidden"
                >
                  <ArrowLeft className="h-3.5 w-3.5" />
                  <span>{t('wb.backToQueue')}</span>
                </button>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[13.5px] font-semibold leading-tight tracking-[-0.015em] text-[var(--foreground)]">
                    {activeVisitorName}
                  </div>
                  <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                    {activeStatusMeta && (
                      <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[11.5px] text-[var(--muted-foreground)]">
                        <span className={cn('h-1.5 w-1.5 rounded-full', activeStatusMeta.dot)} />
                        {activeStatusMeta.label}
                      </span>
                    )}
                    {skillGroups.length > 0 && (
                      <select
                        value={currentSkillGroup}
                        onChange={(e) => {
                          const next = e.target.value
                          setCurrentSkillGroup(next)
                          if (activeId) {
                            void deskApi.assignSkillGroup(token, activeId, next)
                          }
                        }}
                        title={t('wb.skillGroupTitle')}
                        className="h-5.5 max-w-[128px] shrink-0 cursor-pointer truncate rounded-md border border-[var(--border)] bg-[var(--card)] px-1.5 text-[11px] font-medium text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
                      >
                        {skillGroups.map((g) => (
                          <option key={g.slug} value={g.slug}>
                            {g.slug === 'general'
                              ? t('wb.skillGeneral')
                              : g.slug === 'after_sales'
                                ? t('wb.skillAfterSales')
                                : g.slug === 'vip'
                                  ? t('wb.skillVip')
                                  : g.name}
                          </option>
                        ))}
                      </select>
                    )}
                    {activeConv.snoozed_until && (
                      <span className="inline-flex items-center gap-1 rounded-md border border-[var(--warning)]/25 bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--warning-foreground)]">
                        <Clock className="h-2.5 w-2.5" />
                        {t('wb.snoozedBadge')}
                      </span>
                    )}
                    {Array.isArray(activeConv.tags) &&
                      activeConv.tags.slice(0, 3).map((tag) => (
                        <span
                          key={tag}
                          className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--muted-foreground)]"
                        >
                          #{tag}
                        </span>
                      ))}
                  </div>
                </div>
              </div>

              <div className="flex shrink-0 items-center gap-0.5">
                <div className="relative">
                  <button
                    type="button"
                    disabled={!!macroRunningId}
                    title={t('wb.macros')}
                    aria-label={t('wb.macros')}
                    onClick={() => {
                      setSnoozeMenuOpen(false)
                      setMacroMenuOpen((v) => !v)
                    }}
                    className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
                  >
                    {macroRunningId ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <Wand2 className="h-3.5 w-3.5" />
                    )}
                    <span className="hidden 2xl:inline">{t('wb.macros')}</span>
                  </button>
                  <PopoverPanel
                    open={macroMenuOpen}
                    onClose={() => setMacroMenuOpen(false)}
                    className="absolute right-0 top-full mt-1.5 w-72 rounded-xl p-1.5"
                  >
                    {macros.length === 0 ? (
                      <div className="px-3 py-2 text-xs text-[var(--muted-foreground)]">
                        {t('wb.macrosEmpty')}
                      </div>
                    ) : (
                      <div className="space-y-0.5">
                        {macros.map((m) => (
                          <button
                            key={m.id}
                            type="button"
                            onClick={() => void handleExecuteMacro(m)}
                            className="flex w-full cursor-pointer flex-col rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-[var(--accent)]"
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="truncate text-xs font-medium text-[var(--foreground)]">
                                {m.name}
                              </span>
                              <span className="shrink-0 text-[10px] text-[var(--muted-foreground)]">
                                {t('wb.macrosSteps', { count: m.actions.length })}
                              </span>
                            </div>
                            {m.description && (
                              <span className="mt-0.5 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                                {m.description}
                              </span>
                            )}
                          </button>
                        ))}
                      </div>
                    )}
                  </PopoverPanel>
                </div>

                <div className="relative">
                  <button
                    type="button"
                    disabled={busy}
                    title={t('wb.snooze')}
                    aria-label={t('wb.snooze')}
                    onClick={() => {
                      setMacroMenuOpen(false)
                      setSnoozeMenuOpen((v) => !v)
                    }}
                    className={cn(
                      'inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium transition-colors disabled:opacity-50',
                      activeConv.snoozed_until
                        ? 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]'
                        : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                    )}
                  >
                    <Clock className="h-3.5 w-3.5" />
                    <span className="hidden 2xl:inline">{t('wb.snooze')}</span>
                  </button>
                  <PopoverPanel
                    open={snoozeMenuOpen}
                    onClose={() => setSnoozeMenuOpen(false)}
                    className="absolute right-0 top-full mt-1.5 w-44 rounded-xl p-1.5"
                  >
                    <div className="space-y-0.5">
                      <button
                        type="button"
                        onClick={() => void handleSnooze(30)}
                        className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                      >
                        <span>{t('wb.snooze30m')}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleSnooze(120)}
                        className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                      >
                        <span>{t('wb.snooze2h')}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleSnooze(minutesUntilTomorrowNine())}
                        className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                      >
                        <span>{t('wb.snoozeTomorrow')}</span>
                      </button>
                      {activeConv.snoozed_until && (
                        <>
                          <div className="my-1 h-px bg-[var(--border)]" />
                          <button
                            type="button"
                            onClick={() => void handleSnooze(0)}
                            className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs font-medium text-[var(--warning-foreground)] transition-colors hover:bg-[var(--warning-surface)]"
                          >
                            <span>{t('wb.snoozeClear')}</span>
                          </button>
                        </>
                      )}
                    </div>
                  </PopoverPanel>
                </div>

                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleClearContext()}
                  title={t('wb.clearContext')}
                  aria-label={t('wb.clearContext')}
                  className="inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
                >
                  <Scissors className="h-3.5 w-3.5" />
                </button>

                <button
                  type="button"
                  disabled={assistLoading}
                  onClick={() => void handleGenerateAssist()}
                  className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
                >
                  {assistLoading ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin text-[var(--primary)]" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
                  )}
                  <span className="hidden sm:inline">{t('wb.aiAssist')}</span>
                </button>
                <button
                  type="button"
                  onClick={handleOpenTicketModal}
                  className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                >
                  <ClipboardList className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">{t('wb.toTicket')}</span>
                </button>
                {activeConv.status === 'human_handling' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('return')}
                    className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    <span className="hidden sm:inline">{t('wb.returnAI')}</span>
                  </button>
                )}
                {activeConv.status !== 'resolved' && !isClaimedByHuman && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('claim')}
                    className="ml-1 inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-2.5 text-[12px] font-medium text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.97]"
                  >
                    <Headphones className="h-3.5 w-3.5" />
                    {isWaitingForHuman ? t('wb.claimNow') : t('wb.claim')}
                  </button>
                )}
                {isClaimedByHuman && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('resolve')}
                    className="ml-1 inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-2.5 text-[12px] font-medium text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.97]"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    {t('wb.resolve')}
                  </button>
                )}
                {!isClaimedByHuman && activeConv.status !== 'resolved' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('resolve')}
                    title={t('wb.resolve')}
                    aria-label={t('wb.resolve')}
                    className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--success-foreground)]"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                  </button>
                )}
                <div className="mx-1 h-4 w-px bg-[var(--border)]" />
                <button
                  type="button"
                  onClick={() => setInspectorOpen((v) => !v)}
                  title={inspectorOpen ? t('common.close') : t('wb.tabCustomer')}
                  aria-label={inspectorOpen ? t('common.close') : t('wb.tabCustomer')}
                  className={cn(
                    'flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg transition-colors',
                    inspectorOpen
                      ? 'bg-[var(--accent)] text-[var(--foreground)]'
                      : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                  )}
                >
                  <PanelRight className="h-4 w-4" />
                </button>
              </div>
            </header>

            <div className="relative min-h-0 flex-1 overflow-hidden">
              {showMinimap && (
                <TimelineMinimap
                  turns={timelineTurns}
                  activeTurnId={activeTurnId}
                  onSelectTurn={handleJumpToTurn}
                  noReplyLabel={t('minimap.noReply')}
                />
              )}

              <div
                ref={timelineRef}
                onScroll={(e) => {
                  const el = e.currentTarget
                  const distFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
                  setShowScrollBottom(distFromBottom > 140)
                  updateActiveTurnFromScroll()
                }}
                className="topbar-scroll-fade h-full overflow-y-auto"
              >
                <div
                  className={cn(
                    'mx-auto max-w-[46rem] space-y-6 pb-8 pt-6',
                    showMinimap ? 'pl-11 pr-6' : 'px-5 sm:px-6',
                  )}
                >
                  {messages.map((m, idx) => {
                    const prevMsg = idx > 0 ? messages[idx - 1] : undefined
                    const showDayDivider = isDifferentDay(prevMsg?.created_at, m.created_at)
                    const meta = (m.metadata ?? {}) as Record<string, unknown>
                    const isInternal = meta.visibility === 'internal'
                    const latencyMs = typeof meta.latency_ms === 'number' ? meta.latency_ms : undefined
                    const toolSteps = Array.isArray(meta.tool_steps)
                      ? (meta.tool_steps as ToolStepMeta[])
                      : undefined
                    const reasoning = typeof meta.reasoning === 'string' ? meta.reasoning : undefined
                    const citations = Array.isArray(meta.citations)
                      ? (meta.citations as CitationMeta[])
                      : undefined

                    const dayDividerEl = showDayDivider ? (
                      <TimelineDayDivider label={formatDayDividerLabel(m.created_at, locale)} />
                    ) : null

                    if (isInternal) {
                      return (
                        <div key={m.id} className="space-y-4">
                          {dayDividerEl}
                          <div className="rounded-xl border border-[var(--warning)]/25 bg-[var(--warning-surface)] px-4 py-3 text-xs text-[var(--foreground)]">
                            <div className="mb-1 flex items-center gap-1.5 text-[11px] font-medium text-[var(--warning-foreground)]">
                              <Lock className="h-3 w-3" />
                              {t('wb.internalNote')} · {formatTime(m.created_at)}
                            </div>
                            <div className="whitespace-pre-wrap leading-relaxed">{m.content}</div>
                          </div>
                        </div>
                      )
                    }

                    if (m.role === 'system') {
                      if (meta.event === 'context_cleared') {
                        return (
                          <div key={m.id} className="space-y-4">
                            {dayDividerEl}
                            <div className="flex items-center gap-3 py-1">
                              <div className="h-px flex-1 border-t border-dashed border-[var(--border)]" />
                              <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--card)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--muted-foreground)]">
                                <Scissors className="h-3 w-3 opacity-70" />
                                <span>{t('wb.contextClearedDivider')}</span>
                                <span className="text-[10px] font-normal opacity-75 tabular-nums">
                                  {formatTime(m.created_at)}
                                </span>
                              </span>
                              <div className="h-px flex-1 border-t border-dashed border-[var(--border)]" />
                            </div>
                          </div>
                        )
                      }
                      return (
                        <div key={m.id} className="space-y-4">
                          {dayDividerEl}
                          <div className="flex justify-center py-0.5">
                            <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--secondary)] px-3 py-1 text-[11px] text-[var(--muted-foreground)]">
                              <span>{m.content}</span>
                              <span className="text-[10px] opacity-75 tabular-nums">
                                {formatTime(m.created_at)}
                              </span>
                            </span>
                          </div>
                        </div>
                      )
                    }

                    const isVisitor = m.role === 'visitor'
                    const isOperator = m.role === 'operator'

                    if (isVisitor) {
                      const turnId = `turn-${m.id}`
                      const isHighlighted = highlightedTurnId === turnId
                      return (
                        <div
                          key={m.id}
                          data-turn-id={turnId}
                          className={cn(
                            'scroll-mt-5 space-y-4 rounded-2xl transition-colors duration-500',
                            isHighlighted && 'bg-[var(--accent)] p-2 -mx-2 ring-1 ring-[var(--border)]',
                          )}
                        >
                          {dayDividerEl}
                          <div className="group/msg flex items-start gap-2.5">
                            <UserAvatar name={activeVisitorName} size="sm" />
                            <div className="max-w-[78%]">
                              <div className="mb-1 text-[11px] text-[var(--muted-foreground)]">
                                {activeVisitorName}
                              </div>
                              <div className="rounded-2xl rounded-tl-sm bg-[var(--message-surface)] px-4 py-2.5 text-[14px] leading-relaxed text-[var(--message-foreground)]">
                                <div className="space-y-2">
                                  {m.metadata?.card && <OrderCard order={m.metadata.card} compact />}
                                  {Array.isArray(m.metadata?.attachments) && m.metadata.attachments.length > 0 && (
                                    <div className="space-y-1.5">
                                      <div className="flex flex-wrap gap-1.5">
                                        {(m.metadata.attachments as UploadedAttachment[]).map((att) => (
                                          <button
                                            key={att.id}
                                            type="button"
                                            onClick={() => setLightboxUrl(att.url)}
                                            className="cursor-pointer overflow-hidden rounded-xl ring-1 ring-[var(--border)]"
                                          >
                                            <img
                                              src={att.url}
                                              alt={att.filename}
                                              className="h-24 w-24 object-cover transition-transform hover:scale-105"
                                            />
                                          </button>
                                        ))}
                                      </div>
                                      {(m.metadata.attachments as UploadedAttachment[]).map(
                                        (att) =>
                                          att.analysis_text && (
                                            <div
                                              key={`${att.id}-note`}
                                              className="rounded-lg bg-[var(--card)]/90 px-2.5 py-1.5 text-[11px] text-[var(--muted-foreground)]"
                                            >
                                              图片识别：{att.analysis_text}
                                            </div>
                                          ),
                                      )}
                                    </div>
                                  )}
                                  <div className="whitespace-pre-wrap">{m.content}</div>
                                </div>
                              </div>
                              <MessageMetaBar text={m.content} createdAt={m.created_at} align="left" />
                            </div>
                          </div>
                        </div>
                      )
                    }

                    if (isOperator) {
                      return (
                        <div key={m.id} className="space-y-4">
                          {dayDividerEl}
                          <div className="group/msg flex items-start justify-end gap-2.5">
                            <div className="max-w-[78%] text-right">
                              <div className="mb-1 text-[11px] text-[var(--muted-foreground)]">
                                {profile?.name || '人工坐席'}
                              </div>
                              <div className="inline-block rounded-2xl rounded-tr-sm border border-[var(--primary)]/20 bg-[var(--primary)]/10 px-4 py-2.5 text-left text-[14px] leading-relaxed text-[var(--foreground)]">
                                <MarkdownBody content={m.content} />
                              </div>
                              <MessageMetaBar text={m.content} createdAt={m.created_at} align="right" />
                            </div>
                            <UserAvatar
                              src={profile?.avatar_url || 'preset:agent-luna'}
                              name={profile?.name || '人工坐席'}
                              size="sm"
                            />
                          </div>
                        </div>
                      )
                    }

                    // AI Assistant Reply — open-canvas prose + borderless WorkLog
                    return (
                      <div key={m.id} className="space-y-4">
                        {dayDividerEl}
                        <div className="group/msg flex flex-col items-start">
                          <div className="w-full min-w-0">
                            <AssistantWorkLog
                              toolSteps={toolSteps}
                              reasoning={reasoning}
                              latencyMs={latencyMs}
                            />
                            <div className="text-[14px] leading-7 text-[var(--foreground)]">
                              <MarkdownBody content={m.content} />
                            </div>
                            {Array.isArray(m.metadata?.cards) && m.metadata.cards.length > 0 && (
                              <div className="mt-2.5 max-w-md space-y-2">
                                {m.metadata.cards.map((card, cIdx) => (
                                  <StructuredCard
                                    key={`${card.type ?? 'order'}-${card.order_id}-${cIdx}`}
                                    card={card}
                                    compact
                                  />
                                ))}
                              </div>
                            )}
                            <MessageMetaBar
                              text={m.content}
                              createdAt={m.created_at}
                              latencyMs={latencyMs}
                              citations={citations}
                              align="left"
                              onSelectCitation={(c) => setActiveCitation(c)}
                            />
                          </div>
                        </div>
                      </div>
                    )
                  })}
                </div>
              </div>
              <ScrollToBottomButton
                visible={showScrollBottom}
                onClick={() => scrollToBottom('smooth')}
              />
            </div>

            {/* Floating Frosted-Glass ComposerSurface */}
            <div className="shrink-0 bg-gradient-to-t from-[var(--background)] via-[var(--background)]/95 to-transparent px-4 pb-4 pt-2 sm:px-6">
              <div className="mx-auto max-w-[46rem]">
                <div
                  className={cn(
                    'relative rounded-2xl transition-[border-color,box-shadow]',
                    visibility === 'internal'
                      ? 'border border-[var(--warning)]/40 bg-[var(--warning-surface)]'
                      : 'composer-glass focus-within:border-[var(--ring)]/55 focus-within:ring-2 focus-within:ring-[var(--ring)]/18',
                  )}
                >
                  <textarea
                    rows={2}
                    value={composer}
                    onChange={(e) => {
                      const val = e.target.value
                      setComposer(val)
                      if (val.startsWith('/')) {
                        setCannedOpen(true)
                        setCannedIdx(0)
                      } else if (cannedOpen && !val.startsWith('/')) {
                        setCannedOpen(false)
                      }
                      e.currentTarget.style.height = 'auto'
                      e.currentTarget.style.height = `${Math.min(e.currentTarget.scrollHeight, 150)}px`
                    }}
                    onKeyDown={(e) => {
                      if (cannedOpen && filteredCanned.length > 0) {
                        if (e.key === 'ArrowDown') {
                          e.preventDefault()
                          setCannedIdx((idx) => (idx + 1) % filteredCanned.length)
                          return
                        }
                        if (e.key === 'ArrowUp') {
                          e.preventDefault()
                          setCannedIdx((idx) => (idx - 1 + filteredCanned.length) % filteredCanned.length)
                          return
                        }
                        if ((e.key === 'Enter' || e.key === 'Tab') && !e.metaKey && !e.ctrlKey && composer.startsWith('/')) {
                          e.preventDefault()
                          const chosen = filteredCanned[Math.min(cannedIdx, filteredCanned.length - 1)]
                          if (chosen) {
                            setComposer(chosen.content)
                            setCannedOpen(false)
                          }
                          return
                        }
                        if (e.key === 'Escape') {
                          e.preventDefault()
                          setCannedOpen(false)
                          return
                        }
                      }
                      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
                        e.preventDefault()
                        void handleReply()
                      }
                    }}
                    placeholder={
                      visibility === 'internal'
                        ? t('wb.notePlaceholder')
                        : t('wb.replyPlaceholder')
                    }
                    className="w-full resize-none bg-transparent px-4 pb-1 pt-3 text-[14px] leading-relaxed text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
                  />
                  <div className="flex items-center justify-between px-3 py-2">
                    <div className="flex items-center gap-1">
                      <div className="inline-flex items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5">
                        <button
                          type="button"
                          onClick={() => setVisibility('public')}
                          className={cn(
                            'cursor-pointer rounded-md px-2 py-0.5 text-[11.5px] font-medium transition-colors',
                            visibility === 'public'
                              ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                              : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                          )}
                        >
                          {t('wb.publicReply')}
                        </button>
                        <button
                          type="button"
                          onClick={() => setVisibility('internal')}
                          className={cn(
                            'inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-0.5 text-[11.5px] font-medium transition-colors',
                            visibility === 'internal'
                              ? 'bg-[var(--warning)]/20 text-[var(--warning-foreground)]'
                              : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                          )}
                        >
                          <Lock className="h-3 w-3" />
                          {t('wb.internalNote')}
                        </button>
                      </div>

                      <div className="relative ml-0.5">
                        <button
                          type="button"
                          onClick={() => setCannedOpen((v) => !v)}
                          className={cn(
                            'inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg px-2 text-[11.5px] font-medium transition-colors',
                            cannedOpen
                              ? 'bg-[var(--accent)] text-[var(--foreground)]'
                              : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                          )}
                        >
                          <Zap className="h-3 w-3" />
                          {t('wb.quickReplies')}
                        </button>
                        <PopoverPanel
                          open={cannedOpen}
                          onClose={() => setCannedOpen(false)}
                          className="absolute bottom-9 left-0 max-h-72 w-96 overflow-y-auto p-1.5"
                        >
                          {filteredCanned.map((item, idx) => (
                            <button
                              key={item.id}
                              type="button"
                              onClick={() => {
                                setComposer(item.content)
                                setCannedOpen(false)
                              }}
                              className={cn(
                                'block w-full cursor-pointer rounded-lg px-3 py-2 text-left text-xs transition-colors',
                                idx === cannedIdx && composer.startsWith('/')
                                  ? 'bg-[var(--accent)] text-[var(--foreground)]'
                                  : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                              )}
                            >
                              <div className="mb-0.5 flex items-center gap-2">
                                <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] font-semibold text-[var(--foreground)]">
                                  /{item.short_code}
                                </span>
                                <span className="truncate font-medium text-[var(--foreground)]">
                                  {item.title}
                                </span>
                              </div>
                              <div className="line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                                {item.content}
                              </div>
                            </button>
                          ))}
                        </PopoverPanel>
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <span className="hidden items-center gap-1 text-[10px] text-[var(--muted-foreground)] sm:inline-flex">
                        <Kbd>⌘↵</Kbd>
                      </span>
                      <button
                        type="button"
                        disabled={busy || !composer.trim()}
                        onClick={() => void handleReply()}
                        title={visibility === 'internal' ? t('wb.internalNote') : t('wb.publicReply')}
                        aria-label={visibility === 'internal' ? t('wb.internalNote') : t('wb.publicReply')}
                        className={cn(
                          'flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-white shadow-xs transition-[filter,transform] active:scale-[0.95] disabled:opacity-30',
                          visibility === 'internal'
                            ? 'bg-amber-600 hover:brightness-105'
                            : 'bg-[var(--primary)] inset-shadow-[0_1px_rgb(255_255_255/16%)] hover:brightness-105',
                        )}
                      >
                        <ArrowUp className="h-4 w-4" />
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center text-sm text-[var(--muted-foreground)]">
            {t('wb.selectPrompt')}
          </div>
        )}
      </section>

      {/* Col 3: Dockable Right Details Drawer (flat hairline sections) */}
      {inspectorOpen && (
        <>
          <div
            className="vera-backdrop fixed inset-0 z-30 xl:hidden"
            onClick={() => setInspectorOpen(false)}
          />
          <aside className="fixed inset-y-0 right-0 z-40 flex w-[min(320px,90vw)] shrink-0 min-h-0 flex-col overflow-hidden border-l border-[var(--sidebar-border)] bg-[var(--sidebar)] shadow-2xl xl:static xl:z-auto xl:w-[308px] xl:shadow-none">
            <div className="flex h-[52px] shrink-0 items-end justify-between border-b border-[var(--border)] px-5">
              <div className="flex items-end gap-5">
                {[
                  { id: 'crm' as const, label: t('wb.tabCustomer') },
                  { id: 'copilot' as const, label: t('wb.tabCopilot') },
                  { id: 'context' as const, label: t('wb.tabActivity') },
                ].map((tabItem) => (
                  <button
                    key={tabItem.id}
                    type="button"
                    onClick={() => setRightTab(tabItem.id)}
                    className={cn(
                      'cursor-pointer border-b-2 pb-3 text-[12.5px] font-medium transition-colors',
                      rightTab === tabItem.id
                        ? 'border-[var(--primary)] text-[var(--foreground)]'
                        : 'border-transparent text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                    )}
                  >
                    {tabItem.label}
                  </button>
                ))}
              </div>
              <button
                type="button"
                onClick={() => setInspectorOpen(false)}
                className="mb-2.5 cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] xl:hidden"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>

          {ticketNotice && (
            <div className="mx-4 mt-3 flex items-center justify-between rounded-lg border border-[var(--success)]/25 bg-[var(--success-surface)] px-3 py-2 text-xs text-[var(--success-foreground)]">
              <span>{ticketNotice}</span>
              <Link to="/desk/tickets" className="font-medium underline">
                查看
              </Link>
            </div>
          )}

          <div className="flex-1 overflow-y-auto px-5 py-4">
            {rightTab === 'copilot' && (
              <div className="space-y-4">
                <div className="flex items-center justify-between">
                  <span className="text-xs font-medium text-[var(--foreground)]">{t('wb.copilotTitle')}</span>
                  <button
                    type="button"
                    disabled={!activeId || assistLoading}
                    onClick={() => void handleGenerateAssist()}
                    className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg bg-[var(--primary)] px-2.5 text-[11px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
                  >
                    {assistLoading ? <Loader2 className="h-3 w-3 animate-spin" /> : null}
                    {assist ? t('wb.copilotRegenerate') : t('wb.copilotGenerate')}
                  </button>
                </div>

                {assist ? (
                  <div className="space-y-4 divide-y divide-[var(--border)] text-xs">
                    <div className="space-y-1.5">
                      <div className="flex items-center justify-between text-[11px] text-[var(--muted-foreground)]">
                        <span>{t('wb.copilotSummary')}</span>
                        <span>{t('wb.copilotConfidence', { level: assist.confidence })}</span>
                      </div>
                      <p className="leading-relaxed text-[var(--foreground)]">{assist.summary}</p>
                    </div>

                    <div className="space-y-2.5 pt-4">
                      <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                        {t('wb.copilotEditableHint')}
                      </div>
                      <p className="whitespace-pre-wrap rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 leading-relaxed text-[var(--foreground)]">
                        {assist.suggested_reply}
                      </p>
                      <div className="flex gap-2">
                        <button
                          type="button"
                          onClick={() => {
                            setVisibility('public')
                            setComposer(assist.suggested_reply)
                          }}
                          className="h-7.5 flex-1 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] text-xs font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
                        >
                          {t('wb.copilotInsert')}
                        </button>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={async () => {
                            if (!activeId) return
                            setBusy(true)
                            try {
                              await deskApi.reply(token, activeId, assist.suggested_reply, 'public')
                              await refreshDetail(activeId)
                            } finally {
                              setBusy(false)
                            }
                          }}
                          className="h-7.5 flex-1 cursor-pointer rounded-lg bg-[var(--primary)] text-xs font-medium text-[var(--primary-foreground)] hover:brightness-105 disabled:opacity-40"
                        >
                          {t('wb.copilotSendNow')}
                        </button>
                      </div>
                    </div>

                    {assist.recommended_actions?.length > 0 && (
                      <div className="pt-4">
                        <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                          {t('wb.copilotActions')}
                        </div>
                        <ul className="mt-1.5 list-disc space-y-1 pl-4 text-[var(--foreground)]">
                          {assist.recommended_actions.map((act, idx) => (
                            <li key={idx}>{act}</li>
                          ))}
                        </ul>
                      </div>
                    )}

                    {assist.citations?.length > 0 && (
                      <div className="pt-4">
                        <div className="text-[11px] font-medium text-[var(--muted-foreground)]">
                          {t('wb.copilotCitations')}
                        </div>
                        <div className="mt-1.5 divide-y divide-[var(--border)]">
                          {assist.citations.map((c) => (
                            <div key={c.doc_id} className="py-2 first:pt-0">
                              <div className="font-medium text-[var(--foreground)]">{c.title}</div>
                              <p className="mt-0.5 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                                {c.excerpt}
                              </p>
                            </div>
                          ))}
                        </div>
                      </div>
                    )}
                  </div>
                ) : (
                  <p className="py-8 text-center text-xs leading-relaxed text-[var(--muted-foreground)]">
                    {t('wb.copilotEmpty')}
                  </p>
                )}
              </div>
            )}

            {rightTab === 'crm' && (
              <div>
                {crm ? (
                  <div className="divide-y divide-[var(--border)]">
                    {/* Customer Summary — flat hairline section */}
                    <div className="pb-4">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-sm font-semibold text-[var(--foreground)]">
                          {crm.visitor.display_name || crm.visitor.external_id}
                        </span>
                        <span className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--warning-foreground)]">
                          <span className="h-1.5 w-1.5 rounded-full bg-[var(--warning)]" />
                          {crm.visitor.tier.includes('VIP')
                            ? t('wb.crmTierVip')
                            : crm.visitor.tier === '普通会员'
                              ? t('wb.crmTierStandard')
                              : crm.visitor.tier}
                        </span>
                      </div>
                      <div className="mt-1 text-[11.5px] text-[var(--muted-foreground)]">
                        {crm.visitor.external_id} ·{' '}
                        {t('wb.crmHistoryCount', { count: crm.visitor.conversation_count })}
                      </div>
                      {crm.visitor.tags.length > 0 && (
                        <div className="mt-2 flex flex-wrap gap-x-2.5 gap-y-1 text-[11.5px] text-[var(--muted-foreground)]">
                          {crm.visitor.tags.map((tag) => (
                            <span key={tag}>
                              {tag === '线上访客'
                                ? t('wb.crmTagOnline')
                                : tag === '高价值订单'
                                  ? t('wb.crmTagHighValue')
                                  : tag}
                            </span>
                          ))}
                        </div>
                      )}
                    </div>

                    {/* Real-Time Emotion & Intent Insights + Storefront Activity Trail */}
                    {(insights?.insight || (insights?.activities?.length ?? 0) > 0) && (
                      <div className="space-y-3 py-4">
                        {insights?.insight && (
                          <div className="space-y-2">
                            <div className="flex items-center justify-between">
                              <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                                <Activity className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                                {t('wb.insightsTitle')}
                              </h4>
                              <span
                                className={cn(
                                  'inline-flex items-center gap-1 text-[11px] font-medium tabular-nums',
                                  insights.insight.emotion_score <= 2
                                    ? 'text-[var(--error-foreground)]'
                                    : insights.insight.emotion_score >= 4
                                      ? 'text-[var(--success-foreground)]'
                                      : 'text-[var(--muted-foreground)]',
                                )}
                              >
                                <span
                                  className={cn(
                                    'h-1.5 w-1.5 rounded-full',
                                    insights.insight.emotion_score <= 2
                                      ? 'bg-[var(--error)]'
                                      : insights.insight.emotion_score >= 4
                                        ? 'bg-[var(--success)]'
                                        : 'bg-[var(--muted-foreground)]',
                                  )}
                                />
                                {t('wb.insightEmotion')} {insights.insight.emotion_score}/5
                              </span>
                            </div>
                            <div className="flex items-center gap-2 text-[11.5px]">
                              <span className="text-[var(--muted-foreground)]">{t('wb.insightIntent')}</span>
                              <span className="font-medium text-[var(--foreground)]">
                                {insights.insight.intent === 'complaint'
                                  ? t('wb.intentComplaint')
                                  : insights.insight.intent === 'refund'
                                    ? t('wb.intentRefund')
                                    : insights.insight.intent === 'shipping'
                                      ? t('wb.intentShipping')
                                      : insights.insight.intent === 'invoice'
                                        ? t('wb.intentInvoice')
                                        : insights.insight.intent === 'purchase'
                                          ? t('wb.intentPurchase')
                                          : t('wb.intentInquiry')}
                              </span>
                            </div>
                            <p className="border-l-2 border-[var(--border)] pl-2.5 text-[12px] leading-relaxed text-[var(--muted-foreground)]">
                              {insights.insight.summary}
                            </p>
                          </div>
                        )}

                        <div className="space-y-1.5">
                          <h4 className="text-[11.5px] font-medium text-[var(--muted-foreground)]">
                            {t('wb.activitiesTitle')} ({insights?.activities?.length ?? 0})
                          </h4>
                          {(insights?.activities?.length ?? 0) === 0 ? (
                            <p className="text-[11.5px] text-[var(--muted-foreground)]">
                              {t('wb.activitiesEmpty')}
                            </p>
                          ) : (
                            <div className="divide-y divide-[var(--border)]">
                              {(insights?.activities ?? []).slice(0, 6).map((act) => (
                                <div key={act.id} className="py-1.5 text-[11.5px]">
                                  <div className="flex items-center justify-between gap-2">
                                    <span className="truncate font-medium text-[var(--foreground)]">
                                      {act.title}
                                    </span>
                                    <span className="shrink-0 text-[10.5px] text-[var(--muted-foreground)] tabular-nums">
                                      {formatTime(act.created_at)}
                                    </span>
                                  </div>
                                  {act.page_url && (
                                    <div className="truncate text-[10.5px] text-[var(--muted-foreground)]">
                                      {act.page_url}
                                    </div>
                                  )}
                                </div>
                              ))}
                            </div>
                          )}
                        </div>
                      </div>
                    )}

                    {/* Cross-session Visitor Long-Term Memory */}
                    <div className="py-4">
                      <div className="flex items-center justify-between gap-2">
                        <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                          <Brain className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                          {t('wb.memories')} ({memories.length})
                        </h4>
                        <div className="flex items-center gap-2">
                          <Switch
                            checked={visitorMemoryEnabled}
                            onCheckedChange={async (checked) => {
                              if (!activeId) return
                              setVisitorMemoryEnabled(checked)
                              await deskApi.setVisitorMemoryEnabled(token, activeId, checked)
                              await refreshDetail(activeId)
                            }}
                            ariaLabel={t('wb.crmMemoryToggle')}
                          />
                          <button
                            type="button"
                            onClick={() => setAddingMemory((v) => !v)}
                            className="inline-flex cursor-pointer items-center gap-0.5 text-[11.5px] font-medium text-[var(--primary)] hover:underline"
                          >
                            <Plus className="h-3 w-3" />
                            {addingMemory ? t('wb.collapse') : t('wb.add')}
                          </button>
                          {(memories.length > 0 || pendingMemories.length > 0) && (
                            <button
                              type="button"
                              onClick={async () => {
                                if (!activeId || !window.confirm(t('wb.crmClearMemoriesConfirm'))) return
                                await deskApi.clearConversationMemories(token, activeId)
                                setMemoryHistory([])
                                await refreshDetail(activeId)
                              }}
                              className="cursor-pointer text-[11px] text-[var(--muted-foreground)] hover:text-[var(--error-foreground)]"
                              title={t('wb.crmClearMemories')}
                            >
                              {t('wb.crmClearMemories')}
                            </button>
                          )}
                        </div>
                      </div>

                      {!visitorMemoryEnabled && (
                        <p className="mt-1.5 rounded-lg bg-[var(--secondary)] px-2.5 py-1.5 text-[11px] text-[var(--muted-foreground)]">
                          {t('wb.crmMemoryPaused')}
                        </p>
                      )}

                      {pendingMemories.length > 0 && (
                        <div className="mt-2.5 space-y-1.5 rounded-lg border border-amber-200/80 bg-amber-50/60 p-2">
                          <div className="text-[11px] font-medium text-amber-900">
                            {t('wb.crmPendingMemories')} ({pendingMemories.length})
                          </div>
                          {pendingMemories.map((pm) => (
                            <div key={pm.id} className="flex items-start justify-between gap-2 text-[11.5px]">
                              <div className="min-w-0 leading-relaxed text-[var(--foreground)]">
                                <span className="mr-1 text-[10.5px] font-medium text-amber-800">
                                  [{memoryCategoryLabel(pm.category, locale)}]
                                </span>
                                {pm.content}
                              </div>
                              <div className="flex shrink-0 items-center gap-1">
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await deskApi.approveVisitorMemory(token, pm.id)
                                    if (activeId) await refreshDetail(activeId)
                                  }}
                                  className="cursor-pointer rounded p-0.5 text-emerald-700 hover:bg-emerald-100"
                                  title={t('wb.crmApproveMemory')}
                                >
                                  <Check className="h-3.5 w-3.5" />
                                </button>
                                <button
                                  type="button"
                                  onClick={async () => {
                                    await deskApi.rejectVisitorMemory(token, pm.id)
                                    if (activeId) await refreshDetail(activeId)
                                  }}
                                  className="cursor-pointer rounded p-0.5 text-[var(--muted-foreground)] hover:bg-rose-100 hover:text-[var(--error-foreground)]"
                                  title={t('wb.crmRejectMemory')}
                                >
                                  <X className="h-3.5 w-3.5" />
                                </button>
                              </div>
                            </div>
                          ))}
                        </div>
                      )}

                      <div className="mt-2 divide-y divide-[var(--border)]">
                        {memories.length === 0 ? (
                          <p className="text-[11.5px] text-[var(--muted-foreground)]">
                            {t('wb.crmNoMemories')}
                          </p>
                        ) : (
                          memories.map((mem) => (
                            <div
                              key={mem.id}
                              className="group flex items-start justify-between gap-2 py-2 text-xs first:pt-1 last:pb-0"
                            >
                              {editingMemId === mem.id ? (
                                <form
                                  onSubmit={async (e) => {
                                    e.preventDefault()
                                    if (!editMemText.trim()) return
                                    await deskApi.updateVisitorMemory(token, mem.id, {
                                      category: editMemCat,
                                      content: editMemText.trim(),
                                      tier: mem.tier ?? 'stable',
                                    })
                                    setEditingMemId(null)
                                    if (activeId) await refreshDetail(activeId)
                                  }}
                                  className="flex w-full gap-1.5"
                                >
                                  <select
                                    value={editMemCat}
                                    onChange={(e) => setEditMemCat(e.target.value as VisitorMemory['category'])}
                                    className="rounded border border-[var(--input)] bg-[var(--card)] px-1 py-0.5 text-[11px]"
                                  >
                                    <option value="profile">{memoryCategoryLabel('profile', locale)}</option>
                                    <option value="preference">{memoryCategoryLabel('preference', locale)}</option>
                                    <option value="invoice">{memoryCategoryLabel('invoice', locale)}</option>
                                    <option value="fact">{memoryCategoryLabel('fact', locale)}</option>
                                    <option value="risk">{memoryCategoryLabel('risk', locale)}</option>
                                  </select>
                                  <input
                                    value={editMemText}
                                    onChange={(e) => setEditMemText(e.target.value)}
                                    className="min-w-0 flex-1 rounded border border-[var(--input)] bg-[var(--card)] px-2 py-0.5 text-[11px] focus:outline-none"
                                  />
                                  <button
                                    type="submit"
                                    className="cursor-pointer rounded bg-[var(--primary)] px-2 py-0.5 text-[10.5px] text-[var(--primary-foreground)]"
                                  >
                                    {t('common.save')}
                                  </button>
                                  <button
                                    type="button"
                                    onClick={() => setEditingMemId(null)}
                                    className="cursor-pointer rounded px-1.5 py-0.5 text-[10.5px] text-[var(--muted-foreground)] hover:bg-[var(--secondary)]"
                                  >
                                    {t('common.cancel')}
                                  </button>
                                </form>
                              ) : (
                                <>
                                  <div className="min-w-0 leading-relaxed">
                                    <span className="mr-1.5 text-[11px] font-medium text-[var(--muted-foreground)]">
                                      [{memoryCategoryLabel(mem.category, locale)}]
                                    </span>
                                    <span className="text-[12px] text-[var(--foreground)]">
                                      {mem.content}
                                    </span>
                                  </div>
                                  <div className="flex shrink-0 items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100">
                                    <button
                                      type="button"
                                      onClick={() => {
                                        setEditingMemId(mem.id)
                                        setEditMemCat(mem.category)
                                        setEditMemText(mem.content)
                                      }}
                                      className="cursor-pointer text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                                      title={t('wb.crmEditMemory')}
                                    >
                                      <Pencil className="h-3 w-3" />
                                    </button>
                                    <button
                                      type="button"
                                      onClick={async () => {
                                        await deskApi.deleteVisitorMemory(token, mem.id)
                                        if (activeId) await refreshDetail(activeId)
                                      }}
                                      className="cursor-pointer text-[var(--muted-foreground)] hover:text-[var(--error-foreground)]"
                                      title={t('wb.crmDeleteMemory')}
                                    >
                                      <Trash2 className="h-3 w-3" />
                                    </button>
                                  </div>
                                </>
                              )}
                            </div>
                          ))
                        )}
                      </div>

                      {addingMemory && (
                        <form
                          onSubmit={async (e) => {
                            e.preventDefault()
                            if (!activeId || !newMemText.trim()) return
                            await deskApi.addConversationMemory(token, activeId, newMemCat, newMemText.trim())
                            setNewMemText('')
                            setAddingMemory(false)
                            await refreshDetail(activeId)
                          }}
                          className="mt-2.5 flex gap-1.5"
                        >
                          <select
                            value={newMemCat}
                            onChange={(e) => setNewMemCat(e.target.value as VisitorMemory['category'])}
                            className="rounded-lg border border-[var(--input)] bg-[var(--card)] px-1.5 py-1 text-[11px] text-[var(--foreground)]"
                          >
                            <option value="profile">{memoryCategoryLabel('profile', locale)}</option>
                            <option value="preference">{memoryCategoryLabel('preference', locale)}</option>
                            <option value="invoice">{memoryCategoryLabel('invoice', locale)}</option>
                            <option value="fact">{memoryCategoryLabel('fact', locale)}</option>
                            <option value="risk">{memoryCategoryLabel('risk', locale)}</option>
                          </select>
                          <input
                            value={newMemText}
                            onChange={(e) => setNewMemText(e.target.value)}
                            placeholder={t('wb.crmAddMemoryPlaceholder')}
                            className="min-w-0 flex-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-2.5 py-1 text-[11px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
                          />
                          <button
                            type="submit"
                            disabled={!newMemText.trim()}
                            className="cursor-pointer rounded-lg bg-[var(--primary)] px-2.5 py-1 text-[11px] font-medium text-[var(--primary-foreground)] disabled:opacity-40"
                          >
                            {t('common.save')}
                          </button>
                        </form>
                      )}

                      <div className="mt-2">
                        <button
                          type="button"
                          onClick={async () => {
                            if (!activeId) return
                            const next = !showMemoryHistory
                            setShowMemoryHistory(next)
                            if (next) {
                              const bundle = await deskApi.listConversationMemories(token, activeId, true).catch(() => null)
                              setMemoryHistory(bundle?.history ?? [])
                            }
                          }}
                          className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                        >
                          <History className="h-3 w-3" />
                          {showMemoryHistory ? t('wb.crmHistoryHide') : t('wb.crmHistoryToggle')}
                        </button>
                        {showMemoryHistory && (
                          <div className="mt-1.5 space-y-1 border-l-2 border-[var(--border)] pl-2.5 text-[11px] text-[var(--muted-foreground)]">
                            {memoryHistory.length === 0 ? (
                              <div>{t('wb.crmNoHistory')}</div>
                            ) : (
                              memoryHistory.map((hm) => (
                                <div key={hm.id} className="leading-snug line-through opacity-75">
                                  [{memoryCategoryLabel(hm.category, locale)}] {hm.content}
                                </div>
                              ))
                            )}
                          </div>
                        )}
                      </div>
                    </div>

                    {/* Customer Orders */}
                    <div className="py-4">
                      <div className="mb-2.5 flex items-center justify-between">
                        <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                          <Package className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                          {t('wb.recentOrders')} ({crm.orders?.length ?? 0})
                        </h4>
                        {(crm.orders?.length ?? 0) > 2 && (
                          <button
                            type="button"
                            onClick={() => setShowAllOrders((v) => !v)}
                            className="cursor-pointer text-[11.5px] font-medium text-[var(--primary)] hover:underline"
                          >
                            {showAllOrders ? t('wb.collapse') : t('wb.crmExpandAll')}
                          </button>
                        )}
                      </div>
                      <div className="space-y-2">
                        {visibleOrders.length ? (
                          visibleOrders.map((ord) => <OrderCard key={ord.order_id} order={ord} compact />)
                        ) : (
                          <p className="text-[11.5px] text-[var(--muted-foreground)]">
                            {t('wb.crmNoOrders')}
                          </p>
                        )}
                      </div>
                    </div>

                    {/* Linked Tickets */}
                    <div className="pt-4">
                      <div className="mb-2 flex items-center justify-between">
                        <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                          <ClipboardList className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                          {t('wb.linkedTickets')} ({crm.tickets?.length ?? 0})
                        </h4>
                        <Link to="/desk/tickets" className="text-[11.5px] font-medium text-[var(--primary)] hover:underline">
                          {t('wb.ticketCenter')}
                        </Link>
                      </div>
                      <div className="divide-y divide-[var(--border)]">
                        {visibleTickets.length ? (
                          <>
                            {visibleTickets.map((tk) => (
                              <Link
                                key={tk.id}
                                to="/desk/tickets"
                                className="flex items-center justify-between gap-2 py-2 text-xs transition-colors hover:text-[var(--primary)]"
                              >
                                <span className="truncate text-[var(--foreground)]">{tk.title}</span>
                                <span className="shrink-0 text-[11px] text-[var(--muted-foreground)]">
                                  {ticketStatusLabel(tk.status, locale)}
                                </span>
                              </Link>
                            ))}
                            {(crm.tickets?.length ?? 0) > 2 && (
                              <button
                                type="button"
                                onClick={() => setShowAllTickets((v) => !v)}
                                className="w-full cursor-pointer pt-2 text-center text-[11.5px] font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                              >
                                {showAllTickets
                                  ? t('wb.crmCollapseTickets')
                                  : t('wb.crmMoreTickets', { count: (crm.tickets?.length ?? 0) - 2 })}
                              </button>
                            )}
                          </>
                        ) : (
                          <p className="text-[11.5px] text-[var(--muted-foreground)]">
                            {t('wb.crmNoTickets')}
                          </p>
                        )}
                      </div>
                    </div>
                  </div>
                ) : (
                  <p className="py-10 text-center text-xs text-[var(--muted-foreground)]">
                    {t('wb.crmSelectPrompt')}
                  </p>
                )}
              </div>
            )}

            {rightTab === 'context' && (
              <div className="divide-y divide-[var(--border)]">
                <div className="pb-4">
                  <h3 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                    <AlertTriangle className="h-3.5 w-3.5 text-[var(--warning)]" />
                    {locale === 'en' ? 'Human Handoff Summary' : '人工交接摘要'}
                  </h3>
                  {handoffPkg ? (
                    <div className="mt-2.5 space-y-2 border-l-2 border-[var(--border)] pl-3 text-xs">
                      <div>
                        <div className="text-[10.5px] text-[var(--muted-foreground)]">
                          {locale === 'en' ? 'Trigger Reason' : '触发原因'}
                        </div>
                        <div className="mt-0.5 font-medium text-[var(--foreground)]">
                          {handoffPkg.reason}
                        </div>
                      </div>
                      <div>
                        <div className="text-[10.5px] text-[var(--muted-foreground)]">
                          {locale === 'en' ? 'Customer Intent' : '客户意图'}
                        </div>
                        <div className="mt-0.5 text-[var(--muted-foreground)]">
                          {handoffPkg.intent || '—'}
                        </div>
                      </div>
                      <div>
                        <div className="text-[10.5px] text-[var(--muted-foreground)]">
                          {locale === 'en' ? 'Suggested Next Step' : '建议下一步'}
                        </div>
                        <div className="mt-0.5 text-[var(--muted-foreground)]">
                          {handoffPkg.suggested_next_step}
                        </div>
                      </div>
                    </div>
                  ) : (
                    <p className="mt-2 text-[11.5px] text-[var(--muted-foreground)]">
                      {locale === 'en' ? 'No human handoff triggered in this conversation' : '当前会话未触发转人工'}
                    </p>
                  )}
                </div>

                <div className="pt-4">
                  <button
                    type="button"
                    onClick={() => setShowTrace((v) => !v)}
                    className="flex w-full cursor-pointer items-center justify-between text-xs font-medium text-[var(--foreground)]"
                  >
                    <span className="flex items-center gap-1.5">
                      <Database className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                      {locale === 'en' ? `Tool Executions (${toolTrace.length})` : `业务操作记录 (${toolTrace.length})`}
                    </span>
                    {showTrace ? (
                      <ChevronDown className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    ) : (
                      <ChevronRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    )}
                  </button>
                  {showTrace && (
                    <div className="mt-2.5 divide-y divide-[var(--border)]">
                      {toolTrace.length === 0 ? (
                        <p className="text-[11.5px] text-[var(--muted-foreground)]">
                          {locale === 'en' ? 'No tool executions yet' : '暂无操作记录'}
                        </p>
                      ) : (
                        toolTrace.map((t) => (
                          <div key={t.id} className="py-2 text-xs">
                            <div className="flex items-center justify-between">
                              <span className="font-mono text-[11px] font-medium text-[var(--foreground)]">
                                {t.tool_name}
                              </span>
                              <span
                                className={cn(
                                  'text-[10.5px] font-medium',
                                  t.status === 'succeeded' && 'text-[var(--success-foreground)]',
                                  t.status === 'uncertain' && 'text-[var(--error-foreground)]',
                                  t.status === 'failed' && 'text-[var(--muted-foreground)]',
                                )}
                              >
                                {t.status}
                              </span>
                            </div>
                            {t.error_message && (
                              <div className="mt-1 text-[11px] text-[var(--error-foreground)]">
                                {t.error_message}
                              </div>
                            )}
                          </div>
                        ))
                      )}
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>
        </aside>
        </>
      )}

      {/* 1-Click Create Ticket Modal */}
      <ModalDialog
        open={ticketModalOpen}
        onClose={() => setTicketModalOpen(false)}
        title={t('tickets.createModalTitle')}
        description={
          locale === 'en'
            ? 'Link the current customer & transcript to track SLA resolution in Tickets.'
            : '关联当前客户与对话上下文，进入工单台跟进 SLA'
        }
        footer={
          <>
            <button
              type="button"
              onClick={() => setTicketModalOpen(false)}
              className="h-8 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] px-3.5 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] active:scale-[0.97]"
            >
              {t('common.cancel')}
            </button>
            <button
              type="button"
              disabled={busy || !ticketTitle.trim()}
              onClick={() => void handleCreateTicket()}
              className="h-8 cursor-pointer rounded-lg bg-[var(--primary)] px-4 text-xs font-medium text-[var(--primary-foreground)] shadow-2xs transition-[filter,transform] hover:brightness-105 active:scale-[0.97] disabled:opacity-40"
            >
              {t('tickets.createSubmit')}
            </button>
          </>
        }
      >
        <div className="space-y-3 text-xs">
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldTitle')}</label>
            <input
              value={ticketTitle}
              onChange={(e) => setTicketTitle(e.target.value)}
              className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldCategory')}</label>
              <select
                value={ticketCategory}
                onChange={(e) => setTicketCategory(e.target.value)}
                className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              >
                <option value="refund">{t('tickets.catRefund')}</option>
                <option value="shipping">{t('tickets.catShipping')}</option>
                <option value="invoice">{t('tickets.catInvoice')}</option>
                <option value="complaint">{t('tickets.catComplaint')}</option>
                <option value="general">{t('tickets.catGeneral')}</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldPriority')}</label>
              <select
                value={ticketPriority}
                onChange={(e) => setTicketPriority(e.target.value)}
                className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              >
                <option value="low">{t('tickets.priorityLow')} (SLA 72h)</option>
                <option value="normal">{t('tickets.priorityNormal')} (SLA 24h)</option>
                <option value="urgent">{t('tickets.priorityUrgent')} (SLA 4h)</option>
                <option value="critical">{t('tickets.priorityCritical')} (SLA 2h)</option>
              </select>
            </div>
          </div>
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]">问题描述</label>
            <textarea
              rows={3}
              value={ticketDesc}
              onChange={(e) => setTicketDesc(e.target.value)}
              className="w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 py-2 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
        </div>
      </ModalDialog>

      <FloatingToast message={ticketNotice} onClose={() => setTicketNotice(null)} />

      {lightboxUrl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/75 p-6 backdrop-blur-xs"
          onClick={() => setLightboxUrl(null)}
        >
          <img
            src={lightboxUrl}
            alt="图片凭证大图"
            className="max-h-full max-w-full rounded-2xl object-contain shadow-2xl"
          />
        </div>
      )}

      <ModalDialog
        open={Boolean(activeCitation)}
        onClose={() => setActiveCitation(null)}
        title={activeCitation?.title || t('wb.citationModalTitle')}
        description={
          typeof activeCitation?.score === 'number'
            ? t('wb.citationRelevance', { score: activeCitation.score.toFixed(2) })
            : t('wb.citationModalTitle')
        }
        closeLabel={t('common.close')}
        footer={
          <div className="flex w-full items-center justify-between gap-2">
            <Link
              to="/desk/knowledge"
              onClick={() => setActiveCitation(null)}
              className="text-xs font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)] hover:underline"
            >
              {t('nav.knowledge')} →
            </Link>
            <button
              type="button"
              onClick={() => setActiveCitation(null)}
              className="h-8 cursor-pointer rounded-lg bg-[var(--primary)] px-3.5 text-xs font-medium text-[var(--primary-foreground)] hover:brightness-105"
            >
              {t('common.close')}
            </button>
          </div>
        }
      >
        <div className="max-h-80 overflow-y-auto rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3.5 text-xs text-[var(--foreground)]">
          <MarkdownBody
            content={activeCitation?.excerpt?.trim() || t('wb.citationNoExcerpt')}
          />
        </div>
      </ModalDialog>
    </div>
  )
}

function conversationStatusMeta(
  status: string,
  assignedOperatorId?: string | null,
  locale: 'zh' | 'en' = 'zh',
): { label: string; dot: string } {
  switch (status) {
    case 'human_handling':
      return assignedOperatorId
        ? { label: locale === 'en' ? 'Human Handling' : '人工接待中', dot: 'bg-[var(--primary)]' }
        : { label: locale === 'en' ? 'Awaiting Agent' : '待人工接入', dot: 'bg-[var(--warning)]' }
    case 'awaiting_approval':
      return { label: locale === 'en' ? 'Pending Approval' : '待审批', dot: 'bg-[var(--warning)]' }
    case 'awaiting_confirmation':
      return { label: locale === 'en' ? 'Awaiting Buyer' : '待客户确认', dot: 'bg-[var(--primary)]' }
    case 'resolved':
      return { label: locale === 'en' ? 'Resolved' : '已解决', dot: 'bg-[var(--success)]' }
    case 'ai_handling':
    default:
      return { label: locale === 'en' ? 'AI Handling' : 'AI 接待中', dot: 'bg-[var(--success)]' }
  }
}

function ticketStatusLabel(status: string, locale: 'zh' | 'en' = 'zh'): string {
  switch (status) {
    case 'resolved':
      return locale === 'en' ? 'Resolved' : '已解决'
    case 'in_progress':
      return locale === 'en' ? 'In Progress' : '处理中'
    case 'open':
      return locale === 'en' ? 'Open' : '待处理'
    case 'closed':
      return locale === 'en' ? 'Closed' : '已关闭'
    default:
      return status
  }
}

function channelBadgeLabel(kind?: string, locale: 'zh' | 'en' = 'zh'): string {
  switch (kind) {
    case 'web_widget':
      return locale === 'en' ? 'Widget' : '网站挂件'
    case 'wecom':
      return locale === 'en' ? 'WeCom' : '企微'
    case 'feishu':
      return locale === 'en' ? 'Feishu' : '飞书'
    case 'wechat_mp':
      return locale === 'en' ? 'WeChat OA' : '公众号'
    case 'webhook':
      return locale === 'en' ? 'Webhook' : '外部渠道'
    default:
      return locale === 'en' ? 'Web' : '网页'
  }
}

function memoryCategoryLabel(cat: VisitorMemory['category'], locale: 'zh' | 'en' = 'zh'): string {
  switch (cat) {
    case 'profile':
      return locale === 'en' ? 'Profile' : '档案'
    case 'preference':
      return locale === 'en' ? 'Preference' : '偏好'
    case 'invoice':
      return locale === 'en' ? 'Invoice' : '开票'
    case 'risk':
      return locale === 'en' ? 'Watch' : '关注'
    default:
      return locale === 'en' ? 'Fact' : '事实'
  }
}
