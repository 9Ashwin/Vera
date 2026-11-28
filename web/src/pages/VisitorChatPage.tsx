import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  ArrowRight,
  Bot,
  Check,
  CheckCircle2,
  Copy,
  Headphones,
  MessageSquarePlus,
  Package,
  Send,
  ShieldAlert,
  Star,
  ThumbsDown,
  ThumbsUp,
  User,
  Wrench,
  X,
} from 'lucide-react'
import { visitorApi } from '@/lib/api'
import type {
  ApprovalRecord,
  ChatMessage,
  Citation,
  Conversation,
  DemoBuyer,
  OrderCard as OrderCardData,
  Principal,
  ProactivePromptsResponse,
  ToolStep,
} from '@/lib/types'
import { cn, formatTime, StatusBadge } from '@/components/ui'
import {
  CitationPills,
  ExecutionTraceBlock,
  MarkdownBody,
} from '@/components/MarkdownMessage'
import { OrderCard } from '@/components/OrderCard'

const QUICK_PROMPTS = [
  '帮我查下订单 ORD-10086 的状态',
  '退货运费险怎么赔付？',
  '帮我退订单 ORD-10086，不想要了',
  '帮我退订单 ORD-10087，手表不合适',
  '我要转人工客服',
]

const TOOL_LABELS: Record<string, string> = {
  query_order: '正在核验订单状态...',
  query_shipping: '正在查询物流轨迹...',
  create_refund: '正在校验退款限额与审批规则...',
  create_return: '正在校验退货政策...',
  escalate_to_human: '正在打包上下文并转接人工坐席...',
  load_skill: '正在加载售后标准作业规程 (SOP)...',
}

export function VisitorChatPage() {
  const [buyers, setBuyers] = useState<DemoBuyer[]>([])
  const [token, setToken] = useState<string>('')
  const [visitor, setVisitor] = useState<Principal | null>(null)
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [activeConv, setActiveConv] = useState<Conversation | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [approvals, setApprovals] = useState<ApprovalRecord[]>([])
  const [citations, setCitations] = useState<Citation[]>([])
  const [activeCitation, setActiveCitation] = useState<Citation | null>(null)
  const [streamingTools, setStreamingTools] = useState<ToolStep[]>([])
  const [streamingCards, setStreamingCards] = useState<OrderCardData[]>([])
  const [proactive, setProactive] = useState<ProactivePromptsResponse | null>(null)
  const [orderPickerOpen, setOrderPickerOpen] = useState(false)
  const [orderTab, setOrderTab] = useState('all')
  const [visitorOrders, setVisitorOrders] = useState<OrderCardData[]>([])
  const [orderTabs, setOrderTabs] = useState<Array<{ id: string; label: string }>>([])
  const [feedbackMap, setFeedbackMap] = useState<Record<string, 'up' | 'down'>>({})
  const [downvoteTarget, setDownvoteTarget] = useState<string | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [input, setInput] = useState('')
  const [streamingText, setStreamingText] = useState('')
  const [streamingReasoning, setStreamingReasoning] = useState('')
  const [activeTool, setActiveTool] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [csatSubmitted, setCsatSubmitted] = useState(false)
  const feedEndRef = useRef<HTMLDivElement>(null)

  const loadConversationDetail = useCallback(
    async (tok: string, convId: string) => {
      const [detail, apps] = await Promise.all([
        visitorApi.getMessages(tok, convId),
        visitorApi.listApprovals(tok, convId),
      ])
      setActiveConv(detail.conversation)
      setMessages(detail.messages ?? [])
      setApprovals(apps)
    },
    [],
  )

  const switchBuyer = useCallback(
    async (externalId: string, displayName?: string) => {
      setErrorMsg(null)
      setCitations([])
      setCsatSubmitted(false)
      setOrderPickerOpen(false)
      setFeedbackMap({})
      setDownvoteTarget(null)
      const res = await visitorApi.issueToken(externalId, displayName)
      setToken(res.token)
      setVisitor(res.visitor)
      visitorApi.getProactivePrompts(res.token).then(setProactive).catch(() => {})
      visitorApi
        .listOrders(res.token, 'all')
        .then((r) => {
          setVisitorOrders(r.orders ?? [])
          setOrderTabs(r.tabs ?? [])
          setOrderTab('all')
        })
        .catch(() => {})
      const convs = await visitorApi.listConversations(res.token)
      if (convs.length > 0) {
        setConversations(convs)
        await loadConversationDetail(res.token, convs[0].id)
      } else {
        const created = await visitorApi.createConversation(res.token)
        setConversations([created])
        setActiveConv(created)
        setMessages([])
        setApprovals([])
      }
    },
    [loadConversationDetail],
  )

  useEffect(() => {
    let mounted = true
    visitorApi
      .listDemoBuyers()
      .then(async (list) => {
        if (!mounted) return
        setBuyers(list)
        const first = list[0]
        await switchBuyer(first?.external_id ?? 'buyer-alice', first?.display_name)
      })
      .catch((e: unknown) => {
        if (mounted) setErrorMsg(e instanceof Error ? e.message : '初始化失败')
      })
    return () => {
      mounted = false
    }
  }, [switchBuyer])

  // Subscribe to live Operator replies & status changes via SSE.
  useEffect(() => {
    if (!token || !activeConv) return
    const es = new EventSource(
      `/api/v1/visitor/conversations/${activeConv.id}/events?token=${encodeURIComponent(token)}`,
    )
    es.onmessage = (evt) => {
      try {
        const data = JSON.parse(evt.data) as { type?: string }
        if (
          data.type === 'OPERATOR_MESSAGE' ||
          data.type === 'STATUS_CHANGED' ||
          data.type === 'CONVERSATION_RESOLVED'
        ) {
          void loadConversationDetail(token, activeConv.id)
        }
      } catch {
        // ignore keepalive
      }
    }
    return () => es.close()
  }, [token, activeConv?.id, loadConversationDetail])

  useEffect(() => {
    feedEndRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages, streamingText, approvals])

  const handleNewConversation = async () => {
    if (!token) return
    setErrorMsg(null)
    setCitations([])
    setCsatSubmitted(false)
    const created = await visitorApi.createConversation(token)
    setConversations((prev) => [created, ...prev])
    setActiveConv(created)
    setMessages([])
    setApprovals([])
  }

  const handleSend = async (textOverride?: string, cardOverride?: OrderCardData) => {
    const text = (
      textOverride ??
      (cardOverride ? `我发送了订单卡片：${cardOverride.order_id}（${cardOverride.item_name}），请帮我查看并协助处理。` : input)
    ).trim()
    if (!text || !token || !activeConv || sending) return

    setInput('')
    setOrderPickerOpen(false)
    setErrorMsg(null)
    setSending(true)
    setStreamingText('')
    setStreamingReasoning('')
    setStreamingTools([])
    setStreamingCards([])
    setActiveTool(null)
    setCitations([])

    const optimistic: ChatMessage = {
      id: `tmp-${Date.now()}`,
      conversation_id: activeConv.id,
      role: 'visitor',
      sender_id: visitor?.subject_id ?? '',
      content: text,
      metadata: cardOverride ? { card: cardOverride } : {},
      created_at: new Date().toISOString(),
    }
    setMessages((prev) => [...prev, optimistic])

    try {
      await visitorApi.streamMessage(
        token,
        activeConv.id,
        text,
        (evt) => {
          switch (evt.type) {
            case 'TEXT_MESSAGE_CONTENT':
              setActiveTool(null)
              setStreamingText((prev) => prev + evt.delta)
              break
            case 'TOOL_CALL_START':
              setActiveTool(TOOL_LABELS[evt.toolCallName] ?? `正在调用 ${evt.toolCallName}...`)
              setStreamingTools((prev) => [
                ...prev,
                { call_id: evt.toolCallId ?? String(prev.length), name: evt.toolCallName, status: 'running' },
              ])
              break
            case 'TOOL_CALL_END':
              setActiveTool(null)
              setStreamingTools((prev) =>
                prev.map((s) => (s.call_id === evt.toolCallId ? { ...s, status: 'done' } : s)),
              )
              break
            case 'CUSTOM':
              if (evt.name === 'REASONING_DELTA' && evt.delta) {
                setStreamingReasoning((prev) => prev + evt.delta)
              }
              if (evt.name === 'CITATIONS' && Array.isArray(evt.value?.citations)) {
                setCitations(evt.value.citations as Citation[])
              }
              if (evt.name === 'RICH_CARD' && evt.value) {
                const card = evt.value as unknown as OrderCardData
                setStreamingCards((prev) =>
                  prev.some((c) => c.order_id === card.order_id) ? prev : [...prev, card],
                )
              }
              break
            case 'RUN_ERROR':
              setErrorMsg(evt.message)
              break
          }
        },
        cardOverride,
      )
      await loadConversationDetail(token, activeConv.id)
    } catch (e: unknown) {
      setErrorMsg(e instanceof Error ? e.message : '发送失败')
    } finally {
      setSending(false)
      setStreamingText('')
      setStreamingReasoning('')
      setStreamingTools([])
      setStreamingCards([])
      setActiveTool(null)
    }
  }

  const handleLoadOrderTab = async (tab: string) => {
    setOrderTab(tab)
    if (!token) return
    try {
      const res = await visitorApi.listOrders(token, tab)
      setVisitorOrders(res.orders ?? [])
    } catch {
      // ignore
    }
  }

  const handleMessageFeedback = async (msgId: string, rating: 'up' | 'down', reason = '') => {
    if (!token || !activeConv || msgId.startsWith('tmp-')) return
    try {
      await visitorApi.submitMessageFeedback(token, activeConv.id, msgId, rating, reason)
      setFeedbackMap((prev) => ({ ...prev, [msgId]: rating }))
      setDownvoteTarget(null)
    } catch (e: unknown) {
      setErrorMsg(e instanceof Error ? e.message : '评价提交失败')
    }
  }

  const handleConfirm = async (approvalId: string, approve: boolean) => {
    if (!token || !activeConv) return
    try {
      await visitorApi.decideConfirmation(token, approvalId, approve)
      await loadConversationDetail(token, activeConv.id)
    } catch (e: unknown) {
      setErrorMsg(e instanceof Error ? e.message : '操作失败')
    }
  }

  const handleCSAT = async (score: number) => {
    if (!token || !activeConv) return
    await visitorApi.submitCSAT(token, activeConv.id, score)
    setCsatSubmitted(true)
  }

  const handleCopy = async (id: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedId(id)
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1800)
    } catch {
      // ignore clipboard permission error
    }
  }

  const pendingApprovals = approvals.filter((a) => a.status === 'pending')

  return (
    <div className="flex h-screen bg-[#F8F8FA] text-zinc-900">
      {/* Left Sidebar: Demo Buyer Switcher & Conversations */}
      <aside className="hidden w-72 shrink-0 flex-col border-r border-zinc-200/80 bg-white md:flex">
        <div className="flex items-center justify-between border-b border-zinc-200/80 px-4 py-3.5">
          <div className="flex items-center gap-2.5">
            <img src="/icons/chat.svg" alt="RelayDesk" className="h-8 w-8" />
            <div>
              <div className="text-sm font-semibold tracking-tight text-zinc-900">RelayDesk</div>
              <div className="text-[11px] text-zinc-500">智能售后服务中心</div>
            </div>
          </div>
          {import.meta.env.VITE_APP_MODE !== 'visitor' && (
            <Link
              to="/desk"
              className="rounded-lg border border-zinc-200 bg-zinc-50/70 px-2.5 py-1 text-xs font-medium text-zinc-600 transition-colors hover:border-zinc-300 hover:bg-zinc-100 hover:text-zinc-900"
            >
              坐席台
            </Link>
          )}
        </div>

        {/* Demo Buyer Switcher */}
        <div className="border-b border-zinc-200/80 p-3">
          <div className="mb-2 px-1 text-[11px] font-medium text-zinc-400">演示买家身份切换</div>
          <div className="space-y-1.5">
            {buyers.map((b) => {
              const active = visitor?.external_id === b.external_id
              return (
                <button
                  key={b.external_id}
                  type="button"
                  onClick={() => void switchBuyer(b.external_id, b.display_name)}
                  className={cn(
                    'w-full rounded-xl border p-2.5 text-left transition-all',
                    active
                      ? 'border-indigo-200 bg-indigo-50/60 shadow-2xs'
                      : 'border-zinc-200/80 bg-white hover:border-zinc-300 hover:bg-zinc-50/70',
                  )}
                >
                  <div className="flex items-center justify-between text-xs font-medium text-zinc-900">
                    <span>{b.display_name}</span>
                    {active && <span className="rounded-full bg-indigo-100 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-700">当前</span>}
                  </div>
                  <p className="mt-0.5 line-clamp-2 text-[11px] leading-relaxed text-zinc-500">
                    {b.description}
                  </p>
                </button>
              )
            })}
          </div>
        </div>

        {/* Visitor Conversations */}
        <div className="flex flex-1 flex-col overflow-hidden p-3">
          <div className="mb-2 flex items-center justify-between px-1">
            <span className="text-[11px] font-medium text-zinc-400">我的会话</span>
            <button
              type="button"
              onClick={() => void handleNewConversation()}
              className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1 text-xs font-medium text-white transition-colors hover:bg-zinc-800"
            >
              <MessageSquarePlus className="h-3.5 w-3.5" />
              新咨询
            </button>
          </div>
          <div className="flex-1 space-y-1 overflow-y-auto">
            {conversations.map((c) => (
              <button
                key={c.id}
                type="button"
                onClick={() => token && void loadConversationDetail(token, c.id)}
                className={cn(
                  'flex w-full items-center justify-between rounded-xl px-2.5 py-2 text-left text-xs transition-colors',
                  activeConv?.id === c.id
                    ? 'bg-zinc-100 font-medium text-zinc-900'
                    : 'text-zinc-600 hover:bg-zinc-50',
                )}
              >
                <span className="truncate font-mono text-[11px]">#{c.id.slice(0, 8)}</span>
                <StatusBadge status={c.status} />
              </button>
            ))}
          </div>
        </div>
      </aside>

      {/* Main Chat Pane */}
      <main className="flex min-w-0 flex-1 flex-col bg-[#F8F8FA]">
        <header className="flex items-center justify-between border-b border-zinc-200/80 bg-white/90 px-6 py-3 backdrop-blur-xs">
          <div className="flex items-center gap-3">
            <h1 className="text-sm font-semibold tracking-tight text-zinc-900">
              {visitor ? `${visitor.name} 的售后咨询` : '售后客服对话'}
            </h1>
            {activeConv && <StatusBadge status={activeConv.status} />}
          </div>
          <div className="flex items-center gap-2 text-[11px] text-zinc-400">
            <span className="inline-flex items-center gap-1.5 rounded-full bg-zinc-100 px-2.5 py-0.5 text-zinc-500">
              <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
              7×24h 在线 · 订单与售后直连
            </span>
          </div>
        </header>

        {/* Message Feed */}
        <div className="flex-1 overflow-y-auto px-4 py-7 sm:px-8">
          <div className="mx-auto max-w-3xl space-y-5">
            {messages.length === 0 && !streamingText && (
              <div className="mx-auto max-w-xl pt-6 pb-2">
                <div className="flex flex-col items-center text-center">
                  <img src="/icons/chat.svg" alt="RelayDesk" className="h-14 w-14 drop-shadow-xs" />
                  <h2 className="mt-4 text-xl font-semibold tracking-tight text-zinc-900">
                    您好，有什么可以帮您？
                  </h2>
                  <p className="mt-1.5 max-w-md text-sm leading-relaxed text-zinc-500">
                    {proactive?.greeting ??
                      '我可以帮您实时核查订单与物流、解答退换货与运费险政策、办理限额内退款确认，或随时为您转接人工坐席。'}
                  </p>
                </div>

                {/* Hairline Starter Prompt List */}
                <div className="mt-7 overflow-hidden rounded-2xl border border-zinc-200/80 bg-white shadow-2xs">
                  {(proactive?.prompts?.length
                    ? proactive.prompts
                    : QUICK_PROMPTS.map((q) => ({ label: q, prompt: q, kind: 'policy' as const }))
                  ).map((item) => (
                    <button
                      key={item.label}
                      type="button"
                      onClick={() => void handleSend(item.prompt)}
                      className="starter-row group flex w-full items-center justify-between px-4 py-3 text-left text-sm text-zinc-600 hover:bg-zinc-50 hover:text-zinc-900"
                    >
                      <span className="truncate">{item.label}</span>
                      <span className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-indigo-600 opacity-0 transition-all group-hover:translate-x-0 group-hover:opacity-100 -translate-x-1">
                        发送
                        <ArrowRight className="h-3.5 w-3.5" />
                      </span>
                    </button>
                  ))}
                </div>
              </div>
            )}

            {messages.map((m) => {
              const isVisitor = m.role === 'visitor'
              const isSystem = m.role === 'system'
              const isOperator = m.role === 'operator'
              if (isSystem) {
                return (
                  <div key={m.id} className="flex justify-center">
                    <div className="rounded-full border border-zinc-200/80 bg-white px-3.5 py-1 text-xs text-zinc-500">
                      {m.content}
                    </div>
                  </div>
                )
              }
              return (
                <div
                  key={m.id}
                  className={cn('flex gap-3', isVisitor ? 'justify-end' : 'justify-start')}
                >
                  {!isVisitor && (
                    <div
                      className={cn(
                        'mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full shadow-2xs',
                        isOperator
                          ? 'bg-zinc-900 text-white'
                          : 'bg-indigo-600 text-white',
                      )}
                    >
                      {isOperator ? <Headphones className="h-4 w-4" /> : <Bot className="h-4 w-4" />}
                    </div>
                  )}
                  <div
                    className={cn(
                      'max-w-[84%] rounded-2xl px-4 py-3 text-sm leading-relaxed',
                      isVisitor
                        ? 'bg-zinc-900 text-white whitespace-pre-wrap shadow-2xs'
                        : isOperator
                          ? 'border border-zinc-200 bg-white text-zinc-900 shadow-2xs'
                          : 'border border-zinc-200/80 bg-white text-zinc-900 shadow-2xs',
                    )}
                  >
                    {isOperator && (
                      <div className="mb-1.5 inline-flex items-center gap-1 rounded-full bg-zinc-100 px-2 py-0.5 text-[10px] font-semibold text-zinc-700">
                        人工坐席回复
                      </div>
                    )}
                    {!isVisitor && !isOperator && (
                      <ExecutionTraceBlock
                        reasoning={m.metadata?.reasoning}
                        toolSteps={m.metadata?.tool_steps}
                      />
                    )}
                    {isVisitor ? (
                      <div className="space-y-2">
                        {m.metadata?.card && <OrderCard order={m.metadata.card} compact />}
                        <div>{m.content}</div>
                      </div>
                    ) : (
                      <>
                        {m.metadata?.fallback_rule && (
                          <div className="mb-2 inline-flex items-center gap-1 rounded-full bg-amber-50 px-2.5 py-0.5 text-[10px] font-medium text-amber-800">
                            自助降级引导 · {m.metadata.fallback_rule}
                          </div>
                        )}
                        <MarkdownBody content={m.content} />
                        {Array.isArray(m.metadata?.cards) && m.metadata.cards.length > 0 && (
                          <div className="mt-3 space-y-2">
                            {m.metadata.cards.map((card) => (
                              <OrderCard key={card.order_id} order={card} compact />
                            ))}
                          </div>
                        )}
                        {Array.isArray(m.metadata?.menu_options) && m.metadata.menu_options.length > 0 && (
                          <div className="mt-3 flex flex-wrap gap-1.5">
                            {m.metadata.menu_options.map((opt) => (
                              <button
                                key={opt}
                                type="button"
                                onClick={() => void handleSend(opt)}
                                className="rounded-full border border-indigo-200 bg-indigo-50/70 px-3 py-1 text-xs font-medium text-indigo-700 transition-colors hover:bg-indigo-100"
                              >
                                {opt}
                              </button>
                            ))}
                          </div>
                        )}
                      </>
                    )}
                    {!isVisitor && !isOperator && (
                      <CitationPills
                        citations={m.metadata?.citations}
                        onSelect={setActiveCitation}
                      />
                    )}
                    <div className="mt-2 flex items-center justify-between gap-3">
                      <span className={cn('text-[10px]', isVisitor ? 'text-zinc-400' : 'text-zinc-400')}>
                        {formatTime(m.created_at)}
                      </span>
                      {!isVisitor && !isOperator && !m.id.startsWith('tmp-') && (
                        <div className="flex items-center gap-1">
                          <button
                            type="button"
                            title="复制回复"
                            onClick={() => void handleCopy(m.id, m.content)}
                            className="rounded-md p-1 text-zinc-400 transition-colors hover:bg-zinc-100 hover:text-zinc-700"
                          >
                            {copiedId === m.id ? (
                              <Check className="h-3.5 w-3.5 text-emerald-600" />
                            ) : (
                              <Copy className="h-3.5 w-3.5" />
                            )}
                          </button>
                          <button
                            type="button"
                            title="有帮助"
                            onClick={() => void handleMessageFeedback(m.id, 'up')}
                            className={cn(
                              'rounded-md p-1 transition-colors',
                              feedbackMap[m.id] === 'up'
                                ? 'bg-indigo-50 text-indigo-600'
                                : 'text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700',
                            )}
                          >
                            <ThumbsUp className="h-3.5 w-3.5" />
                          </button>
                          <button
                            type="button"
                            title="需改进"
                            onClick={() =>
                              setDownvoteTarget((cur) => (cur === m.id ? null : m.id))
                            }
                            className={cn(
                              'rounded-md p-1 transition-colors',
                              feedbackMap[m.id] === 'down'
                                ? 'bg-rose-50 text-rose-600'
                                : 'text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700',
                            )}
                          >
                            <ThumbsDown className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      )}
                    </div>
                    {downvoteTarget === m.id && (
                      <div className="mt-2 flex flex-wrap items-center gap-1.5 border-t border-zinc-100 pt-2">
                        <span className="text-[11px] text-zinc-500">选择原因：</span>
                        {['政策不够详细', '未解决问题', '信息有误'].map((reason) => (
                          <button
                            key={reason}
                            type="button"
                            onClick={() => void handleMessageFeedback(m.id, 'down', reason)}
                            className="rounded-full border border-rose-200 bg-rose-50 px-2.5 py-0.5 text-[11px] text-rose-700 hover:bg-rose-100"
                          >
                            {reason}
                          </button>
                        ))}
                      </div>
                    )}
                  </div>
                  {isVisitor && (
                    <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-zinc-200 text-zinc-700">
                      <User className="h-4 w-4" />
                    </div>
                  )}
                </div>
              )
            })}

            {/* Semantic Tool Progress Pill */}
            {activeTool && (
              <div className="flex items-center gap-2 pl-11">
                <span className="inline-flex items-center gap-1.5 rounded-full border border-indigo-200 bg-indigo-50 px-3 py-1 text-xs font-medium text-indigo-700">
                  <Wrench className="h-3.5 w-3.5 animate-spin" />
                  {activeTool}
                </span>
              </div>
            )}

            {/* Live Thinking / Reasoning Indicator */}
            {sending && !streamingText && !activeTool && (
              <div className="flex gap-3">
                <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-indigo-600 text-white">
                  <Bot className="h-4 w-4" />
                </div>
                <div className="max-w-[78%] rounded-2xl border border-zinc-200/80 bg-white px-4 py-3 text-xs text-zinc-500 shadow-2xs">
                  <div className="flex items-center gap-2 font-medium text-indigo-700">
                    <span className="h-2 w-2 animate-pulse rounded-full bg-indigo-600" />
                    正在思考并核对政策...
                  </div>
                  {streamingReasoning && (
                    <p className="mt-1.5 line-clamp-4 whitespace-pre-wrap text-[11px] leading-relaxed text-zinc-400">
                      {streamingReasoning}
                    </p>
                  )}
                </div>
              </div>
            )}

            {/* Streaming Assistant Bubble */}
            {streamingText && (
              <div className="flex gap-3">
                <div className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-indigo-600 text-white">
                  <Bot className="h-4 w-4" />
                </div>
                <div className="max-w-[84%] rounded-2xl border border-zinc-200/80 bg-white px-4 py-3 text-sm leading-relaxed text-zinc-900 shadow-2xs">
                  <ExecutionTraceBlock
                    reasoning={streamingReasoning}
                    toolSteps={streamingTools}
                  />
                  <MarkdownBody content={streamingText} />
                  <span className="ml-0.5 inline-block h-4 w-1.5 animate-pulse rounded-xs bg-indigo-600 align-middle" />
                  {streamingCards.length > 0 && (
                    <div className="mt-3 space-y-2">
                      {streamingCards.map((card) => (
                        <OrderCard key={card.order_id} order={card} compact />
                      ))}
                    </div>
                  )}
                  <CitationPills citations={citations} onSelect={setActiveCitation} />
                </div>
              </div>
            )}

            {/* Policy Citations (while thinking before first text token) */}
            {!streamingText && citations.length > 0 && (
              <div className="pl-11">
                <CitationPills citations={citations} onSelect={setActiveCitation} />
              </div>
            )}

            {/* Inline Two-Tier Confirmation / Approval Cards */}
            {pendingApprovals.map((app) => (
              <div
                key={app.id}
                className="ml-11 rounded-2xl border border-amber-300/80 bg-amber-50/70 p-4"
              >
                <div className="flex items-center gap-2 text-xs font-semibold text-amber-900">
                  <ShieldAlert className="h-4 w-4 text-amber-600" />
                  {app.kind === 'confirmation'
                    ? '请确认操作（限额内自助确认）'
                    : '已提交人工坐席审批（超限额操作）'}
                </div>
                <p className="mt-1 text-sm text-amber-950">{app.summary}</p>
                {app.kind === 'confirmation' ? (
                  <div className="mt-3 flex gap-2">
                    <button
                      type="button"
                      onClick={() => void handleConfirm(app.id, true)}
                      className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-zinc-800"
                    >
                      确认执行
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleConfirm(app.id, false)}
                      className="rounded-lg border border-zinc-300 bg-white px-3.5 py-1.5 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
                    >
                      取消
                    </button>
                  </div>
                ) : (
                  <p className="mt-2 text-xs text-amber-800">
                    该金额超过 ¥500 自动审批上限，已推送至人工坐席审批队列，请稍候。
                  </p>
                )}
              </div>
            ))}

            {/* 1-Click CSAT Rating when Resolved */}
            {activeConv?.status === 'resolved' && (
              <div className="mx-auto max-w-md rounded-2xl border border-zinc-200 bg-white p-4 text-center shadow-2xs">
                {csatSubmitted ? (
                  <div className="flex items-center justify-center gap-1.5 text-sm font-medium text-emerald-700">
                    <CheckCircle2 className="h-4 w-4" />
                    感谢您的评价！
                  </div>
                ) : (
                  <>
                    <div className="text-xs font-medium text-zinc-800">
                      本次服务已结束，请为本次体验评分
                    </div>
                    <div className="mt-2.5 flex justify-center gap-2">
                      {[1, 2, 3, 4, 5].map((score) => (
                        <button
                          key={score}
                          type="button"
                          onClick={() => void handleCSAT(score)}
                          className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 bg-zinc-50 px-2.5 py-1 text-xs font-medium text-zinc-700 hover:border-indigo-300 hover:bg-indigo-50 hover:text-indigo-700"
                        >
                          <Star className="h-3.5 w-3.5 fill-amber-400 text-amber-400" />
                          {score}
                        </button>
                      ))}
                    </div>
                  </>
                )}
              </div>
            )}

            {errorMsg && (
              <div className="rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-xs text-rose-700">
                {errorMsg}
              </div>
            )}
            <div ref={feedEndRef} />
          </div>
        </div>

        {/* Floating Elevated Composer + Proactive Bar + Order Picker */}
        <div className="relative px-4 pt-2 pb-4 sm:px-8">
          {/* Self-Service Order Picker Popover */}
          {orderPickerOpen && (
            <div className="mx-auto mb-3 max-w-3xl rounded-2xl border border-zinc-200/90 bg-white p-3.5 shadow-md">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-2 text-xs font-semibold text-zinc-800">
                  <Package className="h-4 w-4 text-indigo-600" />
                  选择要咨询的订单（点击发送订单卡片）
                </div>
                <button
                  type="button"
                  onClick={() => setOrderPickerOpen(false)}
                  className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
              <div className="mt-2.5 flex gap-1.5">
                {(orderTabs.length
                  ? orderTabs
                  : [
                      { id: 'all', label: '全部订单' },
                      { id: 'in_transit', label: '运输中' },
                      { id: 'delivered', label: '已签收' },
                      { id: 'after_sales', label: '售后中' },
                    ]
                ).map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    onClick={() => void handleLoadOrderTab(t.id)}
                    className={cn(
                      'rounded-full px-3 py-1 text-[11px] font-medium transition-colors',
                      orderTab === t.id
                        ? 'bg-zinc-900 text-white'
                        : 'bg-zinc-100 text-zinc-600 hover:bg-zinc-200',
                    )}
                  >
                    {t.label}
                  </button>
                ))}
              </div>
              <div className="mt-3 grid gap-2.5 sm:grid-cols-2">
                {visitorOrders.length === 0 ? (
                  <div className="col-span-2 py-4 text-center text-xs text-zinc-400">
                    该分类下暂无订单
                  </div>
                ) : (
                  visitorOrders.map((ord) => (
                    <OrderCard
                      key={ord.order_id}
                      order={ord}
                      compact
                      onSelect={(o) => void handleSend(undefined, o)}
                    />
                  ))
                )}
              </div>
            </div>
          )}

          {/* Contextual Proactive Quick Chips */}
          {messages.length > 0 && proactive?.prompts?.length ? (
            <div className="mx-auto mb-2.5 flex max-w-3xl gap-1.5 overflow-x-auto pb-0.5">
              {proactive.prompts.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  disabled={sending}
                  onClick={() => void handleSend(item.prompt)}
                  className="shrink-0 rounded-full border border-zinc-200/90 bg-white px-3 py-1 text-[11px] font-medium text-zinc-600 shadow-2xs transition-colors hover:border-indigo-300 hover:bg-indigo-50/70 hover:text-indigo-700 disabled:opacity-40"
                >
                  {item.label}
                </button>
              ))}
            </div>
          ) : null}

          <div className="composer-shell mx-auto max-w-3xl rounded-2xl border border-zinc-200/90 bg-white p-2.5 transition-all focus-within:border-indigo-400 focus-within:ring-2 focus-within:ring-indigo-100">
            <textarea
              rows={2}
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  void handleSend()
                }
              }}
              placeholder="输入您的问题，例如：查订单 ORD-10086、退货运费险怎么赔、转人工..."
              className="w-full resize-none bg-transparent px-2 py-1 text-sm text-zinc-900 placeholder:text-zinc-400 focus:outline-none"
            />
            <div className="mt-1.5 flex items-center justify-between border-t border-zinc-100 pt-2">
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => setOrderPickerOpen((v) => !v)}
                  title="选择我的订单发送卡片"
                  className={cn(
                    'inline-flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-medium transition-colors',
                    orderPickerOpen
                      ? 'border-indigo-300 bg-indigo-50 text-indigo-700'
                      : 'border-zinc-200 bg-zinc-50/80 text-zinc-700 hover:bg-zinc-100',
                  )}
                >
                  <Package className="h-3.5 w-3.5 text-indigo-600" />
                  <span>我的订单</span>
                </button>
                <span className="hidden text-[11px] text-zinc-400 sm:inline">
                  Enter 发送 · Shift+Enter 换行
                </span>
              </div>
              <button
                type="button"
                disabled={sending || !input.trim()}
                onClick={() => void handleSend()}
                className="inline-flex h-8 items-center gap-1.5 rounded-xl bg-zinc-900 px-3.5 text-xs font-medium text-white transition-colors hover:bg-zinc-800 disabled:opacity-35"
              >
                <Send className="h-3.5 w-3.5" />
                发送
              </button>
            </div>
          </div>
        </div>
      </main>

      {/* Citation Source Preview Drawer */}
      {activeCitation && (
        <aside className="flex w-80 shrink-0 flex-col border-l border-zinc-200/80 bg-white">
          <div className="flex items-center justify-between border-b border-zinc-200/80 px-4 py-3">
            <div>
              <div className="text-xs font-semibold text-zinc-900">{activeCitation.title}</div>
              <div className="font-mono text-[10px] text-zinc-400 tabular-nums">
                相关度 {activeCitation.score.toFixed(2)}
              </div>
            </div>
            <button
              type="button"
              onClick={() => setActiveCitation(null)}
              className="rounded-lg p-1 text-zinc-400 hover:bg-zinc-100 hover:text-zinc-700"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <div className="flex-1 overflow-y-auto p-4">
            {activeCitation.excerpt ? (
              <MarkdownBody content={activeCitation.excerpt} />
            ) : (
              <p className="text-xs text-zinc-500">暂无原文摘录</p>
            )}
          </div>
        </aside>
      )}
    </div>
  )
}
