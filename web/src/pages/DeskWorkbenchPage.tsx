import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router-dom'
import { Lock, Scissors } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { replyDeskWithAttachments, uploadDeskAttachment } from '@/lib/attachmentsApi'
import { revokePendingLocalImages } from '@/lib/imageFiles'
import { usePendingLocalImages } from '@/hooks/usePendingLocalImages'
import { useI18n } from '@/i18n'
import { useDeskPreferences } from '@/lib/prefs'
import type {
  AssistSuggestion,
  ChatMessage,
  Conversation,
  CRMProfileResponse,
  HandoffPackage,
  OperatorProfile,
  Principal,
  ToolExecutionRecord,
  UploadedAttachment,
  VisitorInsightsBundle,
  VisitorMemory,
} from '@/lib/types'
import { FloatingToast, ModalDialog, UserAvatar, cn, formatTime } from '@vera/ui'
import {
  MessageMetaBar,
  ScrollToBottomButton,
  TimelineDayDivider,
  WorkLogRow,
  formatDayDividerLabel,
  isDifferentDay,
  type CitationMeta,
  type ToolStepMeta,
} from '@/components/ConversationTimeline'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { OrderCard } from '@/components/OrderCard'
import { StructuredCard } from '@/components/StructuredCard'
import { TimelineMinimap, buildTimelineTurns } from '@/components/TimelineMinimap'
import { CreateTicketModal } from '@/components/workbench/CreateTicketModal'
import { WorkbenchComposer } from '@/components/workbench/WorkbenchComposer'
import { WorkbenchDetailsDrawer } from '@/components/workbench/WorkbenchDetailsDrawer'
import { WorkbenchHeader } from '@/components/workbench/WorkbenchHeader'
import { WorkbenchQueueSidebar } from '@/components/workbench/WorkbenchQueueSidebar'

interface DeskContext {
  token: string
  operator: Principal | null
  profile?: OperatorProfile | null
}

export function DeskWorkbenchPage() {
  const { token, profile } = useOutletContext<DeskContext>()
  const { locale, t } = useI18n()
  const { prefs } = useDeskPreferences()
  const [searchParams] = useSearchParams()
  const requestedConvId = searchParams.get('conversation')?.trim() ?? ''
  const [filter, setFilter] = useState<string>('')
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [activeId, setActiveId] = useState<string>(() => requestedConvId)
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
  const [mobilePane, setMobilePane] = useState<'list' | 'detail'>(() =>
    requestedConvId ? 'detail' : 'list',
  )

  useEffect(() => {
    if (!requestedConvId) return
    setActiveId((prev) => (prev === requestedConvId ? prev : requestedConvId))
    setMobilePane('detail')
  }, [requestedConvId])
  const [assist, setAssist] = useState<AssistSuggestion | null>(null)
  const [assistLoading, setAssistLoading] = useState(false)
  const [ticketModalOpen, setTicketModalOpen] = useState(false)
  const [ticketTitle, setTicketTitle] = useState('')
  const [ticketDesc, setTicketDesc] = useState('')
  const [ticketCategory, setTicketCategory] = useState('refund')
  const [ticketPriority, setTicketPriority] = useState('normal')
  const [ticketNotice, setTicketNotice] = useState<string | null>(null)
  const [composer, setComposer] = useState('')
  const [visibility, setVisibility] = useState<'public' | 'internal'>('public')
  const {
    pendingImages,
    setPendingImages,
    addPendingImages,
    removePendingImage,
    clearPendingImages,
  } = usePendingLocalImages()
  const [busy, setBusy] = useState(false)
  const [memories, setMemories] = useState<VisitorMemory[]>([])
  const [pendingMemories, setPendingMemories] = useState<VisitorMemory[]>([])
  const [visitorMemoryEnabled, setVisitorMemoryEnabled] = useState(true)
  const [insights, setInsights] = useState<VisitorInsightsBundle | null>(null)
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)
  const [activeCitation, setActiveCitation] = useState<CitationMeta | null>(null)
  const timelineRef = useRef<HTMLDivElement>(null)
  const [showScrollBottom, setShowScrollBottom] = useState(false)
  const [activeTurnId, setActiveTurnId] = useState<string | null>(null)
  const [highlightedTurnId, setHighlightedTurnId] = useState<string | null>(null)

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

  useEffect(() => {
    void refreshList()
  }, [refreshList])

  useEffect(() => {
    setAssist(null)
    setTicketNotice(null)
    clearPendingImages()
    if (activeId) void refreshDetail(activeId)
  }, [activeId, clearPendingImages, refreshDetail])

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
    const trimmed = composer.trim()
    const localImages = pendingImages
    if (!activeId || (!trimmed && localImages.length === 0) || busy) return
    setBusy(true)
    setTicketNotice(null)
    try {
      let uploadedAtts: UploadedAttachment[] | undefined
      if (localImages.length > 0) {
        uploadedAtts = await Promise.all(
          localImages.map((img) => uploadDeskAttachment(token, img.file, activeId)),
        )
      }
      await replyDeskWithAttachments(token, activeId, trimmed, visibility, uploadedAtts)
      setComposer('')
      setPendingImages([])
      revokePendingLocalImages(localImages)
      await refreshDetail(activeId)
    } catch (e: unknown) {
      setTicketNotice(e instanceof Error ? e.message : t('visitor.uploadFailedNotice'))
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
      <WorkbenchQueueSidebar
        mobilePane={mobilePane}
        conversations={conversations}
        activeId={activeId}
        filter={filter}
        onChangeFilter={setFilter}
        onSelectConversation={(id) => {
          setActiveId(id)
          setMobilePane('detail')
        }}
      />

      {/* Col 2: Open-Canvas Conversation Stage */}
      <section
        className={cn(
          'min-w-0 flex-1 flex-col overflow-hidden bg-[var(--background)] lg:flex',
          mobilePane === 'detail' ? 'flex' : 'hidden',
        )}
      >
        {activeConv ? (
          <>
            <WorkbenchHeader
              token={token}
              activeId={activeId}
              activeConv={activeConv}
              activeVisitorName={activeVisitorName}
              busy={busy}
              setBusy={setBusy}
              assistLoading={assistLoading}
              inspectorOpen={inspectorOpen}
              onBackToQueue={() => setMobilePane('list')}
              onGenerateAssist={() => void handleGenerateAssist()}
              onOpenTicketModal={handleOpenTicketModal}
              onAction={(action) => void handleAction(action)}
              onToggleInspector={() => setInspectorOpen((v) => !v)}
              onRefreshBoth={async () => {
                await Promise.all([refreshList(), refreshDetail(activeId)])
              }}
              onRefreshDetail={() => refreshDetail(activeId)}
              onNotice={setTicketNotice}
            />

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
                      const opAtts = Array.isArray(m.metadata?.attachments)
                        ? (m.metadata.attachments as UploadedAttachment[])
                        : []
                      return (
                        <div key={m.id} className="space-y-4">
                          {dayDividerEl}
                          <div className="group/msg flex items-start justify-end gap-2.5">
                            <div className="max-w-[78%] text-right">
                              <div className="mb-1 text-[11px] text-[var(--muted-foreground)]">
                                {profile?.name || '人工坐席'}
                              </div>
                              <div className="inline-block rounded-2xl rounded-tr-sm border border-[var(--primary)]/20 bg-[var(--primary)]/10 px-4 py-2.5 text-left text-[14px] leading-relaxed text-[var(--foreground)]">
                                {opAtts.length > 0 && (
                                  <div className={cn('flex flex-wrap gap-1.5', m.content.trim() !== '' && 'mb-2')}>
                                    {opAtts.map((att) => (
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
                                )}
                                {m.content.trim() !== '' && <MarkdownBody content={m.content} />}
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
                            <WorkLogRow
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

            <WorkbenchComposer
              token={token}
              composer={composer}
              onChangeComposer={setComposer}
              visibility={visibility}
              onChangeVisibility={setVisibility}
              pendingImages={pendingImages}
              onAddImages={addPendingImages}
              onRemoveImage={removePendingImage}
              onPreviewImage={setLightboxUrl}
              onNotice={setTicketNotice}
              busy={busy}
              onReply={() => void handleReply()}
            />
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center text-sm text-[var(--muted-foreground)]">
            {t('wb.selectPrompt')}
          </div>
        )}
      </section>

      {/* Col 3: Dockable Right Details Drawer (flat hairline sections) */}
      <WorkbenchDetailsDrawer
        token={token}
        activeId={activeId}
        inspectorOpen={inspectorOpen}
        onClose={() => setInspectorOpen(false)}
        rightTab={rightTab}
        onChangeRightTab={setRightTab}
        ticketNotice={ticketNotice}
        assist={assist}
        assistLoading={assistLoading}
        onGenerateAssist={() => void handleGenerateAssist()}
        onInsertReply={(reply) => {
          setVisibility('public')
          setComposer(reply)
        }}
        onSendReplyNow={async (reply) => {
          if (!activeId) return
          setBusy(true)
          try {
            await deskApi.reply(token, activeId, reply, 'public')
            await refreshDetail(activeId)
          } finally {
            setBusy(false)
          }
        }}
        busy={busy}
        crm={crm}
        insights={insights}
        memories={memories}
        pendingMemories={pendingMemories}
        visitorMemoryEnabled={visitorMemoryEnabled}
        onToggleVisitorMemoryEnabled={async (checked) => {
          if (!activeId) return
          setVisitorMemoryEnabled(checked)
          await deskApi.setVisitorMemoryEnabled(token, activeId, checked)
          await refreshDetail(activeId)
        }}
        handoffPkg={handoffPkg}
        toolTrace={toolTrace}
        onRefreshDetail={refreshDetail}
      />

      {/* 1-Click Create Ticket Modal */}
      <CreateTicketModal
        open={ticketModalOpen}
        onClose={() => setTicketModalOpen(false)}
        busy={busy}
        title={ticketTitle}
        onChangeTitle={setTicketTitle}
        category={ticketCategory}
        onChangeCategory={setTicketCategory}
        priority={ticketPriority}
        onChangePriority={setTicketPriority}
        description={ticketDesc}
        onChangeDescription={setTicketDesc}
        onSubmit={() => void handleCreateTicket()}
      />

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
