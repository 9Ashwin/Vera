import type { RefObject } from 'react'
import { Lock, Scissors } from 'lucide-react'
import { useI18n } from '@/i18n'
import { parseSessionSummaryNote } from '@/lib/sessionSummary'
import type { ChatMessage, OperatorProfile, UploadedAttachment } from '@/lib/types'
import { UserAvatar, cn, formatTime } from '@vera/ui'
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
import { TimelineMinimap, type TimelineTurnSummary } from '@/components/TimelineMinimap'
import { ResolvedSummaryCard } from '@/components/workbench/ResolveSummaryModal'

interface WorkbenchTimelineProps {
  timelineRef: RefObject<HTMLDivElement | null>
  messages: ChatMessage[]
  activeVisitorName: string
  profile?: OperatorProfile | null
  showMinimap: boolean
  timelineTurns: TimelineTurnSummary[]
  activeTurnId: string | null
  highlightedTurnId: string | null
  showScrollBottom: boolean
  onJumpToTurn: (turnId: string) => void
  onUpdateActiveTurnFromScroll: () => void
  onShowScrollBottomChange: (show: boolean) => void
  onScrollToBottom: () => void
  onOpenLightbox: (url: string) => void
  onSelectCitation: (citation: CitationMeta) => void
}

export function WorkbenchTimeline({
  timelineRef,
  messages,
  activeVisitorName,
  profile,
  showMinimap,
  timelineTurns,
  activeTurnId,
  highlightedTurnId,
  showScrollBottom,
  onJumpToTurn,
  onUpdateActiveTurnFromScroll,
  onShowScrollBottomChange,
  onScrollToBottom,
  onOpenLightbox,
  onSelectCitation,
}: WorkbenchTimelineProps) {
  const { locale, t } = useI18n()

  return (
    <div className="relative min-h-0 flex-1 overflow-hidden">
      {showMinimap && (
        <TimelineMinimap
          turns={timelineTurns}
          activeTurnId={activeTurnId}
          onSelectTurn={onJumpToTurn}
          noReplyLabel={t('minimap.noReply')}
        />
      )}

      <div
        ref={timelineRef}
        onScroll={(e) => {
          const el = e.currentTarget
          const distFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
          onShowScrollBottomChange(distFromBottom > 140)
          onUpdateActiveTurnFromScroll()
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
              const resolvedParsed =
                meta.event === 'conversation_resolved'
                  ? parseSessionSummaryNote(typeof meta.note === 'string' ? meta.note : '')
                  : null
              return (
                <div key={m.id} className="space-y-4">
                  {dayDividerEl}
                  <div className="flex flex-col items-center py-0.5">
                    <span className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--secondary)] px-3 py-1 text-[11px] text-[var(--muted-foreground)]">
                      <span>{m.content}</span>
                      <span className="text-[10px] opacity-75 tabular-nums">
                        {formatTime(m.created_at)}
                      </span>
                    </span>
                    {resolvedParsed && (
                      <ResolvedSummaryCard
                        summary={resolvedParsed}
                        heading={t('wb.resolvedSummaryHeading')}
                        labels={{
                          background: t('wb.copilotFieldBackground'),
                          issue: t('wb.copilotFieldIssue'),
                          progress: t('wb.copilotFieldProgress'),
                          resolution: t('wb.copilotFieldResolution'),
                        }}
                      />
                    )}
                  </div>
                </div>
              )
            }

            if (m.role === 'visitor') {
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
                                    onClick={() => onOpenLightbox(att.url)}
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

            if (m.role === 'operator') {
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
                                onClick={() => onOpenLightbox(att.url)}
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

            return (
              <div key={m.id} className="space-y-4">
                {dayDividerEl}
                <div className="group/msg flex flex-col items-start">
                  <div className="w-full min-w-0">
                    <WorkLogRow toolSteps={toolSteps} reasoning={reasoning} latencyMs={latencyMs} />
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
                      onSelectCitation={onSelectCitation}
                    />
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      </div>
      <ScrollToBottomButton visible={showScrollBottom} onClick={onScrollToBottom} />
    </div>
  )
}
