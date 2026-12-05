import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router-dom'
import { deskApi } from '@/lib/api'
import { replyDeskWithAttachments, uploadDeskAttachment } from '@/lib/attachmentsApi'
import { revokePendingLocalImages } from '@/lib/imageFiles'
import { usePendingLocalImages } from '@/hooks/usePendingLocalImages'
import { useI18n } from '@/i18n'
import { useDeskPreferences } from '@/lib/prefs'
import {
  type AssistWithSummary,
  type StructuredSessionSummary,
  buildSessionSummaryDraft,
  formatSessionSummaryNote,
  inferTicketCategoryFromIntent,
} from '@/lib/sessionSummary'
import type {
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
import { FloatingToast, ModalDialog, cn } from '@vera/ui'
import { type CitationMeta } from '@/components/ConversationTimeline'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { buildTimelineTurns } from '@/components/TimelineMinimap'
import { CreateTicketModal } from '@/components/workbench/CreateTicketModal'
import { ResolveSummaryModal } from '@/components/workbench/ResolveSummaryModal'
import { WorkbenchComposer } from '@/components/workbench/WorkbenchComposer'
import { WorkbenchDetailsDrawer } from '@/components/workbench/WorkbenchDetailsDrawer'
import { WorkbenchHeader } from '@/components/workbench/WorkbenchHeader'
import { WorkbenchQueueSidebar } from '@/components/workbench/WorkbenchQueueSidebar'
import { WorkbenchTimeline } from '@/components/workbench/WorkbenchTimeline'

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
  const [assist, setAssist] = useState<AssistWithSummary | null>(null)
  const [assistLoading, setAssistLoading] = useState(false)
  const [ticketModalOpen, setTicketModalOpen] = useState(false)
  const [ticketTitle, setTicketTitle] = useState('')
  const [ticketDesc, setTicketDesc] = useState('')
  const [ticketCategory, setTicketCategory] = useState('refund')
  const [ticketPriority, setTicketPriority] = useState('normal')
  const [ticketNotice, setTicketNotice] = useState<string | null>(null)
  const [resolveModalOpen, setResolveModalOpen] = useState(false)
  const [resolveSummary, setResolveSummary] = useState<StructuredSessionSummary>({
    background: '',
    customer_issue: '',
    progress: '',
    resolution: '',
  })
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

  const currentSummaryDraft = (assistOverride?: AssistWithSummary | null) =>
    buildSessionSummaryDraft({
      locale,
      assist: assistOverride ?? assist,
      crm,
      insights,
      handoffPkg,
      toolTrace,
      messages,
    })

  const handleOpenTicketModal = () => {
    setTicketTitle(handoffPkg?.intent ? handoffPkg.intent.slice(0, 60) : `会话 #${activeId.slice(0, 8)} 售后跟进`)
    setTicketCategory(inferTicketCategoryFromIntent(insights?.insight?.intent))
    setTicketDesc(formatSessionSummaryNote(currentSummaryDraft(), locale))
    setTicketNotice(null)
    setTicketModalOpen(true)
  }

  const handleOpenResolveModal = () => {
    setResolveSummary(currentSummaryDraft())
    setResolveModalOpen(true)
  }

  const handleAutoFillSummary = async (target: 'ticket' | 'resolve') => {
    if (!token || !activeId || assistLoading) return
    setAssistLoading(true)
    try {
      const res = (await deskApi.generateCopilotAssist(token, activeId)) as AssistWithSummary
      setAssist(res)
      const draft = currentSummaryDraft(res)
      if (target === 'ticket') setTicketDesc(formatSessionSummaryNote(draft, locale))
      else setResolveSummary(draft)
    } finally {
      setAssistLoading(false)
    }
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
    if (action === 'resolve') {
      handleOpenResolveModal()
      return
    }
    setBusy(true)
    try {
      if (action === 'claim') await deskApi.claim(token, activeId)
      if (action === 'return') await deskApi.returnToAI(token, activeId)
      await Promise.all([refreshList(), refreshDetail(activeId)])
    } finally {
      setBusy(false)
    }
  }

  const handleConfirmResolve = async () => {
    if (!activeId || busy) return
    setBusy(true)
    try {
      await deskApi.resolve(token, activeId, formatSessionSummaryNote(resolveSummary, locale))
      setResolveModalOpen(false)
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

            <WorkbenchTimeline
              timelineRef={timelineRef}
              messages={messages}
              activeVisitorName={activeVisitorName}
              profile={profile}
              showMinimap={showMinimap}
              timelineTurns={timelineTurns}
              activeTurnId={activeTurnId}
              highlightedTurnId={highlightedTurnId}
              showScrollBottom={showScrollBottom}
              onJumpToTurn={handleJumpToTurn}
              onUpdateActiveTurnFromScroll={updateActiveTurnFromScroll}
              onShowScrollBottomChange={setShowScrollBottom}
              onScrollToBottom={() => scrollToBottom('smooth')}
              onOpenLightbox={setLightboxUrl}
              onSelectCitation={setActiveCitation}
            />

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
        onSelectCitation={(c) => setActiveCitation(c)}
        onPrefillTicketFromSummary={handleOpenTicketModal}
        onOpenResolveWithSummary={handleOpenResolveModal}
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
        assistLoading={assistLoading}
        title={ticketTitle}
        onChangeTitle={setTicketTitle}
        category={ticketCategory}
        onChangeCategory={setTicketCategory}
        priority={ticketPriority}
        onChangePriority={setTicketPriority}
        description={ticketDesc}
        onChangeDescription={setTicketDesc}
        onAutoFillSummary={() => void handleAutoFillSummary('ticket')}
        onSubmit={() => void handleCreateTicket()}
      />

      <ResolveSummaryModal
        open={resolveModalOpen}
        busy={busy}
        assistLoading={assistLoading}
        summary={resolveSummary}
        onChangeSummary={setResolveSummary}
        onRefreshAI={() => void handleAutoFillSummary('resolve')}
        onClose={() => setResolveModalOpen(false)}
        onConfirm={() => void handleConfirmResolve()}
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
