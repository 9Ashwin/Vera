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
  return <OrderCard order={card as OrderCardData} compact={compact} />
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
        'overflow-hidden rounded-xl border bg-white text-left shadow-2xs',
        card.anomaly ? 'border-amber-200/90' : 'border-zinc-200/80',
      )}
    >
      <div
        className={cn(
          'flex items-center justify-between gap-2 border-b px-3 py-2',
          card.anomaly ? 'border-amber-100 bg-amber-50/70' : 'border-zinc-100 bg-zinc-50/70',
        )}
      >
        <div className="flex min-w-0 items-center gap-1.5">
          {card.anomaly ? (
            <AlertTriangle className="h-3.5 w-3.5 shrink-0 text-amber-600" />
          ) : (
            <Truck className="h-3.5 w-3.5 shrink-0 text-zinc-600" />
          )}
          <span className="truncate text-xs font-semibold text-zinc-900">
            {card.carrier || '物流轨迹'}
          </span>
          {card.tracking_no && (
            <span className="truncate font-mono text-[10px] text-zinc-500">{card.tracking_no}</span>
          )}
        </div>
        <span className="shrink-0 font-mono text-[10px] text-zinc-400">{card.order_id}</span>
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
                      ? 'bg-[#B45309] ring-2 ring-amber-100'
                      : cp.state === 'current'
                        ? 'bg-[#0D6E6E] ring-2 ring-[#E6F3F2]'
                        : 'bg-[#0F7B55]',
                  )}
                />
                {!isLast && <span className="mt-1 h-full w-px bg-zinc-200" />}
              </div>
              <div className="min-w-0 flex-1 pb-1">
                <div className="flex items-center justify-between gap-2">
                  <span
                    className={cn(
                      'text-xs font-medium',
                      cp.state === 'warning' ? 'text-amber-800' : 'text-zinc-900',
                    )}
                  >
                    {cp.title}
                  </span>
                  {cp.time && <span className="text-[10px] text-zinc-400">{cp.time}</span>}
                </div>
                {cp.detail && (
                  <p className="mt-0.5 text-[11px] leading-snug text-zinc-500">{cp.detail}</p>
                )}
              </div>
            </div>
          )
        })}

        {onAction && actions.length > 0 && (
          <div className="flex flex-wrap gap-1.5 border-t border-zinc-100 pt-2">
            {actions.map((act) => (
              <button
                key={act.id}
                type="button"
                onClick={() => onAction({ action_uri: act.action_uri, prompt: act.prompt })}
                className={cn(
                  'rounded-lg px-2.5 py-1 text-[11px] font-medium transition',
                  act.variant === 'primary'
                    ? 'bg-[#0D6E6E] text-white hover:bg-[#095757]'
                    : 'border border-[rgba(16,27,30,0.16)] bg-white text-[#101B1E] hover:bg-[#F6F7F9]',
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
    <div className="overflow-hidden rounded-xl border border-zinc-200/80 bg-white text-left shadow-2xs">
      <div className="border-b border-zinc-100 bg-zinc-50/70 px-3 py-2">
        <div className="flex items-center gap-1.5 text-xs font-semibold text-[#101B1E]">
          <ShieldCheck className="h-3.5 w-3.5 text-[#0D6E6E]" />
          <span>{card.title}</span>
        </div>
        {card.subtitle && <p className="mt-0.5 text-[11px] text-zinc-500">{card.subtitle}</p>}
      </div>

      <div className="divide-y divide-zinc-100">
        {options.map((opt) => (
          <button
            key={opt.id}
            type="button"
            disabled={!onAction}
            onClick={() => onAction?.({ action_uri: opt.action_uri, prompt: opt.prompt })}
            className="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left transition hover:bg-zinc-50 disabled:cursor-default disabled:hover:bg-white"
          >
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5">
                <CheckCircle2 className="h-3 w-3 shrink-0 text-zinc-400" />
                <span className="text-xs font-medium text-zinc-900">{opt.label}</span>
                {opt.badge && (
                  <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] font-medium text-zinc-600">
                    {opt.badge}
                  </span>
                )}
              </div>
              {opt.description && (
                <p className="mt-0.5 pl-4 text-[11px] leading-snug text-zinc-500">
                  {opt.description}
                </p>
              )}
            </div>
            {onAction && <ChevronRight className="h-3.5 w-3.5 shrink-0 text-zinc-400" />}
          </button>
        ))}
      </div>
    </div>
  )
}
