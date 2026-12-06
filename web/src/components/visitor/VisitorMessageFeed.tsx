import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  ArrowRight,
  Check,
  CheckCircle2,
  Copy,
  Loader2,
  ShieldCheck,
  ThumbsDown,
  ThumbsUp,
  XCircle,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import type { StarterPromptItem } from '@/lib/visitorPrompts'
import type { ArchivedConversationSegment } from '@/lib/visitorThread'
import type {
  ApprovalRecord,
  ChatMessage,
  OrderCard,
  Principal,
  ProactivePromptsResponse,
  PublicWidgetConfig,
  RichCard,
  ToolStep,
  UploadedAttachment,
} from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { WorkLogRow } from '@/components/ConversationTimeline'
import { StructuredCard } from '@/components/StructuredCard'
import { cn, formatTime } from '@/components/ui'

interface VisitorMessageFeedProps {
  feedRef: React.RefObject<HTMLDivElement | null>
  embedMode: boolean
  visitor: Principal | null
  widgetCfg: PublicWidgetConfig | null
  proactive: ProactivePromptsResponse | null
  starterPrompts: StarterPromptItem[]
  archivedSegments?: ArchivedConversationSegment[]
  messages: ChatMessage[]
  conversationResolved?: boolean
  csatSubmitted?: boolean
  sending: boolean
  decidingApprovalId?: string | null
  actedCardActions?: Record<string, string>
  streamingText: string
  streamingReasoning: string
  liveSteps: ToolStep[]
  liveCards: RichCard[]
  visibleApprovals: ApprovalRecord[]
  feedbackMap: Record<string, 'up' | 'down'>
  onSend: (textOverride?: string, cardOverride?: OrderCard) => Promise<void>
  onCardAction?: (cardKey: string, action: { action_uri?: string; prompt: string }) => void
  onDirectHandoff: () => Promise<void>
  onThumb: (msgId: string, rating: 'up' | 'down') => Promise<void>
  onOpenCsat?: () => void
  onConfirmApproval: (approvalId: string, approve: boolean) => Promise<void>
  onOpenLightbox: (url: string) => void
}

export function VisitorMessageFeed({
  feedRef,
  embedMode,
  visitor,
  widgetCfg,
  proactive,
  starterPrompts,
  archivedSegments = [],
  messages,
  conversationResolved = false,
  csatSubmitted = false,
  sending,
  decidingApprovalId = null,
  actedCardActions = {},
  streamingText,
  streamingReasoning,
  liveSteps,
  liveCards,
  visibleApprovals,
  feedbackMap,
  onSend,
  onCardAction,
  onDirectHandoff,
  onThumb,
  onOpenCsat,
  onConfirmApproval,
  onOpenLightbox,
}: VisitorMessageFeedProps) {
  const { locale, t } = useI18n()
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const pinnedToBottomRef = useRef(true)
  const prevMsgCountRef = useRef(messages.length)
  const prevSendingRef = useRef(sending)

  useLayoutEffect(() => {
    const appendedVisitor =
      messages.length > prevMsgCountRef.current &&
      messages[messages.length - 1]?.role === 'visitor'
    const startedSending = sending && !prevSendingRef.current
    if (appendedVisitor || startedSending) {
      pinnedToBottomRef.current = true
    }
    prevMsgCountRef.current = messages.length
    prevSendingRef.current = sending

    if (pinnedToBottomRef.current && feedRef.current) {
      feedRef.current.scrollTop = feedRef.current.scrollHeight
    }
  }, [
    archivedSegments,
    feedRef,
    liveCards,
    liveSteps,
    messages,
    sending,
    streamingReasoning,
    streamingText,
    visibleApprovals,
  ])

  useEffect(() => {
    const contentEl = contentRef.current
    if (!contentEl || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (pinnedToBottomRef.current && feedRef.current) {
        feedRef.current.scrollTop = feedRef.current.scrollHeight
      }
    })
    observer.observe(contentEl)
    return () => observer.disconnect()
  }, [feedRef])
  const hasCjk = (s?: string) => Boolean(s && /[\u4e00-\u9fff]/.test(s))
  const welcomeText =
    locale === 'en'
      ? widgetCfg?.welcome_message && !hasCjk(widgetCfg.welcome_message)
        ? widgetCfg.welcome_message
        : t('visitor.welcomeSubtitle')
      : widgetCfg?.welcome_message && hasCjk(widgetCfg.welcome_message)
        ? widgetCfg.welcome_message
        : proactive?.greeting || t('visitor.welcomeSubtitle')

  const handleCopy = async (id: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopiedId(id)
      setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1500)
    } catch {
      // ignore
    }
  }

  const renderMessage = (
    m: ChatMessage,
    msgIdx: number,
    turnList: ChatMessage[],
    archived: boolean,
  ) => {
    const isVisitor = m.role === 'visitor'
    const isSystem = m.role === 'system'
    if (isSystem) {
      if (m.metadata?.event === 'context_cleared') {
        return (
          <div key={m.id} className="flex items-center gap-3 py-1">
            <div className="h-px flex-1 bg-[var(--border)]" />
            <span className="text-[11px] text-[var(--muted-foreground)]">
              {t('wb.contextClearedDivider')}
            </span>
            <div className="h-px flex-1 bg-[var(--border)]" />
          </div>
        )
      }
      return (
        <div key={m.id} className="py-1 text-center text-[11.5px] text-[var(--muted-foreground)]">
          {m.content}
        </div>
      )
    }

    const meta = m.metadata ?? {}
    const msgAttachments = (meta.attachments ?? []) as UploadedAttachment[]
    const cards: RichCard[] = []
    if (meta.card) cards.push(meta.card)
    if (Array.isArray(meta.cards)) cards.push(...meta.cards)

    if (isVisitor) {
      return (
        <div key={m.id} className="group/msg flex flex-col items-end">
          <div className="max-w-[82%] rounded-2xl bg-[var(--message-surface)] px-4 py-2.5 text-[14px] leading-relaxed text-[var(--message-foreground)] sm:max-w-[72%]">
            {msgAttachments.length > 0 && (
              <div className="mb-2 flex flex-wrap gap-2">
                {msgAttachments.map((att) => (
                  <button
                    key={att.id}
                    type="button"
                    onClick={() => onOpenLightbox(att.url)}
                    className="group relative cursor-pointer overflow-hidden rounded-xl border border-[var(--border)]"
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
            <div className="whitespace-pre-wrap">{m.content}</div>
            {cards.length > 0 && (
              <div className="mt-2.5 space-y-2">
                {cards.map((c, idx) => (
                  <StructuredCard
                    key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                    card={c}
                    compact={embedMode}
                  />
                ))}
              </div>
            )}
          </div>
          <div className="mt-1 px-1 text-[10.5px] text-[var(--muted-foreground)] opacity-0 transition-opacity duration-150 group-hover/msg:opacity-100 tabular-nums">
            {formatTime(m.created_at)}
          </div>
        </div>
      )
    }

    const isOperator = m.role === 'operator'
    return (
      <div
        key={m.id}
        className={cn(
          'group/msg flex flex-col items-start',
          isOperator && 'border-l-2 border-[var(--primary)] pl-3.5',
        )}
      >
        {isOperator && (
          <div className="mb-1 flex items-center gap-1.5 text-[11.5px] font-medium text-[var(--primary)]">
            <span>
              {t('visitor.senderOperator', {
                name: String(meta.operator_name ?? t('visitor.senderOperatorFallback')),
              })}
            </span>
          </div>
        )}

        <div className="w-full min-w-0 text-[14px] leading-[1.7] text-[var(--foreground)]">
          {(meta.reasoning || (meta.tool_steps && meta.tool_steps.length > 0)) && (
            <WorkLogRow
              reasoning={meta.reasoning}
              toolSteps={meta.tool_steps ?? []}
              hideInternal
            />
          )}

          {msgAttachments.length > 0 && (
            <div className="mb-2.5 flex flex-wrap gap-2">
              {msgAttachments.map((att) => (
                <button
                  key={att.id}
                  type="button"
                  onClick={() => onOpenLightbox(att.url)}
                  className="group relative cursor-pointer overflow-hidden rounded-xl border border-[var(--border)]"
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

          {m.content.trim() !== '' && <MarkdownBody content={m.content} />}

          {cards.length > 0 && (
            <div className="mt-3 max-w-[34rem] space-y-2">
              {cards.map((c, idx) => {
                const hasLaterVisitorTurn = turnList
                  .slice(msgIdx + 1)
                  .some((later) => later.role === 'visitor')
                const cardKey = `${m.id}:${idx}`
                const selectedAction = actedCardActions[cardKey]
                const cardLocked = archived
                  ? true
                  : Boolean(conversationResolved || sending || hasLaterVisitorTurn || selectedAction)
                return (
                  <StructuredCard
                    key={`${c.type ?? 'order'}-${c.order_id}-${idx}`}
                    card={c}
                    compact={embedMode}
                    locked={cardLocked}
                    selectedActionPrompt={selectedAction}
                    lockedLabel={
                      selectedAction
                        ? t('visitor.cardActionSubmitted')
                        : t('visitor.cardActionSettled')
                    }
                    onAction={(act) => {
                      onCardAction?.(cardKey, act)
                      if (act.action_uri?.startsWith('action://handoff/')) {
                        void onDirectHandoff()
                      } else {
                        void onSend(act.prompt)
                      }
                    }}
                  />
                )
              })}
            </div>
          )}

          {!m.id.startsWith('temp-') && (
            <div className="mt-1.5 flex items-center gap-0.5 text-[var(--muted-foreground)] opacity-0 transition-opacity duration-150 group-hover/msg:opacity-100 focus-within:opacity-100">
              <button
                type="button"
                onClick={() => void handleCopy(m.id, m.content)}
                className="cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                title={t('visitor.copyReplyTitle')}
                aria-label={t('visitor.copyReplyTitle')}
              >
                {copiedId === m.id ? (
                  <Check className="h-3.5 w-3.5 text-[var(--success)]" />
                ) : (
                  <Copy className="h-3.5 w-3.5" />
                )}
              </button>
              {!archived && (
                <>
                  <button
                    type="button"
                    onClick={() => void onThumb(m.id, 'up')}
                    className={cn(
                      'cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                      feedbackMap[m.id] === 'up' && 'text-[var(--primary)]',
                    )}
                    title={t('visitor.helpfulTitle')}
                    aria-label={t('visitor.helpfulTitle')}
                  >
                    <ThumbsUp className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => void onThumb(m.id, 'down')}
                    className={cn(
                      'cursor-pointer rounded-md p-1 transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                      feedbackMap[m.id] === 'down' && 'text-[var(--error-foreground)]',
                    )}
                    title={t('visitor.notHelpfulTitle')}
                    aria-label={t('visitor.notHelpfulTitle')}
                  >
                    <ThumbsDown className="h-3.5 w-3.5" />
                  </button>
                </>
              )}
              <span className="ml-1 text-[10.5px] opacity-75 tabular-nums">
                {formatTime(m.created_at)}
              </span>
            </div>
          )}
        </div>
      </div>
    )
  }

  return (
    <div
      ref={feedRef}
      onScroll={(e) => {
        const el = e.currentTarget
        const distFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
        pinnedToBottomRef.current = distFromBottom <= 80
      }}
      className="topbar-scroll-fade min-h-0 flex-1 overflow-y-auto"
    >
      <div
        ref={contentRef}
        className={cn(
          'mx-auto w-full pb-8 pt-6',
          embedMode ? 'px-4' : 'max-w-[46rem] px-4 sm:px-6 sm:pt-8',
        )}
      >
        <div className="space-y-6">
          {/* Clean Welcome Section */}
          <section className="pb-1">
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {visitor?.name &&
              !visitor.external_id?.startsWith('guest-') &&
              (locale !== 'en' || !hasCjk(visitor.name))
                ? t('visitor.welcomeNamed', { name: visitor.name })
                : t('visitor.welcomeGuest')}
            </h2>
            <p className="mt-1 max-w-[62ch] text-[13.5px] leading-relaxed text-[var(--muted-foreground)]">
              {welcomeText}
            </p>

            <div className="mt-4 border-y border-[var(--border)]">
              {starterPrompts.map((item) => (
                <button
                  key={item.label}
                  type="button"
                  onClick={() => void onSend(item.prompt)}
                  className="starter-row flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-2 py-2.5 text-left text-[13.5px] text-[var(--foreground)] hover:bg-[var(--accent)]"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    {item.kind === 'order' && (
                      <span className="shrink-0 rounded bg-[var(--primary)]/10 px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--primary)]">
                        {t('visitor.starterKindOrder')}
                      </span>
                    )}
                    {item.kind === 'handoff' && (
                      <span className="shrink-0 rounded bg-[var(--accent)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--muted-foreground)]">
                        {t('visitor.starterKindHandoff')}
                      </span>
                    )}
                    <span className="truncate">{item.label}</span>
                  </span>
                  <span className="inline-flex shrink-0 items-center gap-1 text-[12px] font-medium text-[var(--muted-foreground)]">
                    {t('visitor.askPromptCta')}
                    <ArrowRight className="h-3.5 w-3.5" />
                  </span>
                </button>
              ))}
            </div>
          </section>

          {/* Prior Resolved Sessions — Archived Continuous History */}
          {archivedSegments.map((seg) => (
            <div key={seg.id} className="space-y-6">
              {seg.messages.map((m, msgIdx) =>
                renderMessage(m, msgIdx, seg.messages, true),
              )}
              <div className="flex items-center gap-3 py-2" data-testid="archived-session-divider">
                <div className="h-px flex-1 bg-[var(--border)]" />
                <span className="text-[11.5px] font-medium text-[var(--muted-foreground)]">
                  {t('visitor.sessionEndedDivider')}
                </span>
                <div className="h-px flex-1 bg-[var(--border)]" />
              </div>
            </div>
          ))}

          {/* Messages — Open-Canvas Assistant Prose + Quiet Neutral Visitor Turns */}
          {messages.map((m, msgIdx) => renderMessage(m, msgIdx, messages, false))}

          {/* Live Streaming Open-Canvas Assistant Turn */}
          {sending && (
            <div className="flex flex-col items-start">
              <div className="w-full min-w-0 text-[14px]">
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
                  <span className="live-tool-shine inline-flex items-center gap-2 text-[13px]">
                    {t('visitor.checkingStatus')}
                  </span>
                )}
                {liveCards.length > 0 && (
                  <div className="mt-3 max-w-[34rem] space-y-2">
                    {liveCards.map((c, idx) => (
                      <StructuredCard
                        key={`live-${c.type ?? 'order'}-${c.order_id}-${idx}`}
                        card={c}
                        compact={embedMode}
                      />
                    ))}
                  </div>
                )}
              </div>
            </div>
          )}

          {/* Docked Confirmation / Approval Row */}
          {visibleApprovals.map((app) => {
            const isPending = app.status === 'pending'
            const isApproved = app.status === 'approved'
            return (
              <div
                key={app.id}
                className={cn(
                  'rounded-xl border px-4 py-3 text-[13px] transition-colors',
                  isPending
                    ? 'border-[var(--border)] bg-[var(--card)] shadow-2xs'
                    : isApproved
                      ? 'border-[var(--success)]/25 bg-[var(--success-surface)]'
                      : 'border-[var(--border)] bg-[var(--secondary)]',
                )}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <ShieldCheck
                      className={cn(
                        'h-4 w-4 shrink-0',
                        isPending
                          ? 'text-[var(--primary)]'
                          : isApproved
                            ? 'text-[var(--success)]'
                            : 'text-[var(--muted-foreground)]',
                      )}
                    />
                    <span className="font-medium text-[var(--foreground)]">
                      {isPending
                        ? app.kind === 'confirmation'
                          ? t('visitor.approvalConfirmTitle')
                          : t('visitor.approvalReviewTitle')
                        : isApproved
                          ? t('visitor.approvalApprovedTitle')
                          : t('visitor.approvalRejectedTitle')}
                    </span>
                  </div>
                  <span
                    className={cn(
                      'inline-flex items-center gap-1.5 text-[11.5px] font-medium',
                      isPending
                        ? 'text-[var(--primary)]'
                        : isApproved
                          ? 'text-[var(--success-foreground)]'
                          : 'text-[var(--error-foreground)]',
                    )}
                  >
                    <span
                      className={cn(
                        'h-1.5 w-1.5 rounded-full',
                        isPending
                          ? 'bg-[var(--primary)]'
                          : isApproved
                            ? 'bg-[var(--success)]'
                            : 'bg-[var(--error)]',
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
                <p className="mt-1.5 leading-relaxed text-[var(--muted-foreground)]">
                  {app.summary}
                </p>
                {!isPending && (
                  <div className="mt-2 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--border)]/60 pt-1.5 text-[11.5px] text-[var(--muted-foreground)]">
                    <span>
                      {app.decision_note
                        ? t('visitor.approvalNote', { note: app.decision_note })
                        : ' '}
                    </span>
                    <span className="rounded bg-[var(--card)]/70 px-1.5 py-0.5 text-[10.5px] font-medium">
                      {t('visitor.approvalLockedTerminal')}
                    </span>
                  </div>
                )}
                {isPending && app.kind === 'confirmation' && (
                  <div className="mt-3 flex items-center gap-2">
                    <button
                      type="button"
                      disabled={decidingApprovalId === app.id}
                      onClick={() => void onConfirmApproval(app.id, true)}
                      className="inline-flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-3 text-[12px] font-medium text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-60"
                    >
                      {decidingApprovalId === app.id ? (
                        <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      ) : (
                        <CheckCircle2 className="h-3.5 w-3.5" />
                      )}
                      {t('visitor.approvalConfirm')}
                    </button>
                    <button
                      type="button"
                      disabled={decidingApprovalId === app.id}
                      onClick={() => void onConfirmApproval(app.id, false)}
                      className="inline-flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[12px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-60"
                    >
                      <XCircle className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                      {t('visitor.approvalCancel')}
                    </button>
                  </div>
                )}
              </div>
            )
          })}

          {/* Inline Resolved Session Divider */}
          {conversationResolved && !sending && (
            <div className="pt-2" data-testid="resolved-session-divider">
              <div className="flex items-center gap-3">
                <div className="h-px flex-1 bg-[var(--border)]" />
                <span className="flex items-center gap-2 text-[11.5px] font-medium text-[var(--muted-foreground)]">
                  <span>{t('visitor.sessionEndedDivider')}</span>
                  {!csatSubmitted && onOpenCsat && (
                    <>
                      <span aria-hidden="true">·</span>
                      <button
                        type="button"
                        onClick={onOpenCsat}
                        className="cursor-pointer font-medium text-[var(--primary)] transition-colors hover:underline"
                      >
                        {t('visitor.rateSessionLink')}
                      </button>
                    </>
                  )}
                </span>
                <div className="h-px flex-1 bg-[var(--border)]" />
              </div>
              <p className="mt-1.5 text-center text-[11px] text-[var(--muted-foreground)]">
                {t('visitor.continueAfterResolvedHint')}
              </p>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
