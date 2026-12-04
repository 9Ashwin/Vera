import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { History, Plus, Send, Sparkles, Square, Trash2, UserCheck, X } from 'lucide-react'
import { embedPublicApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useEmbedBridge, type EmbedSessionHandle } from '@/hooks/useEmbedBridge'
import { useTurnStream } from '@/hooks/useTurnStream'
import type { ChatMessage, Citation, EmbedChannelPublicConfig, OrderCard, RichCard } from '@/lib/types'
import { WorkLogRow } from '@/components/ConversationTimeline'
import { CitationPills, MarkdownBody } from '@/components/MarkdownMessage'
import { StructuredCard } from '@/components/StructuredCard'
import { cn } from '@/components/ui'

export function EmbedChannelPage() {
  const { channelId = '' } = useParams<{ channelId: string }>()
  const [searchParams] = useSearchParams()
  const { t, setLocale } = useI18n()

  const queryToken = searchParams.get('token')?.trim() ?? ''
  const [embedToken, setEmbedToken] = useState<string>(() => queryToken)
  const [config, setConfig] = useState<EmbedChannelPublicConfig | null>(null)
  const [configError, setConfigError] = useState<string | null>(null)

  const [sessionHandle, setSessionHandle] = useState<EmbedSessionHandle | null>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [input, setInput] = useState('')
  const [notice, setNotice] = useState<string | null>(null)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [handedOff, setHandedOff] = useState(false)
  const [activeCitation, setActiveCitation] = useState<Citation | null>(null)

  const {
    sending,
    streamingText,
    streamingReasoning,
    liveSteps,
    liveCitations,
    liveCards,
    startTurn,
    abort,
    reset,
  } = useTurnStream()

  const hostContextRef = useRef<Record<string, unknown>>({})
  const pendingQueryRef = useRef<string | null>(null)
  const endRef = useRef<HTMLDivElement>(null)
  const bootstrappedRef = useRef(false)

  const sendMessageRef = useRef<(overrideText?: string, card?: OrderCard) => Promise<void>>(async () => {})
  const handoffRef = useRef<() => Promise<void>>(async () => {})

  const { history, visitorID, postToHost, saveSessionHandle, removeSessionHandle, clearHistory } = useEmbedBridge(
    channelId,
    {
      onToken: (tok) => setEmbedToken(tok),
      onContext: (ctx) => {
        hostContextRef.current = { ...hostContextRef.current, ...ctx }
      },
      onOpenWithQuery: (q) => {
        if (sessionHandle && embedToken) {
          void sendMessageRef.current(q)
        } else {
          pendingQueryRef.current = q
        }
      },
      onSetLocale: (loc) => {
        if (loc.toLowerCase().startsWith('en')) setLocale('en')
        else if (loc.toLowerCase().startsWith('zh')) setLocale('zh')
      },
      onSendProductCard: (card) => {
        void sendMessageRef.current(
          t('visitor.productCardPrompt', {
            itemName: card.item_name,
            orderId: card.order_id,
            amount: card.amount_cny,
          }),
          card,
        )
      },
      onRequestHuman: () => {
        void handoffRef.current()
      },
    },
  )

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [messages, streamingText])

  const createFreshSession = useCallback(
    async (tok: string, cfg: EmbedChannelPublicConfig | null) => {
      reset()
      setActiveCitation(null)
      const created = await embedPublicApi.createSession(channelId, tok, {
        visitor_id: visitorID,
        context: hostContextRef.current,
      })
      const next: EmbedSessionHandle = {
        id: created.conversation_id,
        sig: created.sig,
        title: cfg?.display_title || t('embed.newChatTitle'),
        updatedAt: new Date().toISOString(),
      }
      saveSessionHandle(next)
      setSessionHandle(next)
      setMessages([])
      setHandedOff(false)
      setNotice(null)
      return next
    },
    [channelId, reset, saveSessionHandle, t, visitorID],
  )

  useEffect(() => {
    if (!channelId || !embedToken) return
    let active = true

    embedPublicApi
      .getConfig(channelId, embedToken)
      .then(async (cfg) => {
        if (!active) return
        setConfig(cfg)
        setConfigError(null)
        if (cfg.default_locale === 'en' || cfg.default_locale === 'zh') {
          setLocale(cfg.default_locale)
        }
        if (bootstrappedRef.current) return
        bootstrappedRef.current = true

        const latest = history[0]
        if (latest) {
          try {
            const verified = await embedPublicApi.verifySession(channelId, embedToken, latest.id, latest.sig)
            if (!active) return
            if (verified.valid) {
              setSessionHandle(latest)
              setMessages(verified.messages ?? [])
              setHandedOff(verified.conversation?.status === 'human_handling')
              postToHost('ready', { channel_id: channelId, conversation_id: latest.id })
              if (pendingQueryRef.current) {
                const q = pendingQueryRef.current
                pendingQueryRef.current = null
                void sendMessageRef.current(q)
              }
              return
            }
          } catch {
            removeSessionHandle(latest.id)
          }
        }
        const created = await createFreshSession(embedToken, cfg)
        if (!active) return
        postToHost('ready', { channel_id: channelId, conversation_id: created.id })
        if (pendingQueryRef.current) {
          const q = pendingQueryRef.current
          pendingQueryRef.current = null
          void sendMessageRef.current(q)
        }
      })
      .catch((err: unknown) => {
        if (!active) return
        setConfigError(err instanceof Error ? err.message : t('embed.loadFailed'))
      })

    return () => {
      active = false
    }
  }, [channelId, createFreshSession, embedToken, history, postToHost, removeSessionHandle, setLocale, t])

  const loadHistorySession = useCallback(
    async (item: EmbedSessionHandle) => {
      if (!embedToken) return
      reset()
      setActiveCitation(null)
      try {
        const res = await embedPublicApi.verifySession(channelId, embedToken, item.id, item.sig)
        setSessionHandle(item)
        setMessages(res.messages ?? [])
        setHandedOff(res.conversation?.status === 'human_handling')
        setHistoryOpen(false)
        setNotice(null)
      } catch {
        removeSessionHandle(item.id)
        setNotice(t('embed.sessionExpiredNotice'))
      }
    },
    [channelId, embedToken, removeSessionHandle, reset, t],
  )

  const handleSend = useCallback(
    async (overrideText?: string, card?: OrderCard) => {
      const text = (overrideText ?? input).trim()
      if ((!text && !card) || !embedToken || !sessionHandle || sending) return
      if (!overrideText) setInput('')
      setNotice(null)
      setActiveCitation(null)

      const tempUserMsg: ChatMessage = {
        id: `local-${Date.now()}`,
        conversation_id: sessionHandle.id,
        role: 'visitor',
        sender_id: visitorID,
        content: text,
        metadata: card ? { card } : {},
        created_at: new Date().toISOString(),
      }
      setMessages((prev) => [...prev, tempUserMsg])
      saveSessionHandle({
        ...sessionHandle,
        title: text.slice(0, 28) || sessionHandle.title,
        updatedAt: new Date().toISOString(),
      })
      postToHost('message_sent', { conversation_id: sessionHandle.id, query: text })

      await startTurn({
        transport: (onEvent, signal) =>
          embedPublicApi.streamMessage(
            channelId,
            embedToken,
            sessionHandle.id,
            sessionHandle.sig,
            text,
            onEvent,
            { card, context: hostContextRef.current, signal },
          ),
        onHandoffCreated: (payload) => {
          setHandedOff(true)
          postToHost('handoff', payload)
        },
        onRoutedToOperator: () => {
          setNotice(t('visitor.routedToOperatorNotice'))
        },
        onRunCanceled: (reason) => {
          if (reason !== 'superseded_by_new_message') {
            setNotice(t('visitor.stoppedNotice'))
          }
        },
        onRunError: (msg) => {
          setNotice(msg)
        },
        onError: (err) => {
          setNotice(err instanceof Error ? err.message : t('visitor.sendFailedNotice'))
        },
        onComplete: async ({ text: finalText, aborted, errored }) => {
          try {
            const synced = await embedPublicApi.verifySession(channelId, embedToken, sessionHandle.id, sessionHandle.sig)
            setMessages(synced.messages ?? [])
          } catch {
            // Keep existing message list if session verification fails after stream interrupt
          }
          if (!aborted && !errored && finalText) {
            postToHost('message_received', { conversation_id: sessionHandle.id, content: finalText })
          }
        },
      })
    },
    [channelId, embedToken, input, postToHost, saveSessionHandle, sending, sessionHandle, startTurn, t, visitorID],
  )

  const handleHandoff = useCallback(async () => {
    if (!embedToken || !sessionHandle) return
    await abort()
    try {
      await embedPublicApi.requestHandoff(channelId, embedToken, sessionHandle.id, sessionHandle.sig, t('visitor.requestHumanReason'))
      setHandedOff(true)
      postToHost('handoff', { conversation_id: sessionHandle.id })
      const synced = await embedPublicApi.verifySession(channelId, embedToken, sessionHandle.id, sessionHandle.sig)
      setMessages(synced.messages ?? [])
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
    }
  }, [abort, channelId, embedToken, postToHost, sessionHandle, t])

  useEffect(() => {
    sendMessageRef.current = handleSend
    handoffRef.current = handleHandoff
  }, [handleSend, handleHandoff])

  const brandColor = useMemo(() => config?.primary_color || '#4355E8', [config])

  if (!embedToken && !configError) {
    return (
      <div className="flex h-screen items-center justify-center bg-[var(--background)] px-6 text-center text-xs text-[var(--muted-foreground)]">
        {t('embed.awaitingToken')}
      </div>
    )
  }

  if (configError) {
    return (
      <div className="flex h-screen items-center justify-center bg-[var(--background)] px-6 text-center text-xs text-[var(--error-foreground)]">
        {configError}
      </div>
    )
  }

  return (
    <div className="flex h-screen flex-col bg-[var(--background)] text-[var(--foreground)]">
      {/* Compact Embed Header */}
      <header className="flex h-12 shrink-0 items-center justify-between border-b border-[var(--border)] bg-[var(--card)] px-3.5">
        <div className="flex min-w-0 items-center gap-2">
          <div
            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-white"
            style={{ backgroundColor: brandColor }}
          >
            <Sparkles className="h-3.5 w-3.5" />
          </div>
          <div className="min-w-0">
            <div className="truncate text-[13px] font-semibold text-[var(--foreground)]">
              {config?.display_title || 'Vera'}
            </div>
            {handedOff && (
              <div className="flex items-center gap-1 text-[10.5px] text-[var(--primary)]">
                <UserCheck className="h-3 w-3" />
                <span>{t('embed.humanActive')}</span>
              </div>
            )}
          </div>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={() => setHistoryOpen((v) => !v)}
            title={t('embed.historyTitle')}
            className="inline-flex h-7.5 cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <History className="h-3.5 w-3.5" />
          </button>
          <button
            type="button"
            onClick={() => void createFreshSession(embedToken, config).then(() => setHistoryOpen(false))}
            title={t('embed.newChatTitle')}
            className="inline-flex h-7.5 cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <Plus className="h-3.5 w-3.5" />
          </button>
          {!handedOff && (
            <button
              type="button"
              onClick={() => void handleHandoff()}
              className="inline-flex h-7.5 cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 text-[11px] font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
            >
              <span>{t('embed.humanBtn')}</span>
            </button>
          )}
        </div>
      </header>

      {/* Slide-down Browser History Drawer */}
      {historyOpen && (
        <div className="border-b border-[var(--border)] bg-[var(--secondary)] p-3">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-[11.5px] font-semibold text-[var(--foreground)]">{t('embed.historyTitle')}</span>
            {history.length > 0 && (
              <button
                type="button"
                onClick={() => {
                  clearHistory()
                  void createFreshSession(embedToken, config)
                  setHistoryOpen(false)
                }}
                className="inline-flex cursor-pointer items-center gap-1 text-[11px] text-[var(--error-foreground)] hover:underline"
              >
                <Trash2 className="h-3 w-3" />
                {t('embed.clearHistory')}
              </button>
            )}
          </div>
          {history.length === 0 ? (
            <p className="text-[11.5px] text-[var(--muted-foreground)]">{t('embed.historyEmpty')}</p>
          ) : (
            <div className="max-h-40 space-y-1 overflow-y-auto">
              {history.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => void loadHistorySession(item)}
                  className={cn(
                    'flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-[11.5px]',
                    item.id === sessionHandle?.id
                      ? 'bg-[var(--card)] font-medium text-[var(--primary)] shadow-2xs'
                      : 'text-[var(--foreground)] hover:bg-[var(--card)]/70',
                  )}
                >
                  <span className="truncate">{item.title || item.id.slice(0, 8)}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Message Canvas */}
      <div className="flex-1 space-y-3 overflow-y-auto px-3.5 py-4">
        {messages.length === 0 && config?.welcome_message && (
          <div className="space-y-2.5">
            <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5 text-[13px] leading-relaxed text-[var(--foreground)]">
              <MarkdownBody content={config.welcome_message} />
            </div>
            {config.quick_prompts.length > 0 && (
              <div className="flex flex-wrap gap-1.5">
                {config.quick_prompts.slice(0, 3).map((prompt) => (
                  <button
                    key={prompt}
                    type="button"
                    onClick={() => void handleSend(prompt)}
                    className="cursor-pointer rounded-full border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11.5px] text-[var(--foreground)] transition-colors hover:border-[var(--primary)]/40 hover:text-[var(--primary)]"
                  >
                    {prompt}
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {messages.map((msg) => {
          const meta = msg.metadata ?? {}
          const cards: RichCard[] = []
          if (meta.card) cards.push(meta.card)
          if (Array.isArray(meta.cards)) cards.push(...meta.cards)
          const citations = Array.isArray(meta.citations) ? meta.citations : []
          const isAssistantMsg = msg.role !== 'visitor' && msg.role !== 'system'

          return (
            <div
              key={msg.id}
              className={cn(
                'flex flex-col',
                msg.role === 'visitor' ? 'items-end' : 'items-start',
              )}
            >
              <div
                className={cn(
                  'max-w-[88%] rounded-2xl px-3.5 py-2 text-[13px] leading-relaxed',
                  msg.role === 'visitor'
                    ? 'text-white'
                    : msg.role === 'system'
                      ? 'border border-[var(--border)] bg-[var(--secondary)] text-[11.5px] text-[var(--muted-foreground)]'
                      : 'border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)]',
                )}
                style={msg.role === 'visitor' ? { backgroundColor: brandColor } : undefined}
              >
                {msg.role === 'visitor' ? (
                  <>
                    <div>{msg.content}</div>
                    {cards.length > 0 && (
                      <div className="mt-2 space-y-2">
                        {cards.map((c, idx) => (
                          <StructuredCard key={`${c.type ?? 'order'}-${c.order_id}-${idx}`} card={c} compact />
                        ))}
                      </div>
                    )}
                  </>
                ) : (
                  <>
                    {isAssistantMsg && (meta.reasoning || (meta.tool_steps && meta.tool_steps.length > 0)) && (
                      <WorkLogRow
                        reasoning={meta.reasoning}
                        toolSteps={meta.tool_steps ?? []}
                        hideInternal
                      />
                    )}
                    <MarkdownBody content={msg.content} />
                    {isAssistantMsg && cards.length > 0 && (
                      <div className="mt-2.5 space-y-2">
                        {cards.map((c, idx) => (
                          <StructuredCard
                            key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                            card={c}
                            compact
                            onAction={(act) => {
                              if (act.action_uri?.startsWith('action://handoff/')) {
                                void handleHandoff()
                              } else {
                                void handleSend(act.prompt)
                              }
                            }}
                          />
                        ))}
                      </div>
                    )}
                    {isAssistantMsg && citations.length > 0 && (
                      <CitationPills citations={citations} onSelect={setActiveCitation} />
                    )}
                  </>
                )}
              </div>
            </div>
          )
        })}

        {sending && (
          <div className="flex flex-col items-start">
            <div className="max-w-[88%] rounded-2xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2 text-[13px] leading-relaxed text-[var(--foreground)]">
              {(streamingReasoning || liveSteps.length > 0) && (
                <WorkLogRow
                  reasoning={streamingReasoning}
                  toolSteps={liveSteps}
                  defaultOpen
                  hideInternal
                />
              )}
              {streamingText ? (
                <MarkdownBody content={streamingText} />
              ) : (
                <span className="live-tool-shine inline-flex items-center gap-2 text-[12.5px]">
                  {t('visitor.checkingStatus')}
                </span>
              )}
              {liveCards.length > 0 && (
                <div className="mt-2.5 space-y-2">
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
                <CitationPills citations={liveCitations} onSelect={setActiveCitation} />
              )}
            </div>
          </div>
        )}

        {activeCitation && (
          <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 text-[12px] shadow-xs">
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="truncate font-semibold text-[var(--foreground)]">{activeCitation.title}</div>
                <div className="text-[11px] text-[var(--muted-foreground)] tabular-nums">
                  {t('visitor.citationRelevance', { score: activeCitation.score.toFixed(2) })}
                </div>
              </div>
              <button
                type="button"
                onClick={() => setActiveCitation(null)}
                aria-label={t('common.close')}
                className="cursor-pointer rounded-md p-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <X className="h-3.5 w-3.5" />
              </button>
            </div>
            <div className="mt-2 max-h-40 overflow-y-auto rounded-lg border border-[var(--border)] bg-[var(--secondary)] p-2.5 text-[12px]">
              <MarkdownBody content={activeCitation.excerpt || t('visitor.citationNoExcerpt')} />
            </div>
          </div>
        )}

        {notice && (
          <div className="rounded-xl border border-[var(--warning)]/30 bg-[var(--warning-surface)] px-3 py-2 text-[11.5px] text-[var(--warning-foreground)]">
            {notice}
          </div>
        )}
        <div ref={endRef} />
      </div>

      {/* Composer */}
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void handleSend()
        }}
        className="shrink-0 border-t border-[var(--border)] bg-[var(--card)] p-2.5"
      >
        <div className="flex items-end gap-2">
          <textarea
            rows={1}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault()
                void handleSend()
              }
            }}
            placeholder={t('embed.inputPlaceholder')}
            className="max-h-24 min-h-9 flex-1 resize-none rounded-xl border border-[var(--input)] bg-[var(--background)] px-3 py-2 text-[13px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
          {sending ? (
            <button
              type="button"
              onClick={() => void abort()}
              aria-label={t('common.cancel')}
              className="inline-flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-xl bg-[var(--secondary)] text-[var(--foreground)]"
            >
              <Square className="h-3.5 w-3.5" />
            </button>
          ) : (
            <button
              type="submit"
              disabled={!input.trim()}
              aria-label={t('embed.sendBtn')}
              className="inline-flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-xl text-white transition-[filter] hover:brightness-105 disabled:opacity-40"
              style={{ backgroundColor: brandColor }}
            >
              <Send className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      </form>
    </div>
  )
}
