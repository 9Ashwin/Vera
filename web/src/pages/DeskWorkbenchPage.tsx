import { useCallback, useEffect, useState } from 'react'
import { Link, useOutletContext } from 'react-router-dom'
import {
  AlertTriangle,
  Bot,
  Brain,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ClipboardList,
  Database,
  Headphones,
  Loader2,
  Lock,
  Package,
  Plus,
  RotateCcw,
  Send,
  Sparkles,
  Trash2,
  User,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type {
  AssistSuggestion,
  ChatMessage,
  Conversation,
  CRMProfileResponse,
  HandoffPackage,
  Principal,
  ToolExecutionRecord,
  UploadedAttachment,
  VisitorMemory,
} from '@/lib/types'
import { cn, formatTime, StatusBadge } from '@/components/ui'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { OrderCard } from '@/components/OrderCard'

interface DeskContext {
  token: string
  operator: Principal | null
}

const CANNED_REPLIES = [
  '您好，人工坐席已接手处理，正在为您核实单据。',
  '已为您加急联系物流核查，结果将在 2 小时内同步您。',
  '您的退款审批已通过，款项将在 1-3 个工作日原路退回。',
]

export function DeskWorkbenchPage() {
  const { token } = useOutletContext<DeskContext>()
  const [filter, setFilter] = useState<string>('')
  const [conversations, setConversations] = useState<Conversation[]>([])
  const [activeId, setActiveId] = useState<string>('')
  const [activeConv, setActiveConv] = useState<Conversation | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [handoffPkg, setHandoffPkg] = useState<HandoffPackage | null>(null)
  const [toolTrace, setToolTrace] = useState<ToolExecutionRecord[]>([])
  const [crm, setCrm] = useState<CRMProfileResponse | null>(null)
  const [rightTab, setRightTab] = useState<'copilot' | 'crm' | 'context'>('copilot')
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
  const [newMemCat, setNewMemCat] = useState<VisitorMemory['category']>('preference')
  const [newMemText, setNewMemText] = useState('')
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)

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
      const [detail, trace, crmData, memList] = await Promise.all([
        deskApi.getConversation(token, convId),
        deskApi.listToolExecutions(token, convId),
        deskApi.getConversationCRM(token, convId).catch(() => null),
        deskApi.listConversationMemories(token, convId).catch(() => []),
      ])
      setActiveConv(detail.conversation)
      setMessages(detail.messages ?? [])
      setHandoffPkg(detail.handoff_package ?? null)
      setToolTrace(trace)
      setCrm(crmData)
      setMemories(memList)
    },
    [token],
  )

  const handleGenerateAssist = async () => {
    if (!token || !activeId || assistLoading) return
    setAssistLoading(true)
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

  return (
    <div className="grid h-full min-h-0 grid-cols-12 overflow-hidden">
      {/* Col 1: Conversation Queue */}
      <section className="col-span-3 flex min-h-0 flex-col overflow-hidden border-r border-slate-200 bg-white">
        <div className="border-b border-slate-200 px-4 py-3">
          <h2 className="text-sm font-semibold text-slate-900">会话队列</h2>
          <div className="mt-2.5 flex flex-wrap gap-1">
            {[
              { id: '', label: '全部' },
              { id: 'human_handling', label: '人工处理' },
              { id: 'awaiting_approval', label: '待审批' },
              { id: 'ai_handling', label: 'AI 接待' },
              { id: 'resolved', label: '已解决' },
            ].map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setFilter(tab.id)}
                className={cn(
                  'rounded-md px-2 py-1 text-[11px] font-medium transition-colors',
                  filter === tab.id
                    ? 'bg-slate-900 text-white'
                    : 'bg-slate-100 text-slate-600 hover:bg-slate-200',
                )}
              >
                {tab.label}
              </button>
            ))}
          </div>
        </div>
        <div className="flex-1 divide-y divide-slate-100 overflow-y-auto">
          {conversations.length === 0 && (
            <div className="p-6 text-center text-xs text-slate-400">暂无会话</div>
          )}
          {conversations.map((c) => (
            <button
              key={c.id}
              type="button"
              onClick={() => setActiveId(c.id)}
              className={cn(
                'w-full px-4 py-3 text-left transition-colors',
                activeId === c.id ? 'bg-indigo-50/60' : 'hover:bg-slate-50',
              )}
            >
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-xs font-semibold text-slate-900">
                  {c.visitor_display_name || c.visitor_external_id || c.id.slice(0, 8)}
                </span>
                <span className="text-[11px] text-slate-400 tabular-nums">
                  {formatTime(c.updated_at)}
                </span>
              </div>
              <div className="mt-1.5 flex items-center justify-between gap-1.5">
                <div className="flex items-center gap-1.5">
                  <span className="font-mono text-[11px] text-slate-400">#{c.id.slice(0, 8)}</span>
                  <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium text-zinc-600">
                    {channelBadgeLabel(c.channel_kind)}
                  </span>
                </div>
                <StatusBadge status={c.status} />
              </div>
            </button>
          ))}
        </div>
      </section>

      {/* Col 2: Conversation Timeline & Public/Internal Composer */}
      <section className="col-span-6 flex min-h-0 flex-col overflow-hidden bg-slate-50">
        {activeConv ? (
          <>
            <header className="flex items-center justify-between border-b border-slate-200 bg-white px-5 py-3">
              <div className="flex items-center gap-2.5">
                <span className="font-mono text-xs font-semibold text-slate-700">
                  #{activeConv.id.slice(0, 8)}
                </span>
                <StatusBadge status={activeConv.status} />
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  disabled={assistLoading}
                  onClick={() => void handleGenerateAssist()}
                  className="inline-flex items-center gap-1 rounded-lg border border-indigo-200 bg-indigo-50 px-2.5 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-100 disabled:opacity-50"
                >
                  {assistLoading ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <Sparkles className="h-3.5 w-3.5" />
                  )}
                  AI 辅助
                </button>
                <button
                  type="button"
                  onClick={handleOpenTicketModal}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  <ClipboardList className="h-3.5 w-3.5" />
                  转工单
                </button>
                {activeConv.status !== 'human_handling' && activeConv.status !== 'resolved' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('claim')}
                    className="inline-flex items-center gap-1 rounded-lg bg-blue-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-blue-700"
                  >
                    <Headphones className="h-3.5 w-3.5" />
                    接管会话
                  </button>
                )}
                {activeConv.status === 'human_handling' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('return')}
                    className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    <RotateCcw className="h-3.5 w-3.5" />
                    交回 AI
                  </button>
                )}
                {activeConv.status !== 'resolved' && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void handleAction('resolve')}
                    className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700"
                  >
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    标记解决
                  </button>
                )}
              </div>
            </header>

            <div className="flex-1 space-y-3 overflow-y-auto p-5">
              {messages.map((m) => {
                const isInternal = (m.metadata as { visibility?: string })?.visibility === 'internal'
                if (isInternal) {
                  return (
                    <div
                      key={m.id}
                      className="rounded-xl border border-amber-300 bg-amber-50 px-4 py-2.5 text-xs text-amber-950"
                    >
                      <div className="mb-1 flex items-center gap-1.5 font-semibold text-amber-800">
                        <Lock className="h-3 w-3" />
                        内部备注（仅坐席可见） · {formatTime(m.created_at)}
                      </div>
                      <div className="whitespace-pre-wrap">{m.content}</div>
                    </div>
                  )
                }
                const isVisitor = m.role === 'visitor'
                return (
                  <div
                    key={m.id}
                    className={cn('flex gap-2.5', isVisitor ? 'justify-start' : 'justify-end')}
                  >
                    {isVisitor && (
                      <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-slate-200 text-slate-700">
                        <User className="h-3.5 w-3.5" />
                      </div>
                    )}
                    <div
                      className={cn(
                        'max-w-[78%] rounded-2xl px-4 py-2.5 text-sm',
                        isVisitor
                          ? 'border border-zinc-200/90 bg-white text-zinc-900 shadow-2xs'
                          : m.role === 'operator'
                            ? 'bg-zinc-900 text-white'
                            : 'border border-indigo-200/70 bg-indigo-50/70 text-zinc-900',
                      )}
                    >
                      <div className={cn('mb-1 text-[10px]', m.role === 'operator' ? 'text-zinc-300' : 'text-zinc-400')}>
                        {isVisitor ? '访客' : m.role === 'operator' ? '人工坐席' : 'AI 助手'} ·{' '}
                        {formatTime(m.created_at)}
                      </div>
                      {isVisitor ? (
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
                                    className="overflow-hidden rounded-xl border border-zinc-200"
                                  >
                                    <img
                                      src={att.url}
                                      alt={att.filename}
                                      className="h-24 w-24 object-cover transition hover:scale-105"
                                    />
                                  </button>
                                ))}
                              </div>
                              {(m.metadata.attachments as UploadedAttachment[]).map(
                                (att) =>
                                  att.analysis_text && (
                                    <div
                                      key={`${att.id}-note`}
                                      className="rounded-lg bg-indigo-50/70 px-2.5 py-1.5 text-[11px] text-indigo-900"
                                    >
                                      图片识别摘要：{att.analysis_text}
                                    </div>
                                  ),
                              )}
                            </div>
                          )}
                          <div className="whitespace-pre-wrap">{m.content}</div>
                        </div>
                      ) : (
                        <div className="space-y-2">
                          <MarkdownBody content={m.content} inverted={m.role === 'operator'} />
                          {Array.isArray(m.metadata?.cards) && m.metadata.cards.length > 0 && (
                            <div className="space-y-1.5 text-zinc-900">
                              {m.metadata.cards.map((card) => (
                                <OrderCard key={card.order_id} order={card} compact />
                              ))}
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                    {!isVisitor && (
                      <div
                        className={cn(
                          'flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-white',
                          m.role === 'operator' ? 'bg-zinc-900' : 'bg-indigo-600',
                        )}
                      >
                        {m.role === 'operator' ? (
                          <Headphones className="h-3.5 w-3.5" />
                        ) : (
                          <Bot className="h-3.5 w-3.5" />
                        )}
                      </div>
                    )}
                  </div>
                )
              })}
            </div>

            {/* Public Reply vs Private Internal Note Composer */}
            <div
              className={cn(
                'border-t p-4 transition-colors',
                visibility === 'internal'
                  ? 'border-amber-300 bg-amber-50/90'
                  : 'border-slate-200 bg-white',
              )}
            >
              <div className="mb-2 flex items-center justify-between">
                <div className="flex gap-1">
                  <button
                    type="button"
                    onClick={() => setVisibility('public')}
                    className={cn(
                      'rounded-md px-2.5 py-1 text-xs font-medium',
                      visibility === 'public'
                        ? 'bg-slate-900 text-white'
                        : 'text-slate-600 hover:bg-slate-100',
                    )}
                  >
                    公开回复访客
                  </button>
                  <button
                    type="button"
                    onClick={() => setVisibility('internal')}
                    className={cn(
                      'inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-medium',
                      visibility === 'internal'
                        ? 'bg-amber-600 text-white'
                        : 'text-amber-800 hover:bg-amber-100',
                    )}
                  >
                    <Lock className="h-3 w-3" />
                    内部备注
                  </button>
                </div>
                <div className="flex gap-1">
                  {CANNED_REPLIES.map((tpl, idx) => (
                    <button
                      key={idx}
                      type="button"
                      onClick={() => setComposer(tpl)}
                      className="rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:border-indigo-600 hover:text-indigo-600"
                    >
                      快捷回复 {idx + 1}
                    </button>
                  ))}
                </div>
              </div>
              <div className="flex gap-2">
                <textarea
                  rows={2}
                  value={composer}
                  onChange={(e) => setComposer(e.target.value)}
                  placeholder={
                    visibility === 'internal'
                      ? '输入仅坐席可见的内部协同备注（不会推送给访客）...'
                      : '输入回复内容发送给访客...'
                  }
                  className={cn(
                    'flex-1 resize-none rounded-xl border px-3 py-2 text-sm focus:outline-none',
                    visibility === 'internal'
                      ? 'border-amber-300 bg-white focus:border-amber-500'
                      : 'border-slate-300 bg-slate-50 focus:border-indigo-600 focus:bg-white',
                  )}
                />
                <button
                  type="button"
                  disabled={busy || !composer.trim()}
                  onClick={() => void handleReply()}
                  className={cn(
                    'inline-flex items-center gap-1.5 self-end rounded-xl px-4 py-2.5 text-xs font-medium text-white disabled:opacity-40',
                    visibility === 'internal'
                      ? 'bg-amber-600 hover:bg-amber-700'
                      : 'bg-zinc-900 hover:bg-zinc-800',
                  )}
                >
                  <Send className="h-3.5 w-3.5" />
                  {visibility === 'internal' ? '记录备注' : '发送'}
                </button>
              </div>
            </div>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center text-sm text-slate-400">
            从左侧选择一条会话开始处理
          </div>
        )}
      </section>

      {/* Col 3: Tabbed Right Inspector (Copilot / CRM & Orders / Context & Ledger) */}
      <aside className="col-span-3 flex min-h-0 flex-col overflow-hidden border-l border-slate-200 bg-white">
        <div className="flex border-b border-slate-200 px-2 pt-2">
          {[
            { id: 'copilot' as const, label: 'AI 辅助' },
            { id: 'crm' as const, label: '客户与订单' },
            { id: 'context' as const, label: '交接与账本' },
          ].map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setRightTab(t.id)}
              className={cn(
                'flex-1 border-b-2 pb-2 text-xs font-medium transition-colors',
                rightTab === t.id
                  ? 'border-indigo-600 text-indigo-700'
                  : 'border-transparent text-slate-500 hover:text-slate-800',
              )}
            >
              {t.label}
            </button>
          ))}
        </div>

        {ticketNotice && (
          <div className="mx-3 mt-3 flex items-center justify-between rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-800">
            <span>{ticketNotice}</span>
            <Link to="/desk/tickets" className="font-semibold underline">
              查看工单
            </Link>
          </div>
        )}

        <div className="flex-1 space-y-4 overflow-y-auto p-4">
          {rightTab === 'copilot' && (
            <div className="space-y-3">
              <div className="flex items-center justify-between">
                <h3 className="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
                  <Sparkles className="h-3.5 w-3.5 text-indigo-600" />
                  智能回复助手（仅推荐，不自动发送）
                </h3>
                <button
                  type="button"
                  disabled={!activeId || assistLoading}
                  onClick={() => void handleGenerateAssist()}
                  className="inline-flex items-center gap-1 rounded-md bg-zinc-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                >
                  {assistLoading ? <Loader2 className="h-3 w-3 animate-spin" /> : null}
                  {assist ? '重新生成' : '生成推荐回复'}
                </button>
              </div>

              {assist ? (
                <div className="space-y-3">
                  <div className="rounded-xl border border-indigo-200 bg-indigo-50/50 p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-indigo-950">情况摘要</span>
                      <span
                        className={cn(
                          'rounded-full px-2 py-0.5 text-[10px] font-semibold',
                          assist.confidence === 'high'
                            ? 'bg-emerald-100 text-emerald-800'
                            : assist.confidence === 'medium'
                              ? 'bg-amber-100 text-amber-800'
                              : 'bg-slate-200 text-slate-700',
                        )}
                      >
                        置信度: {assist.confidence}
                      </span>
                    </div>
                    <p className="mt-1.5 leading-relaxed text-slate-700">{assist.summary}</p>
                  </div>

                  <div className="rounded-xl border border-slate-200 bg-white p-3 text-xs">
                    <div className="font-semibold text-slate-800">推荐回复草稿</div>
                    <p className="mt-1.5 whitespace-pre-wrap leading-relaxed text-slate-700">
                      {assist.suggested_reply}
                    </p>
                    <div className="mt-3 flex gap-2">
                      <button
                        type="button"
                        onClick={() => {
                          setVisibility('public')
                          setComposer(assist.suggested_reply)
                        }}
                        className="flex-1 rounded-lg border border-indigo-600 bg-white py-1.5 text-xs font-medium text-indigo-600 hover:bg-indigo-50"
                      >
                        填入输入框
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
                        className="flex-1 rounded-lg bg-zinc-900 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                      >
                        一键发送
                      </button>
                    </div>
                  </div>

                  {assist.recommended_actions?.length > 0 && (
                    <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs">
                      <div className="font-semibold text-slate-800">建议下一步操作</div>
                      <ul className="mt-1.5 list-disc space-y-1 pl-4 text-slate-700">
                        {assist.recommended_actions.map((act, idx) => (
                          <li key={idx}>{act}</li>
                        ))}
                      </ul>
                    </div>
                  )}

                  {assist.citations?.length > 0 && (
                    <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs">
                      <div className="font-semibold text-slate-800">命中政策依据</div>
                      <div className="mt-1.5 space-y-2">
                        {assist.citations.map((c) => (
                          <div key={c.doc_id} className="rounded-lg border border-slate-200 bg-white p-2">
                            <div className="font-medium text-indigo-700">《{c.title}》</div>
                            <p className="mt-0.5 line-clamp-3 text-[11px] text-slate-600">
                              {c.excerpt}
                            </p>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              ) : (
                <div className="rounded-xl border border-dashed border-slate-200 p-4 text-center text-xs text-slate-500">
                  点击上方「生成推荐回复」，AI 将结合历史对话、客户订单与官方政策草拟回复（不会自动发给访客）。
                </div>
              )}
            </div>
          )}

          {rightTab === 'crm' && (
            <div className="space-y-4">
              {crm ? (
                <>
                  <div className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs">
                    <div className="flex items-center justify-between">
                      <span className="font-semibold text-slate-900">
                        {crm.visitor.display_name || crm.visitor.external_id}
                      </span>
                      <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-semibold text-amber-800">
                        {crm.visitor.tier}
                      </span>
                    </div>
                    <div className="mt-1 font-mono text-[11px] text-slate-500">
                      UID: {crm.visitor.external_id} · 历史会话 {crm.visitor.conversation_count} 次
                    </div>
                    <div className="mt-2 flex flex-wrap gap-1">
                      {crm.visitor.tags.map((tag) => (
                        <span
                          key={tag}
                          className="rounded-md bg-white px-2 py-0.5 text-[10px] font-medium text-slate-600 ring-1 ring-slate-200"
                        >
                          {tag}
                        </span>
                      ))}
                    </div>
                  </div>

                  {/* Cross-session Visitor Long-Term Memory */}
                  <div className="rounded-xl border border-indigo-100 bg-indigo-50/30 p-3 text-xs">
                    <h4 className="mb-2 flex items-center gap-1.5 font-semibold text-slate-900">
                      <Brain className="h-3.5 w-3.5 text-indigo-600" />
                      客户长期记忆 ({memories.length})
                    </h4>
                    <div className="space-y-1.5">
                      {memories.length === 0 ? (
                        <p className="text-[11px] text-slate-400">
                          客户提供的邮箱、发票抬头、配送偏好等将自动沉淀在此，跨会话复用
                        </p>
                      ) : (
                        memories.map((mem) => (
                          <div
                            key={mem.id}
                            className="flex items-start justify-between gap-2 rounded-lg border border-indigo-100/80 bg-white px-2.5 py-1.5"
                          >
                            <div className="min-w-0">
                              <span className="mr-1.5 rounded bg-indigo-50 px-1.5 py-0.5 text-[10px] font-medium text-indigo-700">
                                {memoryCategoryLabel(mem.category)}
                              </span>
                              <span className="text-[11px] text-slate-700">{mem.content}</span>
                            </div>
                            <button
                              type="button"
                              onClick={async () => {
                                await deskApi.deleteVisitorMemory(token, mem.id)
                                if (activeId) await refreshDetail(activeId)
                              }}
                              className="shrink-0 text-slate-300 hover:text-rose-600"
                              title="删除记忆"
                            >
                              <Trash2 className="h-3 w-3" />
                            </button>
                          </div>
                        ))
                      )}
                    </div>
                    <form
                      onSubmit={async (e) => {
                        e.preventDefault()
                        if (!activeId || !newMemText.trim()) return
                        await deskApi.addConversationMemory(token, activeId, newMemCat, newMemText.trim())
                        setNewMemText('')
                        await refreshDetail(activeId)
                      }}
                      className="mt-2.5 flex gap-1"
                    >
                      <select
                        value={newMemCat}
                        onChange={(e) => setNewMemCat(e.target.value as VisitorMemory['category'])}
                        className="rounded-lg border border-slate-200 bg-white px-1.5 py-1 text-[11px]"
                      >
                        <option value="preference">偏好</option>
                        <option value="invoice">开票</option>
                        <option value="fact">事实</option>
                        <option value="risk">关注</option>
                      </select>
                      <input
                        value={newMemText}
                        onChange={(e) => setNewMemText(e.target.value)}
                        placeholder="添加客户备注记忆..."
                        className="min-w-0 flex-1 rounded-lg border border-slate-200 bg-white px-2 py-1 text-[11px]"
                      />
                      <button
                        type="submit"
                        disabled={!newMemText.trim()}
                        className="rounded-lg bg-zinc-900 px-2 py-1 text-[11px] font-medium text-white disabled:opacity-40"
                      >
                        <Plus className="h-3 w-3" />
                      </button>
                    </form>
                  </div>

                  <div>
                    <h4 className="mb-2 flex items-center gap-1.5 text-xs font-semibold text-slate-900">
                      <Package className="h-3.5 w-3.5 text-indigo-600" />
                      客户订单 ({crm.orders?.length ?? 0})
                    </h4>
                    <div className="space-y-2">
                      {crm.orders?.length ? (
                        crm.orders.map((ord) => <OrderCard key={ord.order_id} order={ord} compact />)
                      ) : (
                        <div className="rounded-lg border border-dashed border-slate-200 p-3 text-xs text-slate-400">
                          暂无关联订单
                        </div>
                      )}
                    </div>
                  </div>

                  <div>
                    <div className="mb-2 flex items-center justify-between">
                      <h4 className="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
                        <ClipboardList className="h-3.5 w-3.5 text-indigo-600" />
                        关联工单 ({crm.tickets?.length ?? 0})
                      </h4>
                      <Link to="/desk/tickets" className="text-[11px] font-medium text-indigo-600 hover:underline">
                        工单台 →
                      </Link>
                    </div>
                    <div className="space-y-1.5">
                      {crm.tickets?.length ? (
                        crm.tickets.map((t) => (
                          <Link
                            key={t.id}
                            to="/desk/tickets"
                            className="block rounded-lg border border-slate-200 bg-white p-2.5 text-xs hover:border-indigo-400"
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="truncate font-medium text-slate-800">{t.title}</span>
                              <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-600">
                                {t.status}
                              </span>
                            </div>
                          </Link>
                        ))
                      ) : (
                        <div className="rounded-lg border border-dashed border-slate-200 p-3 text-xs text-slate-400">
                          暂无关联工单
                        </div>
                      )}
                    </div>
                  </div>
                </>
              ) : (
                <div className="rounded-xl border border-dashed border-slate-200 p-4 text-center text-xs text-slate-400">
                  请选择一条会话查看客户画像与订单
                </div>
              )}
            </div>
          )}

          {rightTab === 'context' && (
            <>
              <div>
                <h3 className="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
                  <AlertTriangle className="h-3.5 w-3.5 text-amber-600" />
                  Handoff Package（交接摘要包）
                </h3>
                {handoffPkg ? (
                  <div className="mt-2.5 space-y-2.5 rounded-xl border border-amber-200 bg-amber-50/50 p-3 text-xs">
                    <div>
                      <div className="text-[11px] text-slate-500">触发原因</div>
                      <div className="font-mono font-medium text-amber-900">{handoffPkg.reason}</div>
                    </div>
                    <div>
                      <div className="text-[11px] text-slate-500">访客意图</div>
                      <div className="text-slate-800">{handoffPkg.intent || '—'}</div>
                    </div>
                    <div>
                      <div className="text-[11px] text-slate-500">建议下一步</div>
                      <div className="text-slate-800">{handoffPkg.suggested_next_step}</div>
                    </div>
                    <div>
                      <div className="text-[11px] text-slate-500">已核验实体</div>
                      <pre className="mt-1 overflow-x-auto rounded bg-white p-2 font-mono text-[11px] text-slate-700">
                        {JSON.stringify(handoffPkg.verified_entities, null, 2)}
                      </pre>
                    </div>
                  </div>
                ) : (
                  <div className="mt-2 rounded-xl border border-dashed border-slate-200 p-3 text-xs text-slate-400">
                    当前会话未触发转人工交接
                  </div>
                )}
              </div>

              <div className="border-t border-slate-200 pt-4">
                <button
                  type="button"
                  onClick={() => setShowTrace((v) => !v)}
                  className="flex w-full items-center justify-between text-xs font-semibold text-slate-900"
                >
                  <span className="flex items-center gap-1.5">
                    <Database className="h-3.5 w-3.5 text-indigo-600" />
                    业务操作记录 ({toolTrace.length})
                  </span>
                  {showTrace ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                </button>
                {showTrace && (
                  <div className="mt-2.5 space-y-2">
                    {toolTrace.length === 0 ? (
                      <div className="rounded-xl border border-dashed border-slate-200 p-3 text-xs text-slate-400">
                        暂无写操作执行记录
                      </div>
                    ) : (
                      toolTrace.map((t) => (
                        <div
                          key={t.id}
                          className="rounded-lg border border-slate-200 bg-slate-50 p-2.5 text-xs"
                        >
                          <div className="flex items-center justify-between">
                            <span className="font-mono font-semibold text-slate-800">{t.tool_name}</span>
                            <span
                              className={cn(
                                'rounded px-1.5 py-0.5 text-[10px] font-semibold',
                                t.status === 'succeeded' && 'bg-emerald-100 text-emerald-800',
                                t.status === 'uncertain' && 'bg-rose-100 text-rose-800',
                                t.status === 'failed' && 'bg-slate-200 text-slate-700',
                              )}
                            >
                              {t.status}
                            </span>
                          </div>
                          <div className="mt-1 truncate font-mono text-[10px] text-slate-500">
                            key: {t.idempotency_key}
                          </div>
                          {t.error_message && (
                            <div className="mt-1 text-[11px] text-rose-700">{t.error_message}</div>
                          )}
                        </div>
                      ))
                    )}
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </aside>

      {/* 1-Click Create Ticket Modal */}
      {ticketModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">从会话一键创建工单</h3>
              <button
                type="button"
                onClick={() => setTicketModalOpen(false)}
                className="rounded p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-3 text-xs">
              <div>
                <label className="mb-1 block font-medium text-slate-700">工单标题</label>
                <input
                  value={ticketTitle}
                  onChange={(e) => setTicketTitle(e.target.value)}
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-600 focus:outline-none"
                />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className="mb-1 block font-medium text-slate-700">工单分类</label>
                  <select
                    value={ticketCategory}
                    onChange={(e) => setTicketCategory(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-2 text-xs focus:border-indigo-600 focus:outline-none"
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
                    value={ticketPriority}
                    onChange={(e) => setTicketPriority(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-2 text-xs focus:border-indigo-600 focus:outline-none"
                  >
                    <option value="low">低 (SLA 72h)</option>
                    <option value="normal">一般 (SLA 24h)</option>
                    <option value="urgent">紧急 (SLA 4h)</option>
                    <option value="critical">非常紧急 (SLA 2h)</option>
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">问题描述</label>
                <textarea
                  rows={3}
                  value={ticketDesc}
                  onChange={(e) => setTicketDesc(e.target.value)}
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm focus:border-indigo-600 focus:outline-none"
                />
              </div>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setTicketModalOpen(false)}
                className="rounded-lg border border-slate-300 px-3.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                取消
              </button>
              <button
                type="button"
                disabled={busy || !ticketTitle.trim()}
                onClick={() => void handleCreateTicket()}
                className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
              >
                确认创建工单
              </button>
            </div>
          </div>
        </div>
      )}
      {lightboxUrl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-6"
          onClick={() => setLightboxUrl(null)}
        >
          <img
            src={lightboxUrl}
            alt="图片凭证大图"
            className="max-h-full max-w-full rounded-2xl object-contain"
          />
        </div>
      )}
    </div>
  )
}

function channelBadgeLabel(kind?: string): string {
  switch (kind) {
    case 'web_widget':
      return '网站挂件'
    case 'wecom':
      return '企微'
    case 'feishu':
      return '飞书'
    case 'wechat_mp':
      return '公众号'
    case 'webhook':
      return '外部渠道'
    default:
      return '网页'
  }
}

function memoryCategoryLabel(cat: VisitorMemory['category']): string {
  switch (cat) {
    case 'preference':
      return '偏好'
    case 'invoice':
      return '开票'
    case 'risk':
      return '关注'
    default:
      return '事实'
  }
}
