import { useI18n } from '@/i18n'
import { WorkLogRow } from '@/components/ConversationTimeline'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { StructuredCard } from '@/components/StructuredCard'
import { cn } from '@/components/ui'
import type { RichCard, ToolStep } from '@/lib/types'

export function ArchivedSessionDivider({ compact = false }: { compact?: boolean }) {
  const { t } = useI18n()
  return (
    <div
      className={cn('flex items-center', compact ? 'gap-2.5 py-1' : 'gap-3 py-2')}
      data-testid="archived-session-divider"
    >
      <div className="h-px flex-1 bg-[var(--border)]" />
      <span
        className={cn(
          'font-medium text-[var(--muted-foreground)]',
          compact ? 'text-[11px]' : 'text-[11.5px]',
        )}
      >
        {t('visitor.sessionEndedDivider')}
      </span>
      <div className="h-px flex-1 bg-[var(--border)]" />
    </div>
  )
}

export function ResolvedSessionDivider({
  compact = false,
  csatSubmitted = false,
  onOpenCsat,
}: {
  compact?: boolean
  csatSubmitted?: boolean
  onOpenCsat?: () => void
}) {
  const { t } = useI18n()
  return (
    <div className={compact ? 'pt-1' : 'pt-2'} data-testid="resolved-session-divider">
      <div className={cn('flex items-center', compact ? 'gap-2.5' : 'gap-3')}>
        <div className="h-px flex-1 bg-[var(--border)]" />
        <span
          className={cn(
            'flex items-center gap-2 font-medium text-[var(--muted-foreground)]',
            compact ? 'text-[11px]' : 'text-[11.5px]',
          )}
        >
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
      <p
        className={cn(
          'text-center text-[var(--muted-foreground)]',
          compact ? 'mt-1 text-[10.5px]' : 'mt-1.5 text-[11px]',
        )}
      >
        {t('visitor.continueAfterResolvedHint')}
      </p>
    </div>
  )
}

export function LiveAssistantTurnContent({
  streamingReasoning,
  streamingText,
  liveSteps,
  liveCards,
  compact = false,
}: {
  streamingReasoning: string
  streamingText: string
  liveSteps: ToolStep[]
  liveCards: RichCard[]
  compact?: boolean
}) {
  const { t } = useI18n()
  return (
    <>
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
        <span
          className={cn(
            'live-tool-shine inline-flex items-center gap-2',
            compact ? 'text-[12.5px]' : 'text-[13px]',
          )}
        >
          {t('visitor.checkingStatus')}
        </span>
      )}
      {liveCards.length > 0 && (
        <div className={compact ? 'mt-2.5 space-y-2' : 'mt-3 max-w-[34rem] space-y-2'}>
          {liveCards.map((c, idx) => (
            <StructuredCard
              key={`live-${c.type ?? 'order'}-${c.order_id}-${idx}`}
              card={c}
              compact={compact}
            />
          ))}
        </div>
      )}
    </>
  )
}
