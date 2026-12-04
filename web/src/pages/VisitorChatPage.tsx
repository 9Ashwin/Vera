import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowRight,
  Camera,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Eraser,
  Headphones,
  History,
  Menu,
  MessageSquare,
  MessageSquarePlus,
  Package,
  Send,
  Square,
  Star,
  Store,
  ThumbsDown,
  ThumbsUp,
  X,
  XCircle,
} from 'lucide-react'
import { visitorApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { getDeskPortalUrl } from '@/lib/portal'
import type {
  AGUIEvent,
  ApprovalRecord,
  ChatMessage,
  Citation,
  Conversation,
  DemoBuyer,
  OrderCard,
  Principal,
  ProactivePromptsResponse,
  PublicWidgetConfig,
  RichCard,
  ToolStep,
  UploadedAttachment,
  VisitorQueueStatus,
} from '@/lib/types'
import {
  CitationPills,
  ExecutionTraceBlock,
  MarkdownBody,
} from '@/components/MarkdownMessage'
import { OrderCard as OrderCardView } from '@/components/OrderCard'
import { StructuredCard } from '@/components/StructuredCard'
import { UserAvatar } from '@/components/Avatar'
import { cn, formatTime } from '@/components/ui'

const PRECISION_COBALT = '#2563EB'

export function VisitorChatPage({ embedMode = false }: { embedMode?: boolean }) {
  const { locale, setLocale, t } = useI18n()
  const [viewMode, setViewMode] = useState<'chat' | 'storefront'>('chat')
  const [widgetOpen, setWidgetOpen] = useState(true)
  const embedIframeRef = useRef<HTMLIFrameElement>(null)

  const [buyers, setBuyers] = useState<DemoBuyer[]>([])
  const [selectedBuyerExt, setSelectedBuyerExt] = useState('')
  const [widgetCfg, setWidgetCfg] = useState<PublicWidgetConfig | null>(null)

  const [token, setToken] = useState('')
  const [visitor, setVisitor] = useState<Principal | null>(null)
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [activeConv, setActiveConv] = useState<Conversation | null>(null)
  const [liveOperatorName, setLiveOperatorName] = useState<string>('')
  const [queueStatus, setQueueStatus] = useState<VisitorQueueStatus | null>(null)
  const [leavingMsg, setLeavingMsg] = useState(false)
  const [clearingContext, setClearingContext] = useState(false)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [approvals, setApprovals] = useState<ApprovalRecord[]>([])
  const [proactive, setProactive] = useState<ProactivePromptsResponse | null>(null)

  const [input, setInput] = useState('')
  const [sending, setSending] = useState(false)
  const [uploadingImg, setUploadingImg] = useState(false)
  const [pendingImages, setPendingImages] = useState<UploadedAttachment[]>([])
  const [streamingText, setStreamingText] = useState('')
  const [streamingReasoning, setStreamingReasoning] = useState('')
  const [liveSteps, setLiveSteps] = useState<ToolStep[]>([])
  const [liveCitations, setLiveCitations] = useState<Citation[]>([])
  const [liveCards, setLiveCards] = useState<RichCard[]>([])
  const [notice, setNotice] = useState<string | null>(null)

  // Drawers & Modals
  const [historyOpen, setHistoryOpen] = useState(false)
  const [orderPickerOpen, setOrderPickerOpen] = useState(false)
  const [orderTab, setOrderTab] = useState('all')
  const [orderList, setOrderList] = useState<OrderCard[]>([])
  const [serverOrderTabs, setServerOrderTabs] = useState<Array<{ id: string; label: string }> | null>(null)
  const [activeCitation, setActiveCitation] = useState<Citation | null>(null)
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)

  // CSAT modal
  const [csatOpen, setCsatOpen] = useState(false)
  const [csatScore, setCsatScore] = useState(5)
  const [csatTags, setCsatTags] = useState<string[]>([])
  const [csatComment, setCsatComment] = useState('')
  const [csatSubmitted, setCsatSubmitted] = useState(false)

  // Message feedback & copy
  const [feedbackMap, setFeedbackMap] = useState<Record<string, 'up' | 'down'>>({})
  const [downModalMsgId, setDownModalMsgId] = useState<string | null>(null)
  const [downReason, setDownReason] = useState('')
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const feedRef = useRef<HTMLDivElement>(null)
  const imgInputRef = useRef<HTMLInputElement>(null)
  const streamAbortRef = useRef<AbortController | null>(null)

  const [workspaceSlug, setWorkspaceSlug] = useState(() =>
    typeof window !== 'undefined'
      ? new URLSearchParams(window.location.search).get('workspace') || 'default'
      : 'default',
  )

  const defaultOrderTabs = useMemo(
    () => [
      { id: 'all', label: t('visitor.orderTabAll') },
      { id: 'refundable', label: t('visitor.orderTabRefundable') },
      { id: 'in_transit', label: t('visitor.orderTabInTransit') },
    ],
    [t],
  )
  const orderTabs = serverOrderTabs ?? defaultOrderTabs

  const csatTagOptions = useMemo(
    () => [
      t('visitor.csatTag1'),
      t('visitor.csatTag2'),
      t('visitor.csatTag3'),
      t('visitor.csatTag4'),
      t('visitor.csatTag5'),
    ],
    [t],
  )

  const downReasonOptions = useMemo(
    () => [
      t('visitor.downReason1'),
      t('visitor.downReason2'),
      t('visitor.downReason3'),
      t('visitor.downReason4'),
    ],
    [t],
  )

  const storefrontProducts = useMemo(
    () => [
      {
        order_id: 'ORD-10086',
        item_name: t('visitor.storefrontProd1Name'),
        amount_cny: 199,
        meta: t('visitor.storefrontProd1Meta'),
        desc: t('visitor.storefrontProd1Desc'),
        status: 'delivered',
      },
      {
        order_id: 'ORD-10087',
        item_name: t('visitor.storefrontProd2Name'),
        amount_cny: 1299,
        meta: t('visitor.storefrontProd2Meta'),
        desc: t('visitor.storefrontProd2Desc'),
        status: 'delivered',
      },
    ],
    [t],
  )

  useEffect(() => {
    if (workspaceSlug === 'global-flagship') {
      setLocale('en')
    }
  }, [workspaceSlug, setLocale])

  const scrollToBottom = () => {
    requestAnimationFrame(() => {
      feedRef.current?.scrollTo({ top: feedRef.current.scrollHeight, behavior: 'smooth' })
    })
  }

  const loadConversation = useCallback(async (tok: string, convId: string, silent = false) => {
    const [detail, apps] = await Promise.all([
      visitorApi.getMessages(tok, convId),
      visitorApi.listApprovals(tok, convId),
    ])
    setActiveConv(detail.conversation)
    const nextMsgs = detail.messages ?? []
    setMessages((prev) => {
      if (!silent || nextMsgs.length !== prev.length) {
        scrollToBottom()
      }
      return nextMsgs
    })
    setApprovals(apps)
    if (detail.conversation.status === 'human_handling') {
      const opMsg = [...nextMsgs]
        .reverse()
        .find(
          (m) =>
            (m.role === 'operator' || (m.role === 'system' && m.metadata?.event === 'operator_claimed')) &&
            typeof m.metadata?.operator_name === 'string' &&
            m.metadata.operator_name.trim() !== '',
        )
      if (opMsg && typeof opMsg.metadata?.operator_name === 'string') {
        setLiveOperatorName(opMsg.metadata.operator_name)
      }
    } else {
      setLiveOperatorName('')
    }
    if (detail.conversation.status === 'human_handling' && !detail.conversation.assigned_operator_id) {
      visitorApi
        .getQueueStatus(tok, convId)
        .then(setQueueStatus)
        .catch(() => {})
    } else {
      setQueueStatus(null)
    }
  }, [])

  const handleLeaveOfflineMessage = async () => {
    if (!token || !activeConv || leavingMsg) return
    setLeavingMsg(true)
    try {
      await visitorApi.createOfflineLeaveMessage(token, activeConv.id)
      setNotice(t('visitor.offlineMessageSuccess'))
      await loadConversation(token, activeConv.id, true)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.offlineMessageFailed'))
    } finally {
      setLeavingMsg(false)
    }
  }

  const handleClearContext = async () => {
    if (!token || !activeConv || clearingContext) return
    setClearingContext(true)
    setNotice(null)
    try {
      await visitorApi.clearContext(token, activeConv.id)
      setNotice(t('visitor.clearContextSuccess'))
      await loadConversation(token, activeConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.clearContextFailed'))
    } finally {
      setClearingContext(false)
    }
  }

  const switchBuyer = useCallback(
    async (externalId: string, displayName: string) => {
      setSelectedBuyerExt(externalId)
      const issued = await visitorApi.issueToken(externalId, displayName, workspaceSlug)
      setToken(issued.token)
      setVisitor(issued.visitor)
      setPendingImages([])
      setCsatSubmitted(false)
      const [convs, pro] = await Promise.all([
        visitorApi.listConversations(issued.token),
        visitorApi.getProactivePrompts(issued.token).catch(() => null),
      ])
      setProactive(pro)
      if (convs.length > 0) {
        setConversations(convs)
        await loadConversation(issued.token, convs[0].id)
      } else {
        const created = await visitorApi.createConversation(
          issued.token,
          embedMode ? 'web_widget' : 'web',
        )
        setConversations([created])
        await loadConversation(issued.token, created.id)
      }
    },
    [embedMode, loadConversation, workspaceSlug],
  )

  useEffect(() => {
    let active = true
    ;(async () => {
      const [cfg, demoList] = await Promise.all([
        visitorApi.getWidgetConfig(workspaceSlug).catch(() => null),
        visitorApi.listDemoBuyers(workspaceSlug).catch(() => []),
      ])
      if (!active) return
      if (cfg) setWidgetCfg(cfg)
      setBuyers(demoList)
      const first = demoList[0]
      await switchBuyer(first?.external_id ?? 'buyer-vip-001', first?.display_name ?? t('visitor.defaultBuyerName'))
    })()
    return () => {
      active = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [switchBuyer, workspaceSlug])

  // Subscribe to real-time operator claims, replies, approval decisions & resolution
  useEffect(() => {
    if (!token || !activeConv?.id) return
    const convId = activeConv.id
    const es = new EventSource(
      `/api/v1/visitor/conversations/${convId}/events?token=${encodeURIComponent(token)}`,
    )
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data) as {
          type?: string
          payload?: {
            status?: string
            operator_id?: string
            operator_name?: string
          }
        }
        if (!parsed.type || parsed.type === 'CONNECTED') return
        if (parsed.type === 'STATUS_CHANGED' && parsed.payload) {
          const { status, operator_id, operator_name } = parsed.payload
          if (operator_name) setLiveOperatorName(operator_name)
          if (status) {
            setActiveConv((prev) =>
              prev
                ? {
                    ...prev,
                    status: status as Conversation['status'],
                    assigned_operator_id:
                      status === 'human_handling'
                        ? (operator_id ?? prev.assigned_operator_id)
                        : undefined,
                  }
                : prev,
            )
          }
        }
        if (parsed.type === 'CONVERSATION_RESOLVED') {
          setCsatOpen(true)
        }
        void loadConversation(token, convId, true)
      } catch {
        // ignore keepalive comments
      }
    }
    return () => es.close()
  }, [token, activeConv?.id, loadConversation])

  // Lightweight fallback sync while waiting in human queue or pending approval
  useEffect(() => {
    if (!token || !activeConv?.id) return
    const needsLivePoll =
      activeConv.status === 'human_handling' ||
      activeConv.status === 'awaiting_approval' ||
      approvals.some((a) => a.status === 'pending')
    if (!needsLivePoll) return
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void loadConversation(token, activeConv.id, true)
      }
    }, 3500)
    return () => window.clearInterval(timer)
  }, [token, activeConv?.id, activeConv?.status, approvals, loadConversation])

  const handleNewConversation = async () => {
    if (!token) return
    const created = await visitorApi.createConversation(token, embedMode ? 'web_widget' : 'web')
    setConversations((prev) => [created, ...prev])
    setActiveConv(created)
    setMessages([])
    setApprovals([])
    setPendingImages([])
    setCsatSubmitted(false)
    setHistoryOpen(false)
  }

  const handleImagePick = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file || !token) return
    setUploadingImg(true)
    setNotice(null)
    try {
      const uploaded = await visitorApi.uploadAttachment(token, file, activeConv?.id)
      setPendingImages((prev) => [...prev, uploaded])
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.uploadFailedNotice'))
    } finally {
      setUploadingImg(false)
      e.target.value = ''
    }
  }

  const handleSend = useCallback(
    async (textOverride?: string, cardOverride?: OrderCard) => {
      const text = (textOverride ?? input).trim()
      const atts = pendingImages
      if ((!text && !cardOverride && atts.length === 0) || !token || !activeConv) return

      if (streamAbortRef.current) {
        streamAbortRef.current.abort()
      }

      const content =
        text ||
        (cardOverride
          ? t('visitor.defaultCardPrompt', {
              orderId: cardOverride.order_id,
              itemName: cardOverride.item_name,
            })
          : t('visitor.defaultAttachmentPrompt', { count: atts.length }))

      setInput('')
      setPendingImages([])
      setSending(true)
      setNotice(null)
      setStreamingText('')
      setStreamingReasoning('')
      setLiveSteps([])
      setLiveCitations([])
      setLiveCards([])

      const optimisticMsg: ChatMessage = {
        id: `temp-${Date.now()}`,
        conversation_id: activeConv.id,
        role: 'visitor',
        sender_id: visitor?.subject_id ?? '',
        content,
        metadata: {
          ...(cardOverride ? { card: cardOverride } : {}),
          ...(atts.length > 0 ? { attachments: atts } : {}),
        },
        created_at: new Date().toISOString(),
      }
      setMessages((prev) => [...prev, optimisticMsg])
      scrollToBottom()

      const ac = new AbortController()
      streamAbortRef.current = ac

      try {
        await visitorApi.streamMessage(
          token,
          activeConv.id,
          content,
          (evt: AGUIEvent) => {
            if (streamAbortRef.current !== ac) return
            if (evt.type === 'TEXT_MESSAGE_CONTENT') {
              setStreamingText((prev) => prev + evt.delta)
              scrollToBottom()
            } else if (evt.type === 'TOOL_CALL_START') {
              const target =
                evt.value && typeof evt.value.target === 'string' ? evt.value.target : undefined
              setLiveSteps((prev) => [
                ...prev,
                {
                  call_id: evt.toolCallId ?? String(prev.length),
                  name: evt.toolCallName,
                  target,
                  internal: evt.toolCallName === 'load_skill',
                  status: 'running',
                },
              ])
            } else if (evt.type === 'TOOL_CALL_END') {
              const summary =
                evt.value && typeof evt.value.summary === 'string' ? evt.value.summary : undefined
              setLiveSteps((prev) =>
                prev.map((s) =>
                  s.call_id === evt.toolCallId || s.status === 'running'
                    ? { ...s, status: 'done', ...(summary ? { summary } : {}) }
                    : s,
                ),
              )
            } else if (evt.type === 'CUSTOM') {
              if (evt.name === 'REASONING_DELTA' && evt.delta) {
                setStreamingReasoning((prev) => prev + evt.delta)
              } else if (evt.name === 'CITATIONS' && Array.isArray(evt.value?.citations)) {
                setLiveCitations(evt.value.citations as Citation[])
              } else if ((evt.name === 'RICH_CARD' || evt.name === 'ORDER_CARD') && evt.value) {
                setLiveCards((prev) => [...prev, evt.value as unknown as RichCard])
              } else if (evt.name === 'HANDOFF_CREATED') {
                setActiveConv((prev) =>
                  prev ? { ...prev, status: 'human_handling', assigned_operator_id: undefined } : prev,
                )
                if (embedMode) {
                  window.parent?.postMessage({ source: 'vera-embed', event: 'handoff', payload: evt.value }, '*')
                }
              } else if (evt.name === 'ROUTED_TO_OPERATOR') {
                setNotice(t('visitor.routedToOperatorNotice'))
              } else if (evt.name === 'RUN_CANCELED') {
                if (evt.value?.reason !== 'superseded_by_new_message') {
                  setNotice(t('visitor.stoppedNotice'))
                }
              }
            } else if (evt.type === 'RUN_ERROR') {
              setNotice(evt.message)
            }
          },
          cardOverride,
          atts,
          ac.signal,
        )
      } catch (err: unknown) {
        if (streamAbortRef.current !== ac) return
        if (err instanceof DOMException && err.name === 'AbortError') {
          setNotice(t('visitor.stoppedNotice'))
        } else {
          setNotice(err instanceof Error ? err.message : t('visitor.sendFailedNotice'))
        }
      } finally {
        if (streamAbortRef.current === ac) {
          streamAbortRef.current = null
          setSending(false)
          setStreamingText('')
          setStreamingReasoning('')
          setLiveSteps([])
          setLiveCitations([])
          setLiveCards([])
          await loadConversation(token, activeConv.id)
        }
      }
    },
    [activeConv, embedMode, input, loadConversation, pendingImages, t, token, visitor?.subject_id],
  )

  const handleStopGenerating = useCallback(async () => {
    if (!token || !activeConv) return
    streamAbortRef.current?.abort()
    try {
      await visitorApi.cancelRun(token, activeConv.id, 'visitor_stopped')
    } catch {
      // Best-effort server-side cancel alongside client stream abort.
    }
  }, [activeConv, token])

  const handleDirectHandoff = useCallback(async () => {
    if (!token || !activeConv) return
    streamAbortRef.current?.abort()
    try {
      await visitorApi.requestHumanHandoff(token, activeConv.id, t('visitor.requestHumanReason'))
      setActiveConv((prev) =>
        prev ? { ...prev, status: 'human_handling', assigned_operator_id: undefined } : prev,
      )
      setNotice(null)
      if (embedMode) {
        window.parent?.postMessage(
          { source: 'vera-embed', event: 'handoff', payload: { conversation_id: activeConv.id } },
          '*',
        )
      }
      await loadConversation(token, activeConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
    }
  }, [activeConv, embedMode, loadConversation, t, token])

  // Listen for Embed SDK postMessage commands from parent host page
  useEffect(() => {
    if (!embedMode) return
    const onMsg = (ev: MessageEvent) => {
      const data = ev.data as {
        target?: string
        action?: string
        payload?:
          | OrderCard
          | { event_type?: string; title?: string; page_url?: string; metadata?: Record<string, unknown> }
      }
      if (!data || data.target !== 'vera-embed') return
      if (data.action === 'sendProductCard' && data.payload && 'order_id' in data.payload) {
        void handleSend(
          t('visitor.productCardPrompt', {
            itemName: data.payload.item_name,
            orderId: data.payload.order_id,
            amount: data.payload.amount_cny,
          }),
          data.payload,
        )
      } else if (data.action === 'requestHuman') {
        void handleDirectHandoff()
      } else if (data.action === 'trackEvent' && data.payload && token) {
        const evt = data.payload as {
          event_type?: string
          title?: string
          page_url?: string
          metadata?: Record<string, unknown>
        }
        void visitorApi.trackActivity(token, evt).catch(() => {})
      }
    }
    window.addEventListener('message', onMsg)
    return () => window.removeEventListener('message', onMsg)
  }, [embedMode, handleDirectHandoff, handleSend, t, token])

  const openOrderPicker = async (tab = 'all') => {
    if (!token) return
    setOrderTab(tab)
    setOrderPickerOpen(true)
    const res = await visitorApi.listOrders(token, tab)
    setOrderList(res.orders ?? [])
    if (res.tabs?.length) setServerOrderTabs(res.tabs)
  }

  const handleConfirmApproval = async (approvalId: string, approve: boolean) => {
    if (!token || !activeConv) return
    try {
      await visitorApi.decideConfirmation(token, approvalId, approve)
      setNotice(approve ? t('visitor.approvalConfirmedNotice') : t('visitor.approvalCanceledNotice'))
      await loadConversation(token, activeConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.approvalActionFailed'))
    }
  }

  const handleSubmitCSAT = async () => {
    if (!token || !activeConv) return
    const commentText = [csatTags.join(', '), csatComment.trim()].filter(Boolean).join('; ')
    await visitorApi.submitCSAT(token, activeConv.id, csatScore, commentText)
    setCsatSubmitted(true)
    setCsatOpen(false)
    setNotice(t('visitor.csatThanksNotice'))
    if (embedMode) {
      window.parent?.postMessage(
        { source: 'vera-embed', event: 'satisfaction', payload: { score: csatScore, comment: commentText } },
        '*',
      )
    }
  }

  const handleThumb = async (msgId: string, rating: 'up' | 'down') => {
    if (!token || !activeConv) return
    if (rating === 'down') {
      setDownModalMsgId(msgId)
      setDownReason('')
      return
    }
    await visitorApi.submitMessageFeedback(token, activeConv.id, msgId, 'up')
    setFeedbackMap((prev) => ({ ...prev, [msgId]: 'up' }))
  }

  const submitDownFeedback = async () => {
    if (!token || !activeConv || !downModalMsgId) return
    await visitorApi.submitMessageFeedback(token, activeConv.id, downModalMsgId, 'down', downReason)
    setFeedbackMap((prev) => ({ ...prev, [downModalMsgId]: 'down' }))
    setDownModalMsgId(null)
    setNotice(t('visitor.feedbackReceivedNotice'))
  }

  const handleCopy = async (id: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedId(id)
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1500)
    } catch {
      // ignore
    }
  }

  const brandName = widgetCfg?.brand_name || t('visitor.defaultBrandName')
  const brandAccent = widgetCfg?.primary_color || PRECISION_COBALT
  const visibleApprovals = approvals.slice(-3)

  const statusText = useMemo(() => {
    if (activeConv?.status === 'human_handling') {
      if (activeConv.assigned_operator_id) {
        return t('visitor.statusOperatorConnected', {
          name: liveOperatorName ? ` · ${liveOperatorName}` : '',
        })
      }
      return t('visitor.statusConnecting')
    }
    if (activeConv?.status === 'awaiting_approval') {
      return t('visitor.statusUnderReview')
    }
    if (activeConv?.status === 'resolved') {
      return t('visitor.statusResolved')
    }
    return t('visitor.onlineService')
  }, [activeConv?.assigned_operator_id, activeConv?.status, liveOperatorName, t])

  const statusDotClass =
    activeConv?.status === 'human_handling' && !activeConv.assigned_operator_id
      ? 'bg-amber-500'
      : activeConv?.status === 'awaiting_approval'
        ? 'bg-amber-500'
        : activeConv?.status === 'resolved'
          ? 'bg-slate-400'
          : activeConv?.status === 'human_handling'
            ? 'bg-[#2563EB]'
            : 'bg-emerald-500'

  const starterPrompts = (() => {
    if (locale === 'en') {
      const list = widgetCfg?.quick_prompts?.length
        ? widgetCfg.quick_prompts
        : [t('visitor.quickPrompt1'), t('visitor.quickPrompt2'), t('visitor.quickPrompt3')]
      return list.map((q) => ({ label: q, prompt: q }))
    }
    if (proactive?.prompts?.length) {
      return proactive.prompts.slice(0, 4).map((p) => ({ label: p.label, prompt: p.prompt }))
    }
    const list = widgetCfg?.quick_prompts?.length
      ? widgetCfg.quick_prompts
      : [t('visitor.quickPrompt1'), t('visitor.quickPrompt2'), t('visitor.quickPrompt3')]
    return list.map((q) => ({ label: q, prompt: q }))
  })()

  const selectedBuyer = buyers.find((b) => b.external_id === selectedBuyerExt)

  // Shared Conversation Stage (used in both full-canvas standalone Chat mode and /embed iframe mode)
  const conversationStage = (
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-white text-[#0F172A]">
      {/* Conversation Status Header */}
      <header
        className={cn(
          'flex h-14 shrink-0 items-center justify-between gap-2 border-b border-slate-200/80 px-4 sm:px-6',
          embedMode ? 'bg-[#F8F9FB] text-[#0F172A]' : 'bg-white text-[#0F172A]',
        )}
      >
        <div className="flex min-w-0 items-center gap-2.5">
          {!embedMode && (
            <button
              type="button"
              onClick={() => setHistoryOpen(true)}
              aria-label={t('visitor.openMenuAria')}
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-slate-200/90 text-[#475569] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A] lg:hidden"
            >
              <History className="h-4 w-4" />
            </button>
          )}
          <UserAvatar
            src={widgetCfg?.bot_avatar_url || 'preset:bot-indigo'}
            name={brandName}
            size="sm"
            status="online"
          />
          <div className="min-w-0">
            <div className="truncate text-[14px] font-semibold leading-tight text-[#0F172A]">
              {!embedMode && activeConv?.status === 'human_handling' && liveOperatorName
                ? liveOperatorName
                : brandName}
            </div>
            <div className="mt-0.5 flex items-center gap-1.5 text-[12px] text-[#64748B]">
              <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', statusDotClass)} />
              <span className="truncate">{statusText}</span>
            </div>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          <button
            type="button"
            onClick={() => void openOrderPicker('all')}
            className="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[#475569] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
            title={t('visitor.sendOrder')}
          >
            <Package className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{t('visitor.sendOrder')}</span>
          </button>

          {activeConv?.status !== 'human_handling' && (
            <button
              type="button"
              onClick={() => void handleDirectHandoff()}
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200/90 bg-white px-2.5 py-1.5 text-[13px] font-medium text-[#0F172A] shadow-2xs transition-colors hover:border-slate-300 hover:bg-[#F8FAFC]"
              title={t('visitor.requestHumanTitle')}
            >
              <Headphones className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">{t('visitor.requestHuman')}</span>
            </button>
          )}

          <button
            type="button"
            disabled={clearingContext || !activeConv}
            onClick={() => void handleClearContext()}
            className="inline-flex items-center gap-1 rounded-lg p-2 text-[13px] font-medium text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A] disabled:opacity-40"
            title={t('visitor.clearContext')}
            aria-label={t('visitor.clearContext')}
          >
            <Eraser className="h-4 w-4" />
          </button>

          <button
            type="button"
            onClick={() => setCsatOpen(true)}
            className="inline-flex items-center gap-1 rounded-lg p-2 text-[13px] font-medium text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
            title={t('visitor.rateBtnTitle')}
            aria-label={t('visitor.rateBtnTitle')}
          >
            <Star className="h-4 w-4" />
          </button>

          {embedMode && (
            <button
              type="button"
              onClick={() => setHistoryOpen(true)}
              className="inline-flex items-center rounded-lg p-2 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
              title={t('visitor.historyBtnTitle')}
              aria-label={t('visitor.historyBtnTitle')}
            >
              <History className="h-4 w-4" />
            </button>
          )}
        </div>
      </header>

      {/* Live Queue / Operator Claimed Banner */}
      {activeConv?.status === 'human_handling' && (
        <div
          className={cn(
            'flex shrink-0 items-center justify-between gap-3 border-b px-4 py-2 text-[13px] sm:px-6',
            activeConv.assigned_operator_id
              ? 'border-[#BFDBFE] bg-[#EFF6FF] text-[#0F172A]'
              : 'border-amber-200 bg-amber-50 text-amber-950',
          )}
        >
          <div className="flex min-w-0 items-center gap-2">
            {activeConv.assigned_operator_id ? (
              <CheckCircle2 className="h-4 w-4 shrink-0 text-[#2563EB]" />
            ) : (
              <Clock className="h-4 w-4 shrink-0 text-amber-600" />
            )}
            <span className="truncate">
              {activeConv.assigned_operator_id
                ? t('visitor.queueConnectedBanner', {
                    name: liveOperatorName ? ` (${liveOperatorName})` : '',
                  })
                : queueStatus && queueStatus.queue_position > 0
                  ? t('visitor.queuePositionBanner', {
                      group: queueStatus.skill_group_name,
                      position: queueStatus.queue_position,
                      offline:
                        queueStatus.online_operators_count === 0 ? t('visitor.queueNoOnline') : '',
                    })
                  : t('visitor.queueWaitingDefault')}
            </span>
          </div>
          {!activeConv.assigned_operator_id && (
            <button
              type="button"
              disabled={leavingMsg}
              onClick={() => void handleLeaveOfflineMessage()}
              className="shrink-0 rounded-lg border border-amber-300 bg-white px-2.5 py-1 text-[12px] font-medium text-amber-900 transition-colors hover:bg-amber-50 disabled:opacity-50"
            >
              {leavingMsg ? t('visitor.leavingOfflineBtn') : t('visitor.leaveOfflineBtn')}
            </button>
          )}
        </div>
      )}

      {/* Resolved Banner */}
      {activeConv?.status === 'resolved' && (
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-slate-200/80 bg-[#F8FAFC] px-4 py-2 text-[13px] text-[#475569] sm:px-6">
          <span className="flex items-center gap-2">
            <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-600" />
            {t('visitor.resolvedBanner')}
          </span>
          <div className="flex shrink-0 items-center gap-3">
            {!csatSubmitted && (
              <button
                type="button"
                onClick={() => setCsatOpen(true)}
                className="font-medium text-[#2563EB] transition-colors hover:text-[#1D4ED8] hover:underline"
              >
                {t('visitor.rateSessionLink')}
              </button>
            )}
            <button
              type="button"
              onClick={() => void handleNewConversation()}
              className="rounded-lg bg-[#0F172A] px-2.5 py-1 text-[12px] font-medium text-white transition-colors hover:bg-[#1E293B]"
            >
              {t('visitor.newChat')}
            </button>
          </div>
        </div>
      )}

      {/* Ephemeral Notice Strip */}
      {notice && (
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-[#BFDBFE] bg-[#EFF6FF] px-4 py-2 text-[13px] text-[#0F172A] sm:px-6">
          <span className="truncate">{notice}</span>
          <button
            type="button"
            onClick={() => setNotice(null)}
            className="shrink-0 rounded p-0.5 text-[#475569] transition-colors hover:text-[#0F172A]"
            aria-label={t('common.close')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      )}

      {/* Centered Readable Message Feed */}
      <div ref={feedRef} className="min-h-0 flex-1 overflow-y-auto">
        <div
          className={cn(
            'mx-auto w-full py-6',
            embedMode ? 'px-4' : 'max-w-[780px] px-4 sm:px-8 sm:py-8',
          )}
        >
          <div className="space-y-5">
            {/* Clean Welcome Section (direct H2, 1-line subtitle, hairline-divided starter rows) */}
            <section className="pb-2">
              <h2 className="text-[18px] font-semibold tracking-tight text-[#0F172A]">
                {visitor?.name
                  ? t('visitor.welcomeNamed', { name: visitor.name })
                  : t('visitor.welcomeGuest')}
              </h2>
              <p className="mt-1 max-w-[65ch] text-[14px] leading-relaxed text-[#475569]">
                {widgetCfg?.welcome_message ||
                  (locale === 'zh' && proactive?.greeting) ||
                  t('visitor.welcomeSubtitle')}
              </p>

              <div className="mt-4 border-y border-slate-200/80">
                {starterPrompts.map((item) => (
                  <button
                    key={item.label}
                    type="button"
                    onClick={() => void handleSend(item.prompt)}
                    className="starter-row flex w-full items-center justify-between gap-3 px-2 py-3 text-left text-[14px] text-[#0F172A] hover:bg-[#F8FAFC] hover:text-[#2563EB]"
                  >
                    <span className="min-w-0 truncate">{item.label}</span>
                    <span className="inline-flex shrink-0 items-center gap-1 text-[13px] font-medium text-[#2563EB]">
                      {t('visitor.askPromptCta')}
                      <ArrowRight className="h-3.5 w-3.5" />
                    </span>
                  </button>
                ))}
              </div>
            </section>

            {/* Messages */}
            {messages.map((m) => {
              const isVisitor = m.role === 'visitor'
              const isSystem = m.role === 'system'
              if (isSystem) {
                if (m.metadata?.event === 'context_cleared') {
                  return (
                    <div key={m.id} className="flex items-center gap-3 py-2">
                      <div className="h-px flex-1 bg-slate-200" />
                      <span className="text-[12px] text-[#64748B]">{t('wb.contextClearedDivider')}</span>
                      <div className="h-px flex-1 bg-slate-200" />
                    </div>
                  )
                }
                return (
                  <div key={m.id} className="py-1 text-center text-[12px] text-[#64748B]">
                    {m.content}
                  </div>
                )
              }

              const meta = m.metadata ?? {}
              const msgAttachments = (meta.attachments ?? []) as UploadedAttachment[]
              const cards: RichCard[] = []
              if (meta.card) cards.push(meta.card)
              if (Array.isArray(meta.cards)) cards.push(...meta.cards)
              const citations = Array.isArray(meta.citations) ? meta.citations : []

              return (
                <div
                  key={m.id}
                  className={cn('flex flex-col', isVisitor ? 'items-end' : 'items-start')}
                >
                  <div className="mb-1 flex items-center gap-2 px-1 text-[12px] text-[#64748B]">
                    <span className="font-medium text-[#475569]">
                      {isVisitor
                        ? t('visitor.senderYou')
                        : m.role === 'operator'
                          ? t('visitor.senderOperator', {
                              name: String(meta.operator_name ?? t('visitor.senderOperatorFallback')),
                            })
                          : t('visitor.senderAi')}
                    </span>
                    <span className="tabular-nums">{formatTime(m.created_at)}</span>
                  </div>

                  <div
                    className={cn(
                      'max-w-[65ch] rounded-2xl px-4 py-3 text-[14px] leading-relaxed',
                      isVisitor
                        ? 'rounded-tr-sm text-white'
                        : m.role === 'operator'
                          ? 'rounded-tl-sm border border-[#BFDBFE] bg-[#EFF6FF]/65 text-[#0F172A]'
                          : 'rounded-tl-sm border border-slate-200/80 bg-[#F8FAFC] text-[#0F172A]',
                    )}
                    style={isVisitor ? { backgroundColor: brandAccent } : undefined}
                  >
                    {!isVisitor && (meta.reasoning || (meta.tool_steps && meta.tool_steps.length > 0)) && (
                      <ExecutionTraceBlock
                        reasoning={meta.reasoning}
                        toolSteps={meta.tool_steps ?? []}
                      />
                    )}

                    {/* Image attachments */}
                    {msgAttachments.length > 0 && (
                      <div className="mb-2.5 flex flex-wrap gap-2">
                        {msgAttachments.map((att) => (
                          <button
                            key={att.id}
                            type="button"
                            onClick={() => setLightboxUrl(att.url)}
                            className="group relative overflow-hidden rounded-xl border border-white/30"
                          >
                            <img
                              src={att.url}
                              alt={att.filename}
                              className="h-24 w-24 object-cover transition-transform duration-150 group-hover:scale-105"
                            />
                          </button>
                        ))}
                      </div>
                    )}

                    {isVisitor ? (
                      <div className="whitespace-pre-wrap">{m.content}</div>
                    ) : (
                      <MarkdownBody content={m.content} />
                    )}

                    {cards.length > 0 && (
                      <div className="mt-3 space-y-2">
                        {cards.map((c, idx) => (
                          <StructuredCard
                            key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                            card={c}
                            compact={embedMode}
                            onAction={(act) => {
                              if (act.action_uri?.startsWith('action://handoff/')) {
                                void handleDirectHandoff()
                              } else {
                                void handleSend(act.prompt)
                              }
                            }}
                          />
                        ))}
                      </div>
                    )}

                    {!isVisitor && citations.length > 0 && (
                      <CitationPills citations={citations} onSelect={(c) => setActiveCitation(c)} />
                    )}

                    {!isVisitor && !m.id.startsWith('temp-') && (
                      <div className="mt-2.5 flex items-center justify-end gap-1 border-t border-slate-200/70 pt-2 text-[#64748B]">
                        <button
                          type="button"
                          onClick={() => void handleCopy(m.id, m.content)}
                          className="rounded-md p-1.5 transition-colors hover:bg-white hover:text-[#0F172A]"
                          title={t('visitor.copyReplyTitle')}
                          aria-label={t('visitor.copyReplyTitle')}
                        >
                          {copiedId === m.id ? (
                            <Check className="h-3.5 w-3.5 text-emerald-600" />
                          ) : (
                            <Copy className="h-3.5 w-3.5" />
                          )}
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleThumb(m.id, 'up')}
                          className={cn(
                            'rounded-md p-1.5 transition-colors hover:bg-white',
                            feedbackMap[m.id] === 'up' && 'text-[#2563EB]',
                          )}
                          title={t('visitor.helpfulTitle')}
                          aria-label={t('visitor.helpfulTitle')}
                        >
                          <ThumbsUp className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          onClick={() => void handleThumb(m.id, 'down')}
                          className={cn(
                            'rounded-md p-1.5 transition-colors hover:bg-white',
                            feedbackMap[m.id] === 'down' && 'text-rose-600',
                          )}
                          title={t('visitor.notHelpfulTitle')}
                          aria-label={t('visitor.notHelpfulTitle')}
                        >
                          <ThumbsDown className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    )}
                  </div>
                </div>
              )
            })}

            {/* Live Streaming Assistant Message */}
            {sending && (
              <div className="flex flex-col items-start">
                <div className="mb-1 px-1 text-[12px] text-[#64748B]">
                  {t('visitor.replyingStatus')}
                </div>
                <div className="w-full max-w-[65ch] rounded-2xl rounded-tl-sm border border-slate-200/80 bg-[#F8FAFC] px-4 py-3 text-[14px]">
                  {(streamingReasoning || liveSteps.length > 0) && (
                    <ExecutionTraceBlock
                      reasoning={streamingReasoning}
                      toolSteps={liveSteps}
                      defaultOpen
                    />
                  )}
                  {streamingText ? (
                    <MarkdownBody content={streamingText} />
                  ) : (
                    <span className="inline-flex items-center gap-2 text-[13px] text-[#475569]">
                      <span className="h-1.5 w-1.5 rounded-full bg-[#2563EB]" />
                      {t('visitor.checkingStatus')}
                    </span>
                  )}
                  {liveCards.length > 0 && (
                    <div className="mt-3 space-y-2">
                      {liveCards.map((c, idx) => (
                        <StructuredCard
                          key={`live-${c.type ?? 'order'}-${c.order_id}-${idx}`}
                          card={c}
                          compact={embedMode}
                        />
                      ))}
                    </div>
                  )}
                  {liveCitations.length > 0 && (
                    <CitationPills citations={liveCitations} onSelect={(c) => setActiveCitation(c)} />
                  )}
                </div>
              </div>
            )}

            {/* Inline Two-Tier Confirmation / Approval Cards */}
            {visibleApprovals.map((app) => {
              const isPending = app.status === 'pending'
              const isApproved = app.status === 'approved'
              return (
                <div
                  key={app.id}
                  className={cn(
                    'max-w-[65ch] rounded-xl border p-4 text-[13px] transition-colors',
                    isPending
                      ? 'border-slate-200/90 border-l-[3px] border-l-[#2563EB] bg-white shadow-xs'
                      : isApproved
                        ? 'border-emerald-200/80 bg-emerald-50/50'
                        : 'border-slate-200/80 bg-[#F8FAFC]',
                  )}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-[#0F172A]">
                      {isPending
                        ? app.kind === 'confirmation'
                          ? t('visitor.approvalConfirmTitle')
                          : t('visitor.approvalReviewTitle')
                        : isApproved
                          ? t('visitor.approvalApprovedTitle')
                          : t('visitor.approvalRejectedTitle')}
                    </span>
                    <span
                      className={cn(
                        'inline-flex items-center gap-1.5 text-[12px] font-medium',
                        isPending
                          ? 'text-[#2563EB]'
                          : isApproved
                            ? 'text-emerald-700'
                            : 'text-rose-600',
                      )}
                    >
                      <span
                        className={cn(
                          'h-1.5 w-1.5 rounded-full',
                          isPending
                            ? 'bg-[#2563EB]'
                            : isApproved
                              ? 'bg-emerald-500'
                              : 'bg-rose-500',
                        )}
                      />
                      {isPending
                        ? app.kind === 'confirmation'
                          ? t('visitor.approvalPendingBuyer')
                          : t('visitor.approvalPendingReview')
                        : isApproved
                          ? t('visitor.approvalApproved')
                          : t('visitor.approvalRejected')}
                    </span>
                  </div>
                  <p className="mt-1.5 leading-relaxed text-[#475569]">{app.summary}</p>
                  {!isPending && app.decision_note && (
                    <p className="mt-1.5 text-[12px] text-[#64748B]">
                      {t('visitor.approvalNote', { note: app.decision_note })}
                    </p>
                  )}
                  {isPending && app.kind === 'confirmation' && (
                    <div className="mt-3.5 flex gap-2.5">
                      <button
                        type="button"
                        onClick={() => void handleConfirmApproval(app.id, true)}
                        className="inline-flex flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-[#0F172A] py-2 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B]"
                      >
                        <CheckCircle2 className="h-4 w-4" />
                        {t('visitor.approvalConfirm')}
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleConfirmApproval(app.id, false)}
                        className="inline-flex flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-slate-200 bg-white py-2 text-[13px] font-medium text-[#0F172A] shadow-2xs transition-colors hover:bg-[#F8FAFC]"
                      >
                        <XCircle className="h-4 w-4 text-[#64748B]" />
                        {t('visitor.approvalCancel')}
                      </button>
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        </div>
      </div>

      {/* Sticky Elevated Composer */}
      <div className="shrink-0 border-t border-slate-200/80 bg-white pt-3 pb-4">
        <div className={cn('mx-auto w-full', embedMode ? 'px-3' : 'max-w-[780px] px-4 sm:px-8')}>
          {pendingImages.length > 0 && (
            <div className="mb-2.5 flex gap-2 overflow-x-auto pb-1">
              {pendingImages.map((img) => (
                <div key={img.id} className="relative shrink-0">
                  <img
                    src={img.url}
                    alt={img.filename}
                    className="h-14 w-14 rounded-lg border border-slate-200 object-cover"
                  />
                  <button
                    type="button"
                    onClick={() => setPendingImages((prev) => prev.filter((x) => x.id !== img.id))}
                    className="absolute -top-1.5 -right-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-[#0F172A] text-white"
                    aria-label={t('common.delete')}
                  >
                    <X className="h-3 w-3" />
                  </button>
                </div>
              ))}
            </div>
          )}

          <input
            ref={imgInputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            onChange={(e) => void handleImagePick(e)}
            className="hidden"
          />

          <form
            onSubmit={(e) => {
              e.preventDefault()
              void handleSend()
            }}
            className="composer-shell rounded-2xl border border-slate-200/90 bg-white px-3.5 pt-2.5 pb-2 transition-colors focus-within:border-[#2563EB] focus-within:ring-2 focus-within:ring-[#2563EB]/12"
          >
            <textarea
              rows={embedMode ? 1 : 2}
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  void handleSend()
                }
              }}
              placeholder={t('visitor.inputPlaceholder')}
              className="w-full resize-none bg-transparent text-[14px] leading-relaxed text-[#0F172A] placeholder:text-[#64748B] focus:outline-none"
            />
            <div className="mt-1.5 flex items-center justify-between gap-2 border-t border-slate-100 pt-2">
              <div className="flex items-center gap-1">
                <button
                  type="button"
                  onClick={() => imgInputRef.current?.click()}
                  disabled={uploadingImg}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[#475569] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A] disabled:opacity-50"
                >
                  <Camera className="h-4 w-4 text-[#2563EB]" />
                  <span>{uploadingImg ? t('visitor.analyzingPhoto') : t('visitor.sendPhoto')}</span>
                </button>
                <button
                  type="button"
                  onClick={() => void openOrderPicker('all')}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[13px] font-medium text-[#475569] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                >
                  <Package className="h-4 w-4 text-[#2563EB]" />
                  <span>{t('visitor.sendOrder')}</span>
                </button>
              </div>

              {sending && !input.trim() && pendingImages.length === 0 ? (
                <button
                  type="button"
                  onClick={() => void handleStopGenerating()}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-xl bg-rose-600 px-3.5 text-[13px] font-medium text-white transition-colors hover:bg-rose-700"
                  title={t('visitor.stopGenerating')}
                  aria-label={t('visitor.stopGenerating')}
                >
                  <Square className="h-3.5 w-3.5 fill-current" />
                  <span className="hidden sm:inline">{t('visitor.stopGenerating')}</span>
                </button>
              ) : (
                <button
                  type="submit"
                  disabled={!input.trim() && pendingImages.length === 0}
                  className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-xl bg-[#0F172A] px-3.5 text-[13px] font-medium text-white transition-colors hover:bg-[#1E293B] disabled:opacity-35"
                  title={t('visitor.sendTitle')}
                >
                  <Send className="h-3.5 w-3.5" />
                  <span className="hidden sm:inline">{t('visitor.sendTitle')}</span>
                </button>
              )}
            </div>
          </form>
        </div>
      </div>

      {/* Modal: Order Picker */}
      {orderPickerOpen && (
        <div
          className="vera-backdrop fixed inset-0 z-40 flex items-end justify-center p-0 sm:items-center sm:p-4"
          onClick={() => setOrderPickerOpen(false)}
        >
          <div
            className="vera-glass-dialog flex max-h-[82vh] w-full max-w-lg flex-col rounded-t-2xl bg-white p-5 sm:rounded-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[#0F172A]">{t('visitor.selectOrderTitle')}</h3>
              <button
                type="button"
                onClick={() => setOrderPickerOpen(false)}
                className="rounded-lg p-1 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-3 inline-flex w-fit items-center gap-1 rounded-lg bg-[#F1F5F9] p-1">
              {orderTabs.map((tabItem) => (
                <button
                  key={tabItem.id}
                  type="button"
                  onClick={() => void openOrderPicker(tabItem.id)}
                  className={cn(
                    'rounded-md px-3 py-1 text-[13px] font-medium transition-colors',
                    orderTab === tabItem.id
                      ? 'bg-white text-[#0F172A] shadow-2xs'
                      : 'text-[#475569] hover:text-[#0F172A]',
                  )}
                >
                  {tabItem.label}
                </button>
              ))}
            </div>
            <div className="mt-3 flex-1 space-y-3 overflow-y-auto pr-0.5">
              {orderList.map((o) => (
                <div key={o.order_id} className="space-y-2">
                  <OrderCardView order={o} compact />
                  <button
                    type="button"
                    onClick={() => {
                      setOrderPickerOpen(false)
                      void handleSend(t('visitor.orderAskPrompt', { orderId: o.order_id }), o)
                    }}
                    className="w-full rounded-lg bg-[#0F172A] py-2 text-[13px] font-medium text-white transition-colors hover:bg-[#1E293B]"
                  >
                    {t('visitor.sendOrderCta')}
                  </button>
                </div>
              ))}
              {orderList.length === 0 && (
                <p className="py-8 text-center text-[13px] text-[#64748B]">
                  {t('visitor.noOrdersInCategory')}
                </p>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Modal: CSAT Rating */}
      {csatOpen && (
        <div
          className="vera-backdrop fixed inset-0 z-40 flex items-end justify-center p-0 sm:items-center sm:p-4"
          onClick={() => setCsatOpen(false)}
        >
          <div
            className="vera-glass-dialog w-full max-w-md rounded-t-2xl bg-white p-5 sm:rounded-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[#0F172A]">{t('visitor.rateTitle')}</h3>
              <button
                type="button"
                onClick={() => setCsatOpen(false)}
                className="rounded-lg p-1 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            {csatSubmitted ? (
              <p className="py-6 text-center text-[13px] font-medium text-emerald-600">
                {t('visitor.rateThanks')}
              </p>
            ) : (
              <>
                <div className="mt-4 flex justify-center gap-2">
                  {[1, 2, 3, 4, 5].map((star) => (
                    <button
                      key={star}
                      type="button"
                      onClick={() => setCsatScore(star)}
                      className="p-1 transition-transform duration-150 hover:scale-110"
                      aria-label={`${star}`}
                    >
                      <Star
                        className={cn(
                          'h-7 w-7',
                          star <= csatScore ? 'fill-amber-400 text-amber-400' : 'text-[#CBD5E1]',
                        )}
                      />
                    </button>
                  ))}
                </div>
                <div className="mt-4 flex flex-wrap justify-center gap-2">
                  {csatTagOptions.map((tag) => {
                    const active = csatTags.includes(tag)
                    return (
                      <button
                        key={tag}
                        type="button"
                        onClick={() =>
                          setCsatTags((prev) =>
                            prev.includes(tag) ? prev.filter((x) => x !== tag) : [...prev, tag],
                          )
                        }
                        className={cn(
                          'rounded-lg border px-2.5 py-1 text-[13px] transition-colors',
                          active
                            ? 'border-[#BFDBFE] bg-[#EFF6FF] font-medium text-[#1D4ED8]'
                            : 'border-slate-200 bg-white text-[#475569] hover:bg-[#F8FAFC]',
                        )}
                      >
                        {tag}
                      </button>
                    )
                  })}
                </div>
                <textarea
                  value={csatComment}
                  onChange={(e) => setCsatComment(e.target.value)}
                  rows={2}
                  placeholder={t('visitor.ratePlaceholder')}
                  className="mt-4 w-full rounded-xl border border-slate-200 p-3 text-[13px] text-[#0F172A] placeholder:text-[#64748B] focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
                <button
                  type="button"
                  onClick={() => void handleSubmitCSAT()}
                  className="mt-4 w-full rounded-xl bg-[#0F172A] py-2.5 text-[13px] font-medium text-white transition-colors hover:bg-[#1E293B]"
                >
                  {t('visitor.rateSubmit')}
                </button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Drawer / Sheet: Conversation History (Mobile & Embed Mode) */}
      {historyOpen && (
        <div
          className="vera-backdrop fixed inset-0 z-40 flex justify-start"
          onClick={() => setHistoryOpen(false)}
        >
          <div
            className="vera-drawer-left flex h-full w-[min(320px,86vw)] flex-col bg-[#F8F9FB] shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex h-14 items-center justify-between border-b border-slate-200/80 bg-white px-4">
              <span className="text-[14px] font-semibold text-[#0F172A]">{t('visitor.historyTitle')}</span>
              <button
                type="button"
                onClick={() => setHistoryOpen(false)}
                className="rounded-lg p-1.5 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                aria-label={t('visitor.closeMenuAria')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="p-3">
              <button
                type="button"
                onClick={() => void handleNewConversation()}
                className="flex w-full cursor-pointer items-center justify-center gap-2 rounded-xl bg-[#0F172A] px-3.5 py-2.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B]"
              >
                <MessageSquarePlus className="h-4 w-4" />
                {t('visitor.newChat')}
              </button>
            </div>

            <div className="flex-1 space-y-1 overflow-y-auto px-3 pb-4">
              {conversations.map((c) => {
                const isActive = activeConv?.id === c.id
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => {
                      setHistoryOpen(false)
                      void loadConversation(token, c.id)
                    }}
                    className={cn(
                      'flex w-full cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2.5 text-left text-[13px] transition-colors',
                      isActive
                        ? 'bg-white font-semibold text-[#0F172A] shadow-2xs ring-1 ring-slate-200/80'
                        : 'text-[#475569] hover:bg-white/70 hover:text-[#0F172A]',
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      {isActive && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[#2563EB]" />}
                      <span className="truncate">{t('visitor.historySession', { id: c.id.slice(0, 8) })}</span>
                    </span>
                    <span className="shrink-0 text-[12px] text-[#64748B] tabular-nums">
                      {formatTime(c.updated_at)}
                    </span>
                  </button>
                )
              })}
            </div>

            {!embedMode && (
              <div className="space-y-3 border-t border-slate-200/80 bg-white p-4">
                {buyers.length > 0 && (
                  <div>
                    <label className="mb-1 block text-[12px] font-medium text-[#64748B]">
                      {t('visitor.demoBuyer')}
                    </label>
                    <select
                      aria-label={t('visitor.demoBuyerAria')}
                      value={selectedBuyerExt}
                      onChange={(e) => {
                        const found = buyers.find((b) => b.external_id === e.target.value)
                        if (found) {
                          setHistoryOpen(false)
                          void switchBuyer(found.external_id, found.display_name)
                        }
                      }}
                      className="w-full rounded-lg border border-slate-200 bg-white px-2.5 py-2 text-[13px] text-[#0F172A] focus:border-[#2563EB] focus:outline-none"
                    >
                      {buyers.map((b) => (
                        <option key={b.external_id} value={b.external_id}>
                          {b.display_name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                <a
                  href={getDeskPortalUrl(locale, workspaceSlug)}
                  className="flex w-full items-center justify-center gap-1.5 rounded-lg bg-[#0F172A] px-3 py-2 text-[13px] font-medium text-white transition-colors hover:bg-[#1E293B]"
                >
                  <Headphones className="h-3.5 w-3.5" />
                  {t('nav.switchToDesk')}
                </a>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Modal: Policy Citation Excerpt */}
      {activeCitation && (
        <div
          className="vera-backdrop fixed inset-0 z-40 flex items-end justify-center p-0 sm:items-center sm:p-4"
          onClick={() => setActiveCitation(null)}
        >
          <div
            className="vera-glass-dialog max-h-[75vh] w-full max-w-lg overflow-hidden rounded-t-2xl bg-white p-5 sm:rounded-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h3 className="text-[15px] font-semibold text-[#0F172A]">{activeCitation.title}</h3>
                <div className="mt-0.5 text-[12px] text-[#64748B] tabular-nums">
                  {t('visitor.citationRelevance', { score: activeCitation.score.toFixed(2) })}
                </div>
              </div>
              <button
                type="button"
                onClick={() => setActiveCitation(null)}
                className="rounded-lg p-1 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-3 max-h-72 overflow-y-auto rounded-xl bg-[#F8FAFC] p-4 text-[13px]">
              <MarkdownBody content={activeCitation.excerpt || t('visitor.citationNoExcerpt')} />
            </div>
          </div>
        </div>
      )}

      {/* Modal: Downvote Feedback */}
      {downModalMsgId && (
        <div
          className="vera-backdrop fixed inset-0 z-40 flex items-end justify-center p-0 sm:items-center sm:p-4"
          onClick={() => setDownModalMsgId(null)}
        >
          <div
            className="vera-glass-dialog w-full max-w-md rounded-t-2xl bg-white p-5 sm:rounded-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[#0F172A]">{t('visitor.feedbackTitle')}</h3>
              <button
                type="button"
                onClick={() => setDownModalMsgId(null)}
                className="rounded-lg p-1 text-[#64748B] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-3 flex flex-wrap gap-2">
              {downReasonOptions.map((reason) => (
                <button
                  key={reason}
                  type="button"
                  onClick={() => setDownReason(reason)}
                  className={cn(
                    'rounded-lg border px-2.5 py-1 text-[13px] transition-colors',
                    downReason === reason
                      ? 'border-rose-300 bg-rose-50 font-medium text-rose-700'
                      : 'border-slate-200 bg-white text-[#475569] hover:bg-[#F8FAFC]',
                  )}
                >
                  {reason}
                </button>
              ))}
            </div>
            <textarea
              value={downReason}
              onChange={(e) => setDownReason(e.target.value)}
              rows={2}
              placeholder={t('visitor.feedbackPlaceholder')}
              className="mt-3 w-full rounded-xl border border-slate-200 p-3 text-[13px] text-[#0F172A] placeholder:text-[#64748B] focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
            />
            <button
              type="button"
              onClick={() => void submitDownFeedback()}
              className="mt-3 w-full rounded-xl bg-[#0F172A] py-2.5 text-[13px] font-medium text-white transition-colors hover:bg-[#1E293B]"
            >
              {t('visitor.feedbackSubmit')}
            </button>
          </div>
        </div>
      )}

      {/* Image Lightbox */}
      {lightboxUrl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4"
          onClick={() => setLightboxUrl(null)}
        >
          <img
            src={lightboxUrl}
            alt={t('visitor.previewImageAlt')}
            className="max-h-full max-w-full rounded-xl object-contain"
          />
        </div>
      )}
    </div>
  )

  // Frameless /embed mode for iframe & Desk side-by-side preview drawer
  if (embedMode) {
    return <div className="flex h-dvh w-screen overflow-hidden bg-white">{conversationStage}</div>
  }

  return (
    <div className="flex min-h-dvh w-full flex-col overflow-x-clip bg-white text-[#0F172A]">
      {/* Standalone Top Navigation Bar */}
      <header className="sticky top-0 z-30 flex h-14 shrink-0 items-center justify-between gap-3 border-b border-slate-200/80 bg-white px-3 sm:px-5">
        {/* Left: Mobile Drawer Trigger + Brand Wordmark */}
        <div className="flex min-w-0 items-center gap-2.5">
          {viewMode === 'chat' && (
            <button
              type="button"
              onClick={() => setHistoryOpen(true)}
              aria-label={t('visitor.openMenuAria')}
              className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-slate-200/90 text-[#475569] transition-colors hover:bg-[#F1F5F9] hover:text-[#0F172A] md:hidden"
            >
              <Menu className="h-4 w-4" />
            </button>
          )}
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-7 w-7 shrink-0" />
          <span className="hidden truncate text-[17px] font-bold tracking-[-0.02em] text-[#0F172A] sm:inline">
            {brandName}
          </span>
        </div>

        {/* Center: Connected Segmented Control (Chat / Storefront Widget) */}
        <div
          role="tablist"
          aria-label={t('visitor.demoSubtitle')}
          className="inline-flex shrink-0 items-center rounded-lg bg-[#F1F5F9] p-0.5"
        >
          <button
            type="button"
            role="tab"
            aria-selected={viewMode === 'chat'}
            onClick={() => setViewMode('chat')}
            className={cn(
              'inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[13px] font-medium transition-colors sm:px-3',
              viewMode === 'chat'
                ? 'bg-white text-[#0F172A] shadow-2xs ring-1 ring-slate-200/70'
                : 'text-[#475569] hover:text-[#0F172A]',
            )}
          >
            <MessageSquare className="h-3.5 w-3.5" />
            <span>{t('visitor.modeChat')}</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={viewMode === 'storefront'}
            onClick={() => setViewMode('storefront')}
            className={cn(
              'inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[13px] font-medium transition-colors sm:px-3',
              viewMode === 'storefront'
                ? 'bg-white text-[#0F172A] shadow-2xs ring-1 ring-slate-200/70'
                : 'text-[#475569] hover:text-[#0F172A]',
            )}
          >
            <Store className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{t('visitor.modeStorefront')}</span>
            <span className="sm:hidden">{t('visitor.modeStorefront').split(' ')[0]}</span>
          </button>
        </div>

        {/* Right: Store Switcher + Native Buyer Select + Operator Desk Link */}
        <div className="flex shrink-0 items-center gap-2">
          <div className="inline-flex items-center rounded-lg bg-[#F1F5F9] p-0.5">
            {[
              { slug: 'default', label: t('visitor.storeCn'), short: 'CN', nextLocale: 'zh' as const },
              {
                slug: 'global-flagship',
                label: t('visitor.storeGlobal'),
                short: 'EN',
                nextLocale: 'en' as const,
              },
            ].map((st) => (
              <button
                key={st.slug}
                type="button"
                onClick={() => {
                  setWorkspaceSlug(st.slug)
                  setLocale(st.nextLocale)
                }}
                className={cn(
                  'cursor-pointer rounded-md px-2 py-1 text-[13px] font-medium transition-colors sm:px-2.5',
                  workspaceSlug === st.slug
                    ? 'bg-white text-[#0F172A] shadow-2xs ring-1 ring-slate-200/70'
                    : 'text-[#475569] hover:text-[#0F172A]',
                )}
              >
                <span className="hidden md:inline">{st.label}</span>
                <span className="md:hidden">{st.short}</span>
              </button>
            ))}
          </div>

          {buyers.length > 0 && (
            <select
              aria-label={t('visitor.demoBuyerAria')}
              value={selectedBuyerExt}
              onChange={(e) => {
                const found = buyers.find((b) => b.external_id === e.target.value)
                if (found) void switchBuyer(found.external_id, found.display_name)
              }}
              className="hidden h-8 max-w-[160px] rounded-lg border border-slate-200/90 bg-white px-2.5 text-[13px] font-medium text-[#0F172A] transition-colors focus:border-[#2563EB] focus:outline-none md:block"
            >
              {buyers.map((b) => (
                <option key={b.external_id} value={b.external_id}>
                  {b.display_name}
                </option>
              ))}
            </select>
          )}

          <a
            href={getDeskPortalUrl(locale, workspaceSlug)}
            className="hidden h-8 items-center gap-1.5 rounded-lg bg-[#0F172A] px-3 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B] md:inline-flex"
          >
            <Headphones className="h-3.5 w-3.5" />
            <span>{t('nav.switchToDesk')}</span>
          </a>
        </div>
      </header>

      {/* Main Content */}
      {viewMode === 'chat' ? (
        <main className="flex h-[calc(100dvh-56px)] min-h-0 w-full overflow-hidden">
          {/* Desktop Left Rail */}
          <aside className="hidden w-[272px] shrink-0 flex-col border-r border-slate-200/80 bg-[#F8F9FB] lg:flex">
            <div className="p-3.5">
              <button
                type="button"
                onClick={() => void handleNewConversation()}
                className="flex w-full cursor-pointer items-center justify-center gap-2 rounded-xl bg-[#0F172A] px-3.5 py-2.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B]"
              >
                <MessageSquarePlus className="h-4 w-4" />
                {t('visitor.newChat')}
              </button>
            </div>

            <div className="px-4 pb-2 text-[12px] font-medium text-[#64748B]">
              {t('visitor.recentConversations')}
            </div>

            <div className="flex-1 space-y-0.5 overflow-y-auto px-3 pb-3">
              {conversations.map((c) => {
                const isActive = activeConv?.id === c.id
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => void loadConversation(token, c.id)}
                    className={cn(
                      'flex w-full cursor-pointer items-center justify-between gap-2 rounded-xl px-3 py-2.5 text-left text-[13px] transition-colors',
                      isActive
                        ? 'bg-white font-semibold text-[#0F172A] shadow-2xs ring-1 ring-slate-200/80'
                        : 'text-[#475569] hover:bg-slate-900/[0.04] hover:text-[#0F172A]',
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      {isActive && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[#2563EB]" />}
                      <span className="truncate">{t('visitor.historySession', { id: c.id.slice(0, 8) })}</span>
                    </span>
                    <span className="shrink-0 text-[12px] text-[#64748B] tabular-nums">
                      {formatTime(c.updated_at)}
                    </span>
                  </button>
                )
              })}
            </div>

            <div className="space-y-2.5 border-t border-slate-200/80 p-3.5">
              <button
                type="button"
                onClick={() => void openOrderPicker('all')}
                className="flex w-full cursor-pointer items-center justify-between rounded-xl border border-slate-200/90 bg-white px-3 py-2.5 text-[13px] font-medium text-[#0F172A] shadow-2xs transition-colors hover:border-[#2563EB]/40 hover:text-[#2563EB]"
              >
                <span className="inline-flex items-center gap-2">
                  <Package className="h-4 w-4 text-[#2563EB]" />
                  {t('visitor.myOrders')}
                </span>
                <ArrowRight className="h-3.5 w-3.5 text-[#64748B]" />
              </button>

              <div className="px-1 text-[12px] text-[#64748B]">
                <div className="flex items-center justify-between gap-2">
                  <span>{t('visitor.activeStore')}</span>
                  <span className="truncate font-medium text-[#0F172A]">
                    {workspaceSlug === 'global-flagship' ? t('visitor.storeGlobal') : t('visitor.storeCn')}
                  </span>
                </div>
                <div className="mt-1 flex items-center justify-between gap-2">
                  <span>{t('visitor.demoBuyer')}</span>
                  <span className="truncate font-medium text-[#0F172A]">
                    {selectedBuyer?.display_name || visitor?.name || t('visitor.defaultBuyerName')}
                  </span>
                </div>
              </div>
            </div>
          </aside>

          {/* Main Conversation Stage */}
          {conversationStage}
        </main>
      ) : (
        /* Swiss Gallery Editorial Storefront Widget Preview */
        <main className="relative flex-1 overflow-y-auto bg-[#F8FAFC]">
          {/* Airy Swiss Gallery Light Editorial Masthead (starts directly with H1) */}
          <section className="w-full border-b border-slate-200/80 bg-gradient-to-br from-[#F8FAFC] via-white to-[#EFF6FF] px-4 py-10 text-[#0F172A] sm:px-8 sm:py-14">
            <div className="mx-auto max-w-5xl">
              <h1 className="text-[28px] leading-tight font-bold tracking-[-0.03em] text-[#0F172A] sm:text-[38px]">
                {t('visitor.storefrontTitle')}
              </h1>
              <p className="mt-2.5 max-w-[60ch] text-[14px] leading-relaxed text-[#475569] sm:text-[15px]">
                {t('visitor.storefrontSubtitle')}
              </p>
            </div>
          </section>

          {/* Two-Column Flagship Product Showcase */}
          <section className="mx-auto max-w-5xl px-4 py-8 pb-28 sm:px-8 sm:py-10">
            <div className="grid gap-5 md:grid-cols-2">
              {storefrontProducts.map((prod) => (
                <article
                  key={prod.order_id}
                  className="flex flex-col justify-between rounded-2xl border border-slate-200/80 bg-white p-6 shadow-2xs"
                >
                  <div>
                    <div className="flex items-center justify-between gap-3 text-[13px] text-[#64748B]">
                      <span className="truncate">{prod.meta}</span>
                      <span className="shrink-0 font-medium text-[#475569] tabular-nums">
                        {prod.order_id}
                      </span>
                    </div>
                    <h2 className="mt-2.5 text-[18px] font-semibold tracking-tight text-[#0F172A]">
                      {prod.item_name}
                    </h2>
                    <p className="mt-2 max-w-[55ch] text-[14px] leading-relaxed text-[#475569]">
                      {prod.desc}
                    </p>
                  </div>

                  <div className="mt-6 flex items-center justify-between border-t border-slate-100 pt-4">
                    <span className="text-[20px] font-semibold text-[#0F172A] tabular-nums">
                      ¥{prod.amount_cny.toLocaleString()}
                    </span>
                    <button
                      type="button"
                      onClick={() => {
                        setWidgetOpen(true)
                        setTimeout(() => {
                          embedIframeRef.current?.contentWindow?.postMessage(
                            {
                              target: 'vera-embed',
                              action: 'sendProductCard',
                              payload: {
                                order_id: prod.order_id,
                                item_name: prod.item_name,
                                amount_cny: prod.amount_cny,
                                status: prod.status,
                              },
                            },
                            '*',
                          )
                        }, 150)
                      }}
                      className="inline-flex cursor-pointer items-center gap-1.5 rounded-xl bg-[#0F172A] px-4 py-2 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B]"
                    >
                      {t('visitor.storefrontAskCta')}
                      <ArrowRight className="h-3.5 w-3.5" />
                    </button>
                  </div>
                </article>
              ))}
            </div>
          </section>

          {/* Floating Embedded Widget Preview */}
          <div className="fixed right-4 bottom-4 z-40 flex flex-col items-end gap-3 sm:right-6 sm:bottom-6">
            {widgetOpen && (
              <div className="h-[min(580px,calc(100dvh-7.5rem))] w-[min(388px,calc(100vw-2rem))] overflow-hidden rounded-2xl border border-slate-200/90 bg-white shadow-[0_20px_50px_-12px_rgba(15,23,42,0.18)]">
                <iframe
                  ref={embedIframeRef}
                  src={`/embed?workspace=${encodeURIComponent(workspaceSlug)}&lang=${encodeURIComponent(locale)}`}
                  title={brandName}
                  className="h-full w-full border-0"
                />
              </div>
            )}
            <button
              type="button"
              onClick={() => setWidgetOpen((v) => !v)}
              className="flex h-14 w-14 cursor-pointer items-center justify-center rounded-full text-white shadow-lg transition-transform duration-150 hover:scale-105"
              style={{ backgroundColor: brandAccent }}
              title={widgetOpen ? t('visitor.widgetCloseTitle') : t('visitor.widgetOpenTitle')}
              aria-label={widgetOpen ? t('visitor.widgetCloseTitle') : t('visitor.widgetOpenTitle')}
            >
              {widgetOpen ? (
                <X className="h-6 w-6" />
              ) : (
                <img src="/icons/chat.svg" alt="Vera" className="h-7 w-7" />
              )}
            </button>
          </div>
        </main>
      )}
    </div>
  )
}
