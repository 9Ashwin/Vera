import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Camera,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Headphones,
  History,
  MessageSquarePlus,
  Package,
  Send,
  Smartphone,
  Sparkles,
  Square,
  Star,
  Store,
  ThumbsDown,
  ThumbsUp,
  X,
  XCircle,
} from 'lucide-react'
import { visitorApi } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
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

const CSAT_TAGS = ['响应及时', '解答专业', '问题已解决', '服务贴心', '仍需改进']

const STOREFRONT_PRODUCTS: Array<{
  order_id: string
  item_name: string
  amount_cny: number
  tag: string
  desc: string
  status: string
}> = [
  {
    order_id: 'ORD-10086',
    item_name: '降噪蓝牙耳机 Pro',
    amount_cny: 199,
    tag: '已签收 · 赠运费险',
    desc: '主动降噪 42dB · 支持 7 天无理由退换货（≤¥500 自助极速退款）',
    status: 'delivered',
  },
  {
    order_id: 'ORD-10087',
    item_name: '旗舰智能手表 Ultra',
    amount_cny: 1299,
    tag: '高端旗舰 · 人工专享审核',
    desc: '钛金属表壳 · 双频 GPS · 超 ¥500 售后需人工坐席复核审批',
    status: 'delivered',
  },
]

export function VisitorChatPage({ embedMode = false }: { embedMode?: boolean }) {
  const { locale, setLocale, t } = useI18n()
  const [viewMode, setViewMode] = useState<'h5' | 'storefront'>('h5')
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
  const [orderTabs, setOrderTabs] = useState<Array<{ id: string; label: string }>>([
    { id: 'all', label: '全部订单' },
    { id: 'refundable', label: '可退换' },
    { id: 'in_transit', label: '在途物流' },
  ])
  const [activeCitation, setActiveCitation] = useState<Citation | null>(null)
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)

  // CSAT modal
  const [csatOpen, setCsatOpen] = useState(false)
  const [csatScore, setCsatScore] = useState(5)
  const [csatTags, setCsatTags] = useState<string[]>(['响应及时'])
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
    // Derive operator name from latest operator/claim message if available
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
    } else if (detail.conversation.status !== 'human_handling') {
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
      setNotice('已为您转为离线留言工单，客服上线后将优先跟进。')
      await loadConversation(token, activeConv.id, true)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : '提交离线留言失败')
    } finally {
      setLeavingMsg(false)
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
      await switchBuyer(first?.external_id ?? 'buyer-vip-001', first?.display_name ?? '林晓雨')
    })()
    return () => {
      active = false
    }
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

  // Lightweight fallback sync while waiting in human queue or pending approval (resilient across iframes/proxies)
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
      setNotice(err instanceof Error ? err.message : '图片上传失败')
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

      // If an AI stream is already running, abort it cleanly so the new follow-up message
      // supersedes it both on the client and via backend RunRegistry preemption.
      if (streamAbortRef.current) {
        streamAbortRef.current.abort()
      }

      const content =
        text ||
        (cardOverride
          ? `请帮我查看订单 ${cardOverride.order_id}（${cardOverride.item_name}）`
          : `我上传了 ${atts.length} 张凭证照片，请帮我核实并处理。`)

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
                setNotice('消息已同步发送给当前接待您的人工坐席。')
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
          setNotice(err instanceof Error ? err.message : '发送失败，请重试')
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
      await visitorApi.requestHumanHandoff(token, activeConv.id, '客户点击转人工按钮')
      setActiveConv((prev) =>
        prev ? { ...prev, status: 'human_handling', assigned_operator_id: undefined } : prev,
      )
      setNotice(null)
      if (embedMode) {
        window.parent?.postMessage({ source: 'vera-embed', event: 'handoff', payload: { conversation_id: activeConv.id } }, '*')
      }
      await loadConversation(token, activeConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : '转人工失败')
    }
  }, [activeConv, embedMode, loadConversation, token])

  // Listen for Embed SDK postMessage commands from parent host page
  useEffect(() => {
    if (!embedMode) return
    const onMsg = (ev: MessageEvent) => {
      const data = ev.data as {
        target?: string
        action?: string
        payload?: OrderCard | { event_type?: string; title?: string; page_url?: string; metadata?: Record<string, unknown> }
      }
      if (!data || data.target !== 'vera-embed') return
      if (data.action === 'sendProductCard' && data.payload && 'order_id' in data.payload) {
        void handleSend(
          `我想咨询商品「${data.payload.item_name}」（订单 ${data.payload.order_id}，¥${data.payload.amount_cny}）`,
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
  }, [embedMode, handleDirectHandoff, handleSend, token])

  const openOrderPicker = async (tab = 'all') => {
    if (!token) return
    setOrderTab(tab)
    setOrderPickerOpen(true)
    const res = await visitorApi.listOrders(token, tab)
    setOrderList(res.orders ?? [])
    if (res.tabs?.length) setOrderTabs(res.tabs)
  }

  const handleConfirmApproval = async (approvalId: string, approve: boolean) => {
    if (!token || !activeConv) return
    try {
      await visitorApi.decideConfirmation(token, approvalId, approve)
      setNotice(approve ? '已确认申请，系统正在为您处理。' : '已取消该申请。')
      await loadConversation(token, activeConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : '操作失败')
    }
  }

  const handleSubmitCSAT = async () => {
    if (!token || !activeConv) return
    const commentText = [csatTags.join('、'), csatComment.trim()].filter(Boolean).join('；')
    await visitorApi.submitCSAT(token, activeConv.id, csatScore, commentText)
    setCsatSubmitted(true)
    setCsatOpen(false)
    setNotice('感谢您的评价，祝您生活愉快！')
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
    setNotice('已收到您的反馈，我们会持续优化解答质量。')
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

  const brandName = widgetCfg?.brand_name || 'Vera 旗舰店客服'
  const brandColor = widgetCfg?.primary_color || '#4F46E5'
  const visibleApprovals = approvals.slice(-3)

  // Reusable Mobile H5 Chat Core
  const mobileChatUI = (
    <div className="relative flex h-full w-full flex-col overflow-hidden bg-[#F7F8FA] text-zinc-900">
      {/* Mobile Top App Bar */}
      <header
        className="flex shrink-0 items-center justify-between px-3.5 py-3 text-white shadow-xs"
        style={{ background: `linear-gradient(135deg, ${brandColor}, #18181B)` }}
      >
        <div className="flex min-w-0 items-center gap-2.5">
          <UserAvatar
            src={widgetCfg?.bot_avatar_url || 'preset:bot-indigo'}
            name={brandName}
            size="sm"
            status="online"
          />
          <div className="min-w-0">
            <div className="truncate text-[13px] font-semibold leading-tight">{brandName}</div>
            <div className="mt-0.5 flex items-center gap-1.5 text-[10px] text-white/80">
              <span
                className={cn(
                  'h-1.5 w-1.5 rounded-full',
                  activeConv?.status === 'human_handling' && !activeConv.assigned_operator_id
                    ? 'animate-pulse bg-amber-300'
                    : activeConv?.status === 'resolved'
                      ? 'bg-zinc-300'
                      : 'bg-emerald-400',
                )}
              />
              {activeConv?.status === 'human_handling'
                ? activeConv.assigned_operator_id
                  ? locale === 'en'
                    ? `Specialist${liveOperatorName ? ` · ${liveOperatorName}` : ''} connected`
                    : `人工坐席${liveOperatorName ? ` · ${liveOperatorName}` : ''} 接待中`
                  : locale === 'en'
                    ? 'Connecting to specialist...'
                    : '人工排队接入中'
                : activeConv?.status === 'awaiting_approval'
                  ? locale === 'en'
                    ? 'Request under review'
                    : '售后申请处理中'
                  : activeConv?.status === 'resolved'
                    ? locale === 'en'
                      ? 'Conversation resolved'
                      : '本次咨询已结束'
                    : t('visitor.onlineService')}
            </div>
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1">
          {activeConv?.status !== 'human_handling' && (
            <button
              type="button"
              onClick={() => void handleDirectHandoff()}
              className="inline-flex items-center gap-1 rounded-full bg-white/15 px-2.5 py-1 text-[11px] font-medium text-white backdrop-blur-xs transition hover:bg-white/25"
              title="直接转接人工客服"
            >
              <Headphones className="h-3 w-3" />
              {t('visitor.requestHuman')}
            </button>
          )}
          <button
            type="button"
            onClick={() => setCsatOpen(true)}
            className="rounded-full bg-white/15 p-1.5 text-white transition hover:bg-white/25"
            title="服务满意度评价"
          >
            <Star className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={() => setHistoryOpen(true)}
            className="rounded-full bg-white/15 p-1.5 text-white transition hover:bg-white/25"
            title="历史咨询记录"
          >
            <History className="h-3.5 w-3.5" />
          </button>
        </div>
      </header>

      {/* Live Lifecycle Status Bar (Queue / Operator Claimed / Resolved) */}
      {activeConv?.status === 'human_handling' && (
        <div
          className={cn(
            'flex shrink-0 items-center justify-between border-b px-3.5 py-2 text-[11px]',
            activeConv.assigned_operator_id
              ? 'border-emerald-200/80 bg-emerald-50/90 text-emerald-900'
              : 'border-amber-200/80 bg-amber-50 text-amber-900',
          )}
        >
          <div className="flex min-w-0 items-center gap-1.5">
            {activeConv.assigned_operator_id ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
            ) : (
              <Clock className="h-3.5 w-3.5 shrink-0 animate-pulse text-amber-600" />
            )}
            <span className="truncate">
              {activeConv.assigned_operator_id
                ? `专属人工坐席${liveOperatorName ? `（${liveOperatorName}）` : ''}已接入，您可直接继续沟通。`
                : queueStatus && queueStatus.queue_position > 0
                  ? `${queueStatus.skill_group_name} · 排在第 ${queueStatus.queue_position} 位${
                      queueStatus.online_operators_count === 0 ? '（当前无在线坐席）' : ''
                    }`
                  : '人工排队接入中（预计 < 1 分钟），对话与订单凭证已同步。'}
            </span>
          </div>
          {!activeConv.assigned_operator_id && (
            <button
              type="button"
              disabled={leavingMsg}
              onClick={() => void handleLeaveOfflineMessage()}
              className="ml-2 shrink-0 rounded-md border border-amber-300/80 bg-white/80 px-2 py-0.5 text-[10px] font-medium text-amber-900 transition hover:bg-white disabled:opacity-50"
            >
              {leavingMsg ? '登记中...' : '转离线留言'}
            </button>
          )}
        </div>
      )}

      {activeConv?.status === 'resolved' && (
        <div className="flex shrink-0 items-center justify-between border-b border-zinc-200/80 bg-zinc-50 px-3.5 py-2 text-[11px] text-zinc-700">
          <span className="flex items-center gap-1.5">
            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />
            本次咨询已解决
          </span>
          <div className="flex items-center gap-2">
            {!csatSubmitted && (
              <button
                type="button"
                onClick={() => setCsatOpen(true)}
                className="font-medium text-indigo-600 hover:underline"
              >
                去评价
              </button>
            )}
            <button
              type="button"
              onClick={() => void handleNewConversation()}
              className="rounded-md bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white hover:bg-zinc-800"
            >
              新咨询
            </button>
          </div>
        </div>
      )}

      {notice && (
        <div className="flex shrink-0 items-center justify-between border-b border-indigo-100 bg-indigo-50/90 px-3.5 py-1.5 text-[11px] text-indigo-800">
          <span className="truncate">{notice}</span>
          <button type="button" onClick={() => setNotice(null)} className="ml-2 shrink-0">
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}

      {/* Chat Message Feed */}
      <div ref={feedRef} className="flex-1 overflow-y-auto px-3.5 py-4">
        <div className="space-y-3.5">
          {/* Welcome Card */}
          <div className="rounded-2xl border border-zinc-200/80 bg-white p-3.5 shadow-2xs">
            <div className="flex items-center gap-2 text-xs font-semibold text-zinc-900">
              <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
              <span>
                {locale === 'en'
                  ? visitor?.name
                    ? `Hi, ${visitor.name}`
                    : 'Welcome to Vera Support'
                  : visitor?.name
                    ? `您好，${visitor.name}`
                    : '您好，欢迎咨询'}
              </span>
            </div>
            <p className="mt-1 text-xs leading-relaxed text-zinc-500">
              {widgetCfg?.welcome_message ||
                (locale === 'en'
                  ? "I can check orders, handle returns & claims, review parcel photos, or connect you to a human specialist."
                  : proactive?.greeting ||
                    '我可以为您查订单、办退换货、核实破损照片凭证或随时转接人工客服。')}
            </p>
            <div className="mt-2.5 divide-y divide-zinc-100 overflow-hidden rounded-xl border border-zinc-100">
              {(locale === 'en'
                ? (widgetCfg?.quick_prompts?.length
                    ? widgetCfg.quick_prompts
                    : [
                        'How does return shipping protection work?',
                        'My parcel arrived damaged — how do I claim?',
                        'What is the 7-day return & refund policy?',
                      ]
                  ).map((q) => ({ label: q, prompt: q, kind: 'policy' as const }))
                : proactive?.prompts?.length
                  ? proactive.prompts.slice(0, 4)
                  : (widgetCfg?.quick_prompts ?? [
                      '退货运费险怎么赔付？',
                      '商品破损怎么理赔？',
                      '如何补开电子发票？',
                    ]).map((q) => ({ label: q, prompt: q, kind: 'policy' as const }))
              ).map((item) => (
                <button
                  key={item.label}
                  type="button"
                  onClick={() => void handleSend(item.prompt)}
                  className="flex w-full items-center justify-between px-3 py-2 text-left text-xs text-zinc-700 transition hover:bg-indigo-50/50 hover:text-indigo-700"
                >
                  <span className="truncate">{item.label}</span>
                  <span className="ml-2 shrink-0 text-[10px] text-indigo-500">
                    {locale === 'en' ? 'Ask →' : '提问 →'}
                  </span>
                </button>
              ))}
            </div>
          </div>

          {/* Messages */}
          {messages.map((m) => {
            const isVisitor = m.role === 'visitor'
            const isSystem = m.role === 'system'
            if (isSystem) {
              if (m.metadata?.event === 'context_cleared') {
                return (
                  <div key={m.id} className="flex items-center gap-2.5 py-2">
                    <div className="h-px flex-1 border-t border-dashed border-zinc-300" />
                    <span className="rounded-full bg-white px-2.5 py-0.5 text-[10px] text-zinc-500 ring-1 ring-zinc-200/80">
                      {t('wb.contextClearedDivider')}
                    </span>
                    <div className="h-px flex-1 border-t border-dashed border-zinc-300" />
                  </div>
                )
              }
              return (
                <div key={m.id} className="py-1 text-center">
                  <span className="inline-block rounded-full bg-zinc-200/70 px-3 py-0.5 text-[10px] text-zinc-600">
                    {m.content}
                  </span>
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
              <div key={m.id} className={cn('flex flex-col', isVisitor ? 'items-end' : 'items-start')}>
                <div className="mb-1 flex items-center gap-1.5 px-1 text-[10px] text-zinc-400">
                  <span>
                    {isVisitor
                      ? locale === 'en'
                        ? 'You'
                        : '我'
                      : m.role === 'operator'
                        ? locale === 'en'
                          ? `Specialist · ${meta.operator_name ?? 'Agent'}`
                          : `人工客服 · ${meta.operator_name ?? '专员'}`
                        : locale === 'en'
                          ? 'Vera AI'
                          : '智能客服'}
                  </span>
                  <span>{formatTime(m.created_at)}</span>
                </div>

                <div
                  className={cn(
                    'max-w-[88%] rounded-2xl px-3.5 py-2.5 text-[13px] leading-relaxed shadow-2xs',
                    isVisitor
                      ? 'rounded-tr-sm text-white'
                      : m.role === 'operator'
                        ? 'rounded-tl-sm border border-amber-200 bg-amber-50/70 text-zinc-900'
                        : 'rounded-tl-sm border border-zinc-200/80 bg-white text-zinc-800',
                  )}
                  style={isVisitor ? { backgroundColor: brandColor } : undefined}
                >
                  {!isVisitor && (meta.reasoning || (meta.tool_steps && meta.tool_steps.length > 0)) && (
                    <ExecutionTraceBlock
                      reasoning={meta.reasoning}
                      toolSteps={meta.tool_steps ?? []}
                    />
                  )}

                  {/* Image attachments */}
                  {msgAttachments.length > 0 && (
                    <div className="mb-2 flex flex-wrap gap-1.5">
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
                            className="h-24 w-24 object-cover transition group-hover:scale-105"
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
                    <div className="mt-2 space-y-2">
                      {cards.map((c, idx) => (
                        <StructuredCard
                          key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                          card={c}
                          compact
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
                    <div className="mt-2 flex items-center justify-end gap-1.5 border-t border-zinc-100 pt-1.5 text-zinc-400">
                      <button
                        type="button"
                        onClick={() => void handleCopy(m.id, m.content)}
                        className="rounded p-1 hover:bg-zinc-100 hover:text-zinc-700"
                        title="复制回复"
                      >
                        {copiedId === m.id ? (
                          <Check className="h-3 w-3 text-emerald-600" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleThumb(m.id, 'up')}
                        className={cn(
                          'rounded p-1 hover:bg-zinc-100',
                          feedbackMap[m.id] === 'up' && 'text-indigo-600',
                        )}
                        title="有帮助"
                      >
                        <ThumbsUp className="h-3 w-3" />
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleThumb(m.id, 'down')}
                        className={cn(
                          'rounded p-1 hover:bg-zinc-100',
                          feedbackMap[m.id] === 'down' && 'text-rose-600',
                        )}
                        title="未解决"
                      >
                        <ThumbsDown className="h-3 w-3" />
                      </button>
                    </div>
                  )}
                </div>
              </div>
            )
          })}

          {/* Streaming Live Bubble */}
          {sending && (
            <div className="flex flex-col items-start">
              <div className="mb-1 px-1 text-[10px] text-zinc-400">
                {locale === 'en' ? 'Vera Assistant is replying...' : '智能客服正在回复...'}
              </div>
              <div className="max-w-[88%] rounded-2xl rounded-tl-sm border border-zinc-200/80 bg-white px-3.5 py-2.5 text-[13px] shadow-2xs">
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
                  <span className="inline-flex items-center gap-1.5 text-xs text-zinc-400">
                    <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-indigo-500" />
                    {locale === 'en'
                      ? 'Checking store policy & order status...'
                      : '正在核查政策与订单信息...'}
                  </span>
                )}
                {liveCards.length > 0 && (
                  <div className="mt-2 space-y-2">
                    {liveCards.map((c, idx) => (
                      <StructuredCard
                        key={`live-${c.type ?? 'order'}-${c.order_id}-${idx}`}
                        card={c}
                        compact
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

          {/* Inline Confirmation / Approval Cards (live pending + resolved status) */}
          {visibleApprovals.map((app) => {
            const isPending = app.status === 'pending'
            const isApproved = app.status === 'approved'
            return (
              <div
                key={app.id}
                className={cn(
                  'rounded-2xl border p-3.5 text-xs shadow-2xs transition-colors',
                  isPending
                    ? 'border-indigo-200 bg-indigo-50/70'
                    : isApproved
                      ? 'border-emerald-200 bg-emerald-50/70'
                      : 'border-zinc-200 bg-zinc-50',
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <span
                    className={cn(
                      'font-semibold',
                      isPending
                        ? 'text-indigo-950'
                        : isApproved
                          ? 'text-emerald-950'
                          : 'text-zinc-800',
                    )}
                  >
                    {isPending
                      ? app.kind === 'confirmation'
                        ? '请确认售后申请'
                        : '已提交人工专员审核'
                      : isApproved
                        ? '售后审核已通过'
                        : '售后申请已取消 / 未通过'}
                  </span>
                  <span
                    className={cn(
                      'inline-flex items-center gap-1 rounded-full bg-white px-2 py-0.5 text-[10px] font-medium',
                      isPending
                        ? 'text-indigo-700'
                        : isApproved
                          ? 'text-emerald-700'
                          : 'text-rose-600',
                    )}
                  >
                    {isPending && (
                      <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-indigo-500" />
                    )}
                    {isPending
                      ? app.kind === 'confirmation'
                        ? '待您确认'
                        : '审核中'
                      : isApproved
                        ? '已通过'
                        : '已取消'}
                  </span>
                </div>
                <p className="mt-1.5 leading-relaxed text-zinc-700">{app.summary}</p>
                {!isPending && app.decision_note && (
                  <p className="mt-1 text-[11px] text-zinc-500">处理备注：{app.decision_note}</p>
                )}
                {isPending && app.kind === 'confirmation' && (
                  <div className="mt-2.5 flex gap-2">
                    <button
                      type="button"
                      onClick={() => void handleConfirmApproval(app.id, true)}
                      className="inline-flex flex-1 items-center justify-center gap-1 rounded-xl bg-zinc-900 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      确认申请
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleConfirmApproval(app.id, false)}
                      className="inline-flex flex-1 items-center justify-center gap-1 rounded-xl border border-zinc-200 bg-white py-1.5 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
                    >
                      <XCircle className="h-3.5 w-3.5" />
                      暂不办理
                    </button>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </div>

      {/* Bottom Mobile Composer */}
      <div className="shrink-0 border-t border-zinc-200/80 bg-white px-3 pt-2 pb-3">
        {/* Pending Uploaded Images Strip */}
        {pendingImages.length > 0 && (
          <div className="mb-2 flex gap-2 overflow-x-auto pb-1">
            {pendingImages.map((img) => (
              <div key={img.id} className="relative shrink-0">
                <img
                  src={img.url}
                  alt={img.filename}
                  className="h-14 w-14 rounded-xl border border-zinc-200 object-cover"
                />
                <button
                  type="button"
                  onClick={() => setPendingImages((prev) => prev.filter((x) => x.id !== img.id))}
                  className="absolute -top-1.5 -right-1.5 flex h-4 w-4 items-center justify-center rounded-full bg-zinc-900 text-white"
                >
                  <X className="h-2.5 w-2.5" />
                </button>
              </div>
            ))}
          </div>
        )}

        {/* Quick Toolbar Row */}
        <div className="mb-2 flex items-center gap-1.5 overflow-x-auto">
          <input
            ref={imgInputRef}
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            onChange={(e) => void handleImagePick(e)}
            className="hidden"
          />
          <button
            type="button"
            onClick={() => imgInputRef.current?.click()}
            disabled={uploadingImg}
            className="inline-flex shrink-0 items-center gap-1 rounded-full border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-[11px] font-medium text-zinc-700 hover:border-indigo-300 hover:bg-indigo-50/50 hover:text-indigo-700"
          >
            <Camera className="h-3 w-3 text-indigo-600" />
            {uploadingImg ? (locale === 'en' ? 'Analyzing...' : '识别中...') : t('visitor.sendPhoto')}
          </button>
          <button
            type="button"
            onClick={() => void openOrderPicker('all')}
            className="inline-flex shrink-0 items-center gap-1 rounded-full border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-[11px] font-medium text-zinc-700 hover:border-indigo-300 hover:bg-indigo-50/50 hover:text-indigo-700"
          >
            <Package className="h-3 w-3 text-indigo-600" />
            {t('visitor.sendOrder')}
          </button>
          <button
            type="button"
            onClick={() => void handleNewConversation()}
            className="inline-flex shrink-0 items-center gap-1 rounded-full border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-[11px] font-medium text-zinc-700 hover:bg-zinc-100"
          >
            <MessageSquarePlus className="h-3 w-3" />
            {t('visitor.newChat')}
          </button>
        </div>

        {/* Input + Send */}
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void handleSend()
          }}
          className="flex items-center gap-2 rounded-2xl border border-zinc-200 bg-[#F7F8FA] px-3 py-1.5 focus-within:border-indigo-400 focus-within:bg-white"
        >
          <input
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder={t('visitor.inputPlaceholder')}
            className="min-w-0 flex-1 bg-transparent py-1 text-[13px] text-zinc-900 placeholder:text-zinc-400 focus:outline-none"
          />
          {sending && !input.trim() && pendingImages.length === 0 ? (
            <button
              type="button"
              onClick={() => void handleStopGenerating()}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-zinc-900 text-white transition hover:bg-zinc-700"
              title={t('visitor.stopGenerating')}
              aria-label={t('visitor.stopGenerating')}
            >
              <Square className="h-3 w-3 fill-current" />
            </button>
          ) : (
            <button
              type="submit"
              disabled={!input.trim() && pendingImages.length === 0}
              className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl text-white transition disabled:opacity-40"
              style={{ backgroundColor: brandColor }}
              title={t('visitor.sendTitle')}
            >
              <Send className="h-3.5 w-3.5" />
            </button>
          )}
        </form>
      </div>

      {/* Slide-up: Order Picker */}
      {orderPickerOpen && (
        <div className="absolute inset-0 z-30 flex flex-col justify-end bg-black/35 backdrop-blur-[1px]">
          <div className="max-h-[72%] rounded-t-2xl bg-white p-4 shadow-xl">
            <div className="flex items-center justify-between">
              <span className="text-sm font-semibold text-zinc-900">选择要咨询的订单</span>
              <button type="button" onClick={() => setOrderPickerOpen(false)}>
                <X className="h-4 w-4 text-zinc-400" />
              </button>
            </div>
            <div className="mt-2.5 flex gap-1.5">
              {orderTabs.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => void openOrderPicker(t.id)}
                  className={cn(
                    'rounded-full px-3 py-1 text-[11px] font-medium',
                    orderTab === t.id ? 'bg-zinc-900 text-white' : 'bg-zinc-100 text-zinc-600',
                  )}
                >
                  {t.label}
                </button>
              ))}
            </div>
            <div className="mt-3 max-h-72 space-y-2 overflow-y-auto">
              {orderList.map((o) => (
                <div key={o.order_id} className="rounded-xl border border-zinc-200 p-2.5">
                  <OrderCardView order={o} compact />
                  <button
                    type="button"
                    onClick={() => {
                      setOrderPickerOpen(false)
                      void handleSend(`请帮我查询订单 ${o.order_id} 的状态和售后方案`, o)
                    }}
                    className="mt-2 w-full rounded-lg bg-zinc-900 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                  >
                    发送此订单咨询
                  </button>
                </div>
              ))}
              {orderList.length === 0 && (
                <p className="py-6 text-center text-xs text-zinc-400">暂无该分类订单</p>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Slide-up: CSAT Evaluation */}
      {csatOpen && (
        <div className="absolute inset-0 z-30 flex flex-col justify-end bg-black/35 backdrop-blur-[1px]">
          <div className="rounded-t-2xl bg-white p-4 shadow-xl">
            <div className="flex items-center justify-between">
              <span className="text-sm font-semibold text-zinc-900">请为本次客服服务评分</span>
              <button type="button" onClick={() => setCsatOpen(false)}>
                <X className="h-4 w-4 text-zinc-400" />
              </button>
            </div>
            {csatSubmitted ? (
              <p className="py-6 text-center text-xs text-emerald-700">您已完成本次服务评价，感谢支持！</p>
            ) : (
              <>
                <div className="mt-3 flex justify-center gap-2">
                  {[1, 2, 3, 4, 5].map((star) => (
                    <button
                      key={star}
                      type="button"
                      onClick={() => setCsatScore(star)}
                      className="p-1 transition hover:scale-110"
                    >
                      <Star
                        className={cn(
                          'h-7 w-7',
                          star <= csatScore ? 'fill-amber-400 text-amber-400' : 'text-zinc-200',
                        )}
                      />
                    </button>
                  ))}
                </div>
                <div className="mt-3 flex flex-wrap justify-center gap-1.5">
                  {CSAT_TAGS.map((tag) => {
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
                          'rounded-full border px-2.5 py-1 text-[11px]',
                          active
                            ? 'border-indigo-500 bg-indigo-50 text-indigo-700'
                            : 'border-zinc-200 bg-white text-zinc-600',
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
                  placeholder="还有什么想告诉我们的？（选填）"
                  className="mt-3 w-full rounded-xl border border-zinc-200 p-2.5 text-xs focus:border-indigo-400 focus:outline-none"
                />
                <button
                  type="button"
                  onClick={() => void handleSubmitCSAT()}
                  className="mt-3 w-full rounded-xl bg-zinc-900 py-2 text-xs font-medium text-white hover:bg-zinc-800"
                >
                  提交满意度评价
                </button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Slide-up: Conversation History */}
      {historyOpen && (
        <div className="absolute inset-0 z-30 flex flex-col justify-end bg-black/35 backdrop-blur-[1px]">
          <div className="max-h-[70%] rounded-t-2xl bg-white p-4 shadow-xl">
            <div className="flex items-center justify-between">
              <span className="text-sm font-semibold text-zinc-900">历史咨询记录</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void handleNewConversation()}
                  className="rounded-lg bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white"
                >
                  + 新咨询
                </button>
                <button type="button" onClick={() => setHistoryOpen(false)}>
                  <X className="h-4 w-4 text-zinc-400" />
                </button>
              </div>
            </div>
            <div className="mt-3 max-h-64 divide-y divide-zinc-100 overflow-y-auto">
              {conversations.map((c) => (
                <button
                  key={c.id}
                  type="button"
                  onClick={() => {
                    setHistoryOpen(false)
                    void loadConversation(token, c.id)
                  }}
                  className={cn(
                    'flex w-full items-center justify-between py-2.5 text-left text-xs',
                    activeConv?.id === c.id && 'font-semibold text-indigo-700',
                  )}
                >
                  <span>会话 #{c.id.slice(0, 8)}</span>
                  <span className="text-[11px] text-zinc-400">{formatTime(c.updated_at)}</span>
                </button>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* Slide-up: Citation Policy Excerpt */}
      {activeCitation && (
        <div className="absolute inset-0 z-30 flex flex-col justify-end bg-black/35 backdrop-blur-[1px]">
          <div className="max-h-[68%] rounded-t-2xl bg-white p-4 shadow-xl">
            <div className="flex items-start justify-between gap-2">
              <div>
                <div className="text-sm font-semibold text-zinc-900">{activeCitation.title}</div>
                <div className="mt-0.5 text-[11px] text-zinc-400">
                  相关度 {activeCitation.score.toFixed(2)}
                </div>
              </div>
              <button type="button" onClick={() => setActiveCitation(null)}>
                <X className="h-4 w-4 text-zinc-400" />
              </button>
            </div>
            <div className="mt-3 max-h-64 overflow-y-auto rounded-xl bg-zinc-50 p-3 text-xs">
              <MarkdownBody content={activeCitation.excerpt || '暂无原文摘要'} />
            </div>
          </div>
        </div>
      )}

      {/* Slide-up: Downvote Reason */}
      {downModalMsgId && (
        <div className="absolute inset-0 z-30 flex flex-col justify-end bg-black/35 backdrop-blur-[1px]">
          <div className="rounded-t-2xl bg-white p-4 shadow-xl">
            <div className="flex items-center justify-between">
              <span className="text-sm font-semibold text-zinc-900">告诉我们哪里没帮到您</span>
              <button type="button" onClick={() => setDownModalMsgId(null)}>
                <X className="h-4 w-4 text-zinc-400" />
              </button>
            </div>
            <div className="mt-2.5 flex flex-wrap gap-1.5">
              {['答非所问', '政策不准确', '需要人工协助', '未查到我的订单'].map((r) => (
                <button
                  key={r}
                  type="button"
                  onClick={() => setDownReason(r)}
                  className={cn(
                    'rounded-full border px-2.5 py-1 text-[11px]',
                    downReason === r
                      ? 'border-rose-400 bg-rose-50 text-rose-700'
                      : 'border-zinc-200 text-zinc-600',
                  )}
                >
                  {r}
                </button>
              ))}
            </div>
            <textarea
              value={downReason}
              onChange={(e) => setDownReason(e.target.value)}
              rows={2}
              placeholder="补充说明（选填）"
              className="mt-2.5 w-full rounded-xl border border-zinc-200 p-2 text-xs"
            />
            <button
              type="button"
              onClick={() => void submitDownFeedback()}
              className="mt-2.5 w-full rounded-xl bg-zinc-900 py-2 text-xs font-medium text-white"
            >
              提交反馈
            </button>
          </div>
        </div>
      )}

      {/* Image Lightbox */}
      {lightboxUrl && (
        <div
          className="absolute inset-0 z-40 flex items-center justify-center bg-black/80 p-4"
          onClick={() => setLightboxUrl(null)}
        >
          <img src={lightboxUrl} alt="预览大图" className="max-h-full max-w-full rounded-xl object-contain" />
        </div>
      )}
    </div>
  )

  // Frameless /embed mode for iframe & real mobile browsers
  if (embedMode) {
    return <div className="h-screen w-screen overflow-hidden">{mobileChatUI}</div>
  }

  // Standalone Visitor Demo Portal: Mobile H5 Frame + Storefront Floating Widget Preview
  return (
    <div className="flex min-h-screen flex-col bg-[#F4F5F8] text-zinc-900">
      {/* Subtle Desktop Demo Bar (hidden on narrow mobile screens so mobile gets native full-screen H5) */}
      <div className="hidden items-center justify-between border-b border-zinc-200/80 bg-white/90 px-5 py-2.5 backdrop-blur-sm md:flex">
        <div className="flex items-center gap-2.5">
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-8 w-8" />
          <div>
            <div className="text-xs font-semibold text-zinc-900">
              {brandName} · {t('visitor.demoSubtitle')}
            </div>
            <div className="text-[11px] text-zinc-400">{t('visitor.demoDesc')}</div>
          </div>
        </div>

        {/* Mode Switcher */}
        <div className="flex items-center gap-1 rounded-xl bg-zinc-100 p-1">
          <button
            type="button"
            onClick={() => setViewMode('h5')}
            className={cn(
              'inline-flex items-center gap-1.5 rounded-lg px-3 py-1 text-xs font-medium transition',
              viewMode === 'h5' ? 'bg-white text-zinc-900 shadow-2xs' : 'text-zinc-500 hover:text-zinc-800',
            )}
          >
            <Smartphone className="h-3.5 w-3.5" />
            {t('visitor.modeH5')}
          </button>
          <button
            type="button"
            onClick={() => setViewMode('storefront')}
            className={cn(
              'inline-flex items-center gap-1.5 rounded-lg px-3 py-1 text-xs font-medium transition',
              viewMode === 'storefront' ? 'bg-white text-zinc-900 shadow-2xs' : 'text-zinc-500 hover:text-zinc-800',
            )}
          >
            <Store className="h-3.5 w-3.5" />
            {t('visitor.modeStorefront')}
          </button>
        </div>

        {/* Store Switcher + Demo Buyer Switcher + One-Click Desk Switcher */}
        <div className="flex items-center gap-2">
          <div className="inline-flex items-center gap-0.5 rounded-lg bg-zinc-100 p-0.5">
            {[
              { slug: 'default', label: '旗舰店 CN', nextLocale: 'zh' as const },
              { slug: 'global-flagship', label: 'Global EN', nextLocale: 'en' as const },
            ].map((st) => (
              <button
                key={st.slug}
                type="button"
                onClick={() => {
                  setWorkspaceSlug(st.slug)
                  setLocale(st.nextLocale)
                }}
                className={cn(
                  'rounded-md px-2 py-1 text-[11px] font-medium transition',
                  workspaceSlug === st.slug
                    ? 'bg-white text-zinc-950 shadow-2xs'
                    : 'text-zinc-500 hover:text-zinc-900',
                )}
              >
                {st.label}
              </button>
            ))}
          </div>
          <div className="mx-0.5 h-4 w-px bg-zinc-200" />
          <span className="text-[11px] text-zinc-400">{t('visitor.demoBuyer')}</span>
          {buyers.map((b) => (
            <button
              key={b.external_id}
              type="button"
              onClick={() => void switchBuyer(b.external_id, b.display_name)}
              className={cn(
                'rounded-lg border px-2.5 py-1 text-xs font-medium transition active:scale-[0.97]',
                selectedBuyerExt === b.external_id
                  ? 'border-zinc-900 bg-zinc-900/[0.06] text-zinc-950'
                  : 'border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50',
              )}
            >
              {b.display_name}
            </button>
          ))}
          <div className="mx-0.5 h-4 w-px bg-zinc-200" />
          <a
            href={getDeskPortalUrl(locale, workspaceSlug)}
            className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white shadow-2xs transition active:scale-[0.97] hover:bg-zinc-800"
          >
            <Headphones className="h-3.5 w-3.5" />
            {t('nav.switchToDesk')} ↗
          </a>
        </div>
      </div>

      {/* Main Content */}
      {viewMode === 'h5' ? (
        <main className="flex flex-1 items-center justify-center md:p-5">
          <div className="h-screen w-full overflow-hidden bg-white md:h-[min(810px,calc(100vh-88px))] md:w-[414px] md:rounded-[34px] md:border-[6px] md:border-zinc-900/90 md:shadow-2xl">
            {mobileChatUI}
          </div>
        </main>
      ) : (
        <main className="relative flex-1 overflow-y-auto p-6 sm:p-10">
          {/* Mock Brand E-Commerce Storefront demonstrating embedded floating widget */}
          <div className="mx-auto max-w-4xl space-y-6">
            <div className="rounded-3xl bg-zinc-900 p-8 text-white shadow-lg">
              <div className="inline-flex items-center gap-1.5 rounded-full bg-white/10 px-3 py-1 text-[11px]">
                <Store className="h-3.5 w-3.5" />
                {t('visitor.storefrontBadge')}
              </div>
              <h1 className="mt-3 text-2xl font-semibold tracking-tight">
                {t('visitor.storefrontTitle')}
              </h1>
              <p className="mt-1.5 max-w-xl text-sm text-zinc-300">
                {t('visitor.storefrontSubtitle')}
              </p>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              {STOREFRONT_PRODUCTS.map((prod) => (
                <div
                  key={prod.order_id}
                  className="flex flex-col justify-between rounded-2xl border border-zinc-200/80 bg-white p-5 shadow-2xs"
                >
                  <div>
                    <div className="flex items-center justify-between">
                      <span className="rounded-full bg-indigo-50 px-2.5 py-0.5 text-[11px] font-medium text-indigo-700">
                        {prod.tag}
                      </span>
                      <span className="font-mono text-xs text-zinc-400">{prod.order_id}</span>
                    </div>
                    <h2 className="mt-3 text-base font-semibold text-zinc-900">{prod.item_name}</h2>
                    <p className="mt-1 text-xs leading-relaxed text-zinc-500">{prod.desc}</p>
                  </div>
                  <div className="mt-4 flex items-center justify-between border-t border-zinc-100 pt-3">
                    <span className="text-lg font-semibold text-zinc-900">¥{prod.amount_cny}</span>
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
                      className="rounded-xl bg-zinc-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-zinc-800"
                    >
                      {t('visitor.storefrontAskCta')}
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* Floating Embedded Widget Preview */}
          <div className="fixed right-6 bottom-6 z-40 flex flex-col items-end gap-3">
            {widgetOpen && (
              <div className="h-[600px] w-[388px] overflow-hidden rounded-2xl border border-zinc-200 bg-white shadow-2xl">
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
              className="flex h-14 w-14 items-center justify-center rounded-full text-white shadow-xl transition hover:scale-105"
              style={{ backgroundColor: brandColor }}
              title={widgetOpen ? t('visitor.widgetCloseTitle') : t('visitor.widgetOpenTitle')}
            >
              {widgetOpen ? <X className="h-6 w-6" /> : <img src="/icons/chat.svg" alt="Vera" className="h-7 w-7" />}
            </button>
          </div>
        </main>
      )}
    </div>
  )
}
