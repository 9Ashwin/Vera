import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Database,
  Headphones,
  Lock,
  RotateCcw,
  Send,
  User,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type {
  ChatMessage,
  Conversation,
  HandoffPackage,
  Principal,
  ToolExecutionRecord,
} from '@/lib/types'
import { cn, formatTime, StatusBadge } from '@/components/ui'
import { MarkdownBody } from '@/components/MarkdownMessage'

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
  const [showTrace, setShowTrace] = useState(true)
  const [composer, setComposer] = useState('')
  const [visibility, setVisibility] = useState<'public' | 'internal'>('public')
  const [busy, setBusy] = useState(false)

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
      const [detail, trace] = await Promise.all([
        deskApi.getConversation(token, convId),
        deskApi.listToolExecutions(token, convId),
      ])
      setActiveConv(detail.conversation)
      setMessages(detail.messages ?? [])
      setHandoffPkg(detail.handoff_package ?? null)
      setToolTrace(trace)
    },
    [token],
  )

  useEffect(() => {
    void refreshList()
  }, [refreshList])

  useEffect(() => {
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
                activeId === c.id ? 'bg-teal-50/70' : 'hover:bg-slate-50',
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
              <div className="mt-1.5 flex items-center justify-between">
                <span className="font-mono text-[11px] text-slate-400">#{c.id.slice(0, 8)}</span>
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
                        'max-w-[78%] rounded-2xl px-3.5 py-2 text-sm whitespace-pre-wrap',
                        isVisitor
                          ? 'border border-slate-200 bg-white text-slate-900'
                          : m.role === 'operator'
                            ? 'bg-blue-600 text-white'
                            : 'bg-teal-700 text-white',
                      )}
                    >
                      <div className="mb-0.5 text-[10px] opacity-75">
                        {isVisitor ? '访客' : m.role === 'operator' ? '人工坐席' : 'AI 助手'} ·{' '}
                        {formatTime(m.created_at)}
                      </div>
                      {isVisitor ? (
                        <div className="whitespace-pre-wrap">{m.content}</div>
                      ) : (
                        <MarkdownBody content={m.content} inverted />
                      )}
                    </div>
                    {!isVisitor && (
                      <div
                        className={cn(
                          'flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-white',
                          m.role === 'operator' ? 'bg-blue-600' : 'bg-teal-700',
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
                      className="rounded border border-slate-200 bg-white px-2 py-0.5 text-[11px] text-slate-600 hover:border-teal-600 hover:text-teal-700"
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
                      : 'border-slate-300 bg-slate-50 focus:border-teal-600 focus:bg-white',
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
                      : 'bg-teal-700 hover:bg-teal-800',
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

      {/* Col 3: Handoff Package & Tool Execution Ledger Drawer */}
      <aside className="col-span-3 flex min-h-0 flex-col gap-4 overflow-y-auto border-l border-slate-200 bg-white p-4">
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
              <Database className="h-3.5 w-3.5 text-teal-700" />
              写操作幂等账本 ({toolTrace.length})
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
      </aside>
    </div>
  )
}
