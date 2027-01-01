import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useParams, useSearchParams } from 'react-router-dom'
import { Send, Sparkles, UserCheck } from 'lucide-react'
import { embedPublicApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useEmbedBridge, type EmbedSessionHandle } from '@/hooks/useEmbedBridge'
import { useStickyBottomScroll } from '@/hooks/useStickyBottomScroll'
import { useTurnStream } from '@/hooks/useTurnStream'
import { appendArchivedSegment, type ArchivedConversationSegment } from '@/lib/visitorThread'
import type { ChatMessage, EmbedChannelPublicConfig, OrderCard, RichCard } from '@/lib/types'
import { WorkLogRow } from '@/components/ConversationTimeline'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { StructuredCard } from '@/components/StructuredCard'
import {
  ArchivedSessionDivider,
  LiveAssistantTurnContent,
  ResolvedSessionDivider,
} from '@/components/visitor/ChatTurnPrimitives'
import { QuickActionChips, RecommendationCards } from '@/components/visitor/RecommendationCards'
import { PurchaseSpecBar } from '@/components/visitor/PurchaseSpecBar'
import { extractLatestPurchaseSpec } from '@/lib/visitorRecommendation'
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
  const [archivedSegments, setArchivedSegments] = useState<ArchivedConversationSegment[]>([])
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [input, setInput] = useState('')
  const [notice, setNotice] = useState<string | null>(null)
  const [handedOff, setHandedOff] = useState(false)
  const [sessionResolved, setSessionResolved] = useState(false)
  const messagesRef = useRef<ChatMessage[]>([])
  useEffect(() => {
    messagesRef.current = messages
  }, [messages])

  const {
    sending,
    streamingText,
    streamingReasoning,
    liveSteps,
    liveCards,
    startTurn,
    abort,
    reset,
  } = useTurnStream()

  const hostContextRef = useRef<Record<string, unknown>>({})
  const pendingQueryRef = useRef<string | null>(null)
  const bootstrappedRef = useRef(false)

  const sendMessageRef = useRef<(overrideText?: string, card?: OrderCard) => Promise<void>>(async () => {})
  const handoffRef = useRef<() => Promise<void>>(async () => {})

  const { history, visitorID, postToHost, saveSessionHandle, removeSessionHandle } = useEmbedBridge(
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

  const { scrollRef, contentRef, handleScroll } = useStickyBottomScroll({
    sending,
    messageCount: messages.length,
    lastMessageRole: messages[messages.length - 1]?.role,
    scrollSignature: `${archivedSegments.length}:${messages.length}:${sending ? 1 : 0}:${streamingText.length}:${streamingReasoning.length}:${liveSteps.length}:${liveCards.length}:${sessionResolved ? 1 : 0}`,
  })

  const createFreshSession = useCallback(
    async (tok: string, cfg: EmbedChannelPublicConfig | null) => {
      reset()
      const created = await embedPublicApi.createSession(channelId, tok, {
        visitor_id: visitorID,
        context: hostContextRef.current,
      })
      const next: EmbedSessionHandle = {
        id: created.conversation_id,
        sig: created.sig,
        title: cfg?.display_title || 'Vera',
        updatedAt: new Date().toISOString(),
      }
      saveSessionHandle(next)
      setSessionHandle(next)
      messagesRef.current = []
      setMessages([])
      setHandedOff(false)
      setSessionResolved(false)
      setNotice(null)
      return next
    },
    [channelId, reset, saveSessionHandle, visitorID],
  )

  const ensureOpenSession = useCallback(async (): Promise<EmbedSessionHandle | null> => {
    if (!sessionHandle) return null
    if (!sessionResolved) return sessionHandle
    const prevMsgs = messagesRef.current
    setArchivedSegments((prev) =>
      appendArchivedSegment(prev, { id: sessionHandle.id, updated_at: sessionHandle.updatedAt }, prevMsgs),
    )
    return createFreshSession(embedToken, config)
  }, [config, createFreshSession, embedToken, sessionHandle, sessionResolved])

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
              setSessionResolved(verified.conversation?.status === 'resolved')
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

  const handleSend = useCallback(
    async (overrideText?: string, card?: OrderCard) => {
      const text = (overrideText ?? input).trim()
      if ((!text && !card) || !embedToken || !sessionHandle) return

      let targetSession = sessionHandle
      if (sessionResolved) {
        try {
          const rolled = await ensureOpenSession()
          if (!rolled) return
          targetSession = rolled
        } catch (err: unknown) {
          setNotice(err instanceof Error ? err.message : t('visitor.sendFailedNotice'))
          return
        }
      }

      if (!overrideText) setInput('')
      setNotice(null)

      const tempUserMsg: ChatMessage = {
        id: `local-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`,
        conversation_id: targetSession.id,
        role: 'visitor',
        sender_id: visitorID,
        content: text,
        metadata: card ? { card } : {},
        created_at: new Date().toISOString(),
      }
      setMessages((prev) => [...prev, tempUserMsg])
      saveSessionHandle({
        ...targetSession,
        title: text.slice(0, 28) || targetSession.title,
        updatedAt: new Date().toISOString(),
      })
      postToHost('message_sent', { conversation_id: targetSession.id, query: text })

      await startTurn({
        transport: (onEvent, signal) =>
          embedPublicApi.streamMessage(
            channelId,
            embedToken,
            targetSession.id,
            targetSession.sig,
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
        onRunError: (msg) => {
          setNotice(msg)
        },
        onError: (err) => {
          setNotice(err instanceof Error ? err.message : t('visitor.sendFailedNotice'))
        },
        onComplete: async ({ text: finalText, aborted, errored }) => {
          try {
            const synced = await embedPublicApi.verifySession(channelId, embedToken, targetSession.id, targetSession.sig)
            setMessages(synced.messages ?? [])
            setHandedOff(synced.conversation?.status === 'human_handling')
            setSessionResolved(synced.conversation?.status === 'resolved')
          } catch {
            // Keep existing message list if session verification fails after stream interrupt
          }
          if (!aborted && !errored && finalText) {
            postToHost('message_received', { conversation_id: targetSession.id, content: finalText })
          }
        },
      })
    },
    [channelId, embedToken, ensureOpenSession, input, postToHost, saveSessionHandle, sessionHandle, sessionResolved, startTurn, t, visitorID],
  )

  const handleHandoff = useCallback(async () => {
    if (!embedToken || !sessionHandle) return
    await abort()
    let targetSession = sessionHandle
    if (sessionResolved) {
      try {
        const rolled = await ensureOpenSession()
        if (!rolled) return
        targetSession = rolled
      } catch (err: unknown) {
        setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
        return
      }
    }
    try {
      await embedPublicApi.requestHandoff(channelId, embedToken, targetSession.id, targetSession.sig, t('visitor.requestHumanReason'))
      setHandedOff(true)
      postToHost('handoff', { conversation_id: targetSession.id })
      const synced = await embedPublicApi.verifySession(channelId, embedToken, targetSession.id, targetSession.sig)
      setMessages(synced.messages ?? [])
      setSessionResolved(synced.conversation?.status === 'resolved')
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
    }
  }, [abort, channelId, embedToken, ensureOpenSession, postToHost, sessionHandle, sessionResolved, t])

  useEffect(() => {
    sendMessageRef.current = handleSend
    handoffRef.current = handleHandoff
  }, [handleSend, handleHandoff])

  const brandColor = useMemo(() => config?.primary_color || '#4355E8', [config])
  const latestPurchaseSpec = extractLatestPurchaseSpec(messages)

  const renderEmbedMessage = (
    msg: ChatMessage,
    archived: boolean,
    turnList: ChatMessage[],
    msgIdx: number,
  ) => {
    const meta = msg.metadata ?? {}
    const cards: RichCard[] = []
    if (meta.card) cards.push(meta.card)
    if (Array.isArray(meta.cards)) cards.push(...meta.cards)
    const isAssistantMsg = msg.role !== 'visitor' && msg.role !== 'system'
    const recommendation = meta.recommendation
    const recPicks = recommendation?.picks ?? []
    const recQuickActions = recommendation?.quick_actions ?? []
    const hasLaterVisitorTurn = turnList.slice(msgIdx + 1).some((later) => later.role === 'visitor')
    const recLocked = archived || sessionResolved || sending || hasLaterVisitorTurn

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
              {isAssistantMsg && recPicks.length > 0 && (
                <RecommendationCards
                  picks={recPicks}
                  compact
                  disabled={recLocked}
                  onAsk={(prompt) => void handleSend(prompt)}
                />
              )}
              {isAssistantMsg && recommendation?.status === 'no_match' && recQuickActions.length > 0 && (
                <QuickActionChips
                  actions={recQuickActions}
                  disabled={recLocked}
                  onAction={(message) => void handleSend(message)}
                />
              )}
              {isAssistantMsg && cards.length > 0 && (
                <div className="mt-2.5 space-y-2">
                  {cards.map((c, idx) => (
                    <StructuredCard
                      key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                      card={c}
                      compact
                      locked={archived || sessionResolved}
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
            </>
          )}
        </div>
      </div>
    )
  }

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

      {!sessionResolved && (
        <PurchaseSpecBar
          spec={latestPurchaseSpec}
          disabled={sending}
          onSend={(message) => void handleSend(message)}
        />
      )}

      {/* Message Canvas */}
      <div
        ref={scrollRef}
        onScroll={handleScroll}
        className="flex-1 overflow-y-auto px-3.5 py-4"
      >
        <div ref={contentRef} className="space-y-3">
          {archivedSegments.length === 0 && messages.length === 0 && config?.welcome_message && (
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

          {archivedSegments.map((seg) => (
            <div key={seg.id} className="space-y-3">
              {seg.messages.map((msg, idx) => renderEmbedMessage(msg, true, seg.messages, idx))}
              <ArchivedSessionDivider compact />
            </div>
          ))}

          {messages.map((msg, idx) => renderEmbedMessage(msg, false, messages, idx))}

          {sending && (
            <div className="flex flex-col items-start">
              <div className="max-w-[88%] rounded-2xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2 text-[13px] leading-relaxed text-[var(--foreground)]">
                <LiveAssistantTurnContent
                  streamingReasoning={streamingReasoning}
                  streamingText={streamingText}
                  liveSteps={liveSteps}
                  liveCards={liveCards}
                  compact
                />
              </div>
            </div>
          )}

          {sessionResolved && !sending && <ResolvedSessionDivider compact />}

          {notice && (
            <div className="rounded-xl border border-[var(--warning)]/30 bg-[var(--warning-surface)] px-3 py-2 text-[11.5px] text-[var(--warning-foreground)]">
              {notice}
            </div>
          )}
        </div>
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
          <button
            type="submit"
            disabled={!input.trim()}
            aria-label={t('embed.sendBtn')}
            className="inline-flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-xl text-white transition-[filter] hover:brightness-105 disabled:opacity-40"
            style={{ backgroundColor: brandColor }}
          >
            <Send className="h-3.5 w-3.5" />
          </button>
        </div>
      </form>
    </div>
  )
}
