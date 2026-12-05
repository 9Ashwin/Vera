import { AlertTriangle, CheckCircle2, ChevronRight, ShieldCheck, Truck } from 'lucide-react'
import { OrderCard } from '@/components/OrderCard'
import type {
  AfterSalesOptionsCard,
  LogisticsTimelineCard,
  OrderCard as OrderCardData,
  RichCard,
} from '@/lib/types'
import { cn } from '@/components/ui'

interface StructuredCardProps {
  card: RichCard
  compact?: boolean
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}

export function StructuredCard({ card, compact = false, onAction }: StructuredCardProps) {
  if (card.type === 'logistics_timeline') {
    return <LogisticsCardView card={card as LogisticsTimelineCard} onAction={onAction} />
  }
  if (card.type === 'after_sales_options') {
    return <AfterSalesOptionsView card={card as AfterSalesOptionsCard} onAction={onAction} />
  }
  const orderCard = card as OrderCardData
  return (
    <OrderCard
      order={orderCard}
      compact={compact}
      actionLabel={orderCard.select_label}
      onSelect={
        orderCard.selectable && orderCard.select_prompt && onAction
          ? () => onAction({ prompt: orderCard.select_prompt! })
          : undefined
      }
    />
  )
}

function LogisticsCardView({
  card,
  onAction,
}: {
  card: LogisticsTimelineCard
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}) {
  const checkpoints = Array.isArray(card.checkpoints) ? card.checkpoints : []
  const actions = Array.isArray(card.actions) ? card.actions : []

  return (
    <div
      className={cn(
        'overflow-hidden rounded-xl border bg-[var(--card)] text-left',
        card.anomaly ? 'border-[var(--warning)]/35' : 'border-[var(--border)]',
      )}
    >
      <div
        className={cn(
          'flex items-center justify-between gap-2 border-b px-3 py-2',
          card.anomaly
            ? 'border-[var(--warning)]/25 bg-[var(--warning-surface)]'
            : 'border-[var(--border)] bg-[var(--secondary)]',
        )}
      >
        <div className="flex min-w-0 items-center gap-1.5">
          {card.anomaly ? (
            <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-[var(--warning-foreground)]" />
          ) : (
            <Truck className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
          )}
          <span className="truncate text-xs font-semibold text-[var(--foreground)]">
            {card.carrier || '物流轨迹'}
          </span>
          {card.tracking_no && (
            <span className="truncate font-mono text-[10px] text-[var(--muted-foreground)]">
              {card.tracking_no}
            </span>
          )}
        </div>
        <span className="shrink-0 font-mono text-[10px] text-[var(--muted-foreground)]">
          {card.order_id}
        </span>
      </div>

      <div className="space-y-2.5 px-3 py-2.5">
        {checkpoints.map((cp, idx) => {
          const isLast = idx === checkpoints.length - 1
          return (
            <div key={`${cp.title}-${idx}`} className="relative flex gap-2.5">
              <div className="flex flex-col items-center">
                <span
                  className={cn(
                    'mt-1 h-2 w-2 shrink-0 rounded-full',
                    cp.state === 'warning'
                      ? 'bg-[var(--warning)] ring-2 ring-[var(--warning)]/20'
                      : cp.state === 'current'
                        ? 'bg-[var(--primary)] ring-2 ring-[var(--primary)]/20'
                        : 'bg-[var(--success)]',
                  )}
                />
                {!isLast && <span className="mt-1 h-full w-px bg-[var(--border)]" />}
              </div>
              <div className="min-w-0 flex-1 pb-1">
                <div className="flex items-center justify-between gap-2">
                  <span
                    className={cn(
                      'text-xs font-medium',
                      cp.state === 'warning'
                        ? 'text-[var(--warning-foreground)]'
                        : 'text-[var(--foreground)]',
                    )}
                  >
                    {cp.title}
                  </span>
                  {cp.time && <span className="text-[10px] text-[var(--muted-foreground)]">{cp.time}</span>}
                </div>
                {cp.detail && (
                  <p className="mt-0.5 text-[11px] leading-snug text-[var(--muted-foreground)]">
                    {cp.detail}
                  </p>
                )}
              </div>
            </div>
          )
        })}

        {onAction && actions.length > 0 && (
          <div className="flex flex-wrap gap-1.5 border-t border-[var(--border)] pt-2">
            {actions.map((act) => (
              <button
                key={act.id}
                type="button"
                onClick={() => onAction({ action_uri: act.action_uri, prompt: act.prompt })}
                className={cn(
                  'cursor-pointer rounded-lg px-2.5 py-1 text-[11px] font-medium transition-colors',
                  act.variant === 'primary'
                    ? 'bg-[var(--primary)] text-[var(--primary-foreground)] hover:brightness-105'
                    : 'border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] hover:bg-[var(--accent)]',
                )}
              >
                {act.label}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}

function AfterSalesOptionsView({
  card,
  onAction,
}: {
  card: AfterSalesOptionsCard
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}) {
  const options = Array.isArray(card.options) ? card.options : []

  return (
    <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] text-left">
      <div className="border-b border-[var(--border)] bg-[var(--secondary)] px-3 py-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--foreground)]">
          <ShieldCheck className="h-3.5 w-3.5 text-[var(--primary)]" />
          <span>{card.title}</span>
        </div>
        {card.subtitle && (
          <p className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{card.subtitle}</p>
        )}
      </div>

      <div className="divide-y divide-[var(--border)]">
        {options.map((opt) => (
          <button
            key={opt.id}
            type="button"
            disabled={!onAction}
            onClick={() => onAction?.({ action_uri: opt.action_uri, prompt: opt.prompt })}
            className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2.5 text-left transition-colors hover:bg-[var(--accent)] disabled:cursor-default disabled:hover:bg-transparent"
          >
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5">
                <CheckCircle2 className="h-3 w-3 shrink-0 text-[var(--muted-foreground)]" />
                <span className="text-xs font-medium text-[var(--foreground)]">{opt.label}</span>
                {opt.badge && (
                  <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--muted-foreground)]">
                    {opt.badge}
                  </span>
                )}
              </div>
              {opt.description && (
                <p className="mt-0.5 pl-4 text-[11px] leading-snug text-[var(--muted-foreground)]">
                  {opt.description}
                </p>
              )}
            </div>
            {onAction && <ChevronRight className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />}
          </button>
        ))}
      </div>
    </div>
  )
}
