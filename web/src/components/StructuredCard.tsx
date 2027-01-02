import { AlertTriangle, CheckCircle2, ChevronRight, FileText, Package, ShieldCheck, Truck } from 'lucide-react'
import { useI18n } from '@/i18n'
import { OrderCard } from '@/components/OrderCard'
import type {
  AfterSalesOptionsCard,
  LogisticsTimelineCard,
  OrderCard as OrderCardData,
  RichCard,
} from '@/lib/types'
import type {
  InvoiceCardPayload,
  RichLogisticsTimelineCard,
} from '@/lib/commerceTypes'
import { cn } from '@/components/ui'

interface StructuredCardProps {
  card: RichCard
  compact?: boolean
  locked?: boolean
  selectedActionPrompt?: string
  lockedLabel?: string
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}

export function StructuredCard({
  card,
  compact = false,
  locked = false,
  selectedActionPrompt,
  lockedLabel,
  onAction,
}: StructuredCardProps) {
  const cardType = (card as { type?: string }).type
  if (cardType === 'invoice_card') {
    return <InvoiceCardView card={card as unknown as InvoiceCardPayload} />
  }
  if (card.type === 'logistics_timeline') {
    return (
      <LogisticsCardView
        card={card as LogisticsTimelineCard}
        locked={locked}
        selectedActionPrompt={selectedActionPrompt}
        lockedLabel={lockedLabel}
        onAction={onAction}
      />
    )
  }
  if (card.type === 'after_sales_options') {
    return (
      <AfterSalesOptionsView
        card={card as AfterSalesOptionsCard}
        locked={locked}
        selectedActionPrompt={selectedActionPrompt}
        lockedLabel={lockedLabel}
        onAction={onAction}
      />
    )
  }
  const orderCard = card as OrderCardData
  const canSelect = !locked && Boolean(orderCard.selectable && orderCard.select_prompt && onAction)
  return (
    <OrderCard
      order={orderCard}
      compact={compact}
      actionLabel={orderCard.select_label}
      lockedLabel={locked && orderCard.selectable && onAction ? lockedLabel : undefined}
      onSelect={canSelect ? () => onAction!({ prompt: orderCard.select_prompt! }) : undefined}
    />
  )
}

function LogisticsCardView({
  card,
  locked = false,
  selectedActionPrompt,
  lockedLabel,
  onAction,
}: {
  card: LogisticsTimelineCard
  locked?: boolean
  selectedActionPrompt?: string
  lockedLabel?: string
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}) {
  const richCard = card as RichLogisticsTimelineCard
  const parcels = Array.isArray(richCard.parcels) ? richCard.parcels : []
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
        {parcels.length > 1 && (
          <div className="space-y-2 border-b border-[var(--border)] pb-2.5">
            {parcels.map((parcel) => (
              <div
                key={parcel.parcel_id}
                className={cn(
                  'rounded-lg border p-2 text-[11px]',
                  parcel.status === 'exception'
                    ? 'border-[var(--warning)]/35 bg-[var(--warning-surface)]/45'
                    : 'border-[var(--border)] bg-[var(--secondary)]/60',
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="flex items-center gap-1 font-medium text-[var(--foreground)]">
                    <Package className="h-3 w-3 shrink-0 text-[var(--primary)]" />
                    {parcel.warehouse || parcel.parcel_id} · {parcel.carrier}
                  </span>
                  {parcel.tracking_no && (
                    <span className="font-mono text-[10px] text-[var(--muted-foreground)]">
                      {parcel.tracking_no}
                    </span>
                  )}
                </div>
                <div className="mt-0.5 text-[var(--foreground)]/85">{parcel.items_summary}</div>
                {parcel.shipping_note && (
                  <div className="mt-0.5 text-[var(--muted-foreground)]">{parcel.shipping_note}</div>
                )}
              </div>
            ))}
          </div>
        )}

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
          <div className="flex flex-wrap items-center gap-1.5 border-t border-[var(--border)] pt-2">
            {actions.map((act) => {
              const isChosen = Boolean(
                selectedActionPrompt &&
                  (act.prompt === selectedActionPrompt || act.action_uri === selectedActionPrompt),
              )
              return (
                <button
                  key={act.id}
                  type="button"
                  disabled={locked}
                  onClick={() => !locked && onAction({ action_uri: act.action_uri, prompt: act.prompt })}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-medium transition-colors',
                    locked
                      ? isChosen
                        ? 'border border-[var(--success-border)] bg-[var(--success-surface)] text-[var(--success-foreground)] cursor-default'
                        : 'border border-[var(--border)] bg-[var(--secondary)] text-[var(--muted-foreground)] opacity-60 cursor-default'
                      : act.variant === 'primary'
                        ? 'cursor-pointer bg-[var(--primary)] text-[var(--primary-foreground)] hover:brightness-105'
                        : 'cursor-pointer border border-[var(--border)] bg-[var(--card)] text-[var(--foreground)] hover:bg-[var(--accent)]',
                  )}
                >
                  {isChosen && <CheckCircle2 className="h-3 w-3 shrink-0" />}
                  {act.label}
                </button>
              )
            })}
            {locked && lockedLabel && (
              <span className="ml-auto text-[10.5px] font-medium text-[var(--muted-foreground)]">
                {lockedLabel}
              </span>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

function AfterSalesOptionsView({
  card,
  locked = false,
  selectedActionPrompt,
  lockedLabel,
  onAction,
}: {
  card: AfterSalesOptionsCard
  locked?: boolean
  selectedActionPrompt?: string
  lockedLabel?: string
  onAction?: (action: { action_uri?: string; prompt: string }) => void
}) {
  const options = Array.isArray(card.options) ? card.options : []
  const interactive = Boolean(onAction) && !locked

  return (
    <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] text-left">
      <div className="border-b border-[var(--border)] bg-[var(--secondary)] px-3 py-2">
        <div className="flex items-center justify-between gap-2 text-xs font-semibold text-[var(--foreground)]">
          <span className="flex items-center gap-1.5">
            <ShieldCheck className="h-3.5 w-3.5 text-[var(--primary)]" />
            <span>{card.title}</span>
          </span>
          {locked && onAction && lockedLabel && (
            <span className="rounded bg-[var(--card)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--muted-foreground)]">
              {lockedLabel}
            </span>
          )}
        </div>
        {card.subtitle && (
          <p className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{card.subtitle}</p>
        )}
      </div>

      <div className="divide-y divide-[var(--border)]">
        {options.map((opt) => {
          const isChosen = Boolean(
            selectedActionPrompt &&
              (opt.prompt === selectedActionPrompt || opt.action_uri === selectedActionPrompt),
          )
          return (
            <button
              key={opt.id}
              type="button"
              disabled={!interactive}
              onClick={() => interactive && onAction?.({ action_uri: opt.action_uri, prompt: opt.prompt })}
              className={cn(
                'flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left transition-colors',
                interactive
                  ? 'cursor-pointer hover:bg-[var(--accent)]'
                  : isChosen
                    ? 'cursor-default bg-[var(--success-surface)]'
                    : 'cursor-default opacity-70',
              )}
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5">
                  <CheckCircle2
                    className={cn(
                      'h-3 w-3 shrink-0',
                      isChosen ? 'text-[var(--success-foreground)]' : 'text-[var(--muted-foreground)]',
                    )}
                  />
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
              {interactive && <ChevronRight className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />}
            </button>
          )
        })}
      </div>
    </div>
  )
}

function InvoiceCardView({ card }: { card: InvoiceCardPayload }) {
  const { locale } = useI18n()
  const statusBadge =
    card.status === 'issued'
      ? locale === 'en' ? 'Issued' : '已开具'
      : card.status === 'pending'
        ? locale === 'en' ? 'VAT Review Pending' : '专票待财务审核'
        : card.status === 'voided'
          ? locale === 'en' ? 'Red-Flushed / Void' : '已红冲作废'
          : locale === 'en' ? 'Not Issued' : '未开票'

  return (
    <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] text-left">
      <div className="flex items-center justify-between gap-2 border-b border-[var(--border)] bg-[var(--secondary)] px-3 py-2">
        <div className="flex min-w-0 items-center gap-1.5">
          <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--primary)]" />
          <span className="truncate text-xs font-semibold text-[var(--foreground)]">
            {locale === 'en' ? 'E-Invoice' : '电子发票'} · {card.order_id}
          </span>
        </div>
        <span className="rounded bg-[var(--card)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--foreground)]">
          {statusBadge}
        </span>
      </div>
      <div className="space-y-1.5 px-3 py-2.5 text-[11.5px] text-[var(--muted-foreground)]">
        <div className="flex items-center justify-between gap-2 text-[var(--foreground)]">
          <span className="truncate font-medium">
            {card.title || (locale === 'en' ? 'Billing title pending' : '待填写发票抬头')}
          </span>
          {card.amount_cny !== undefined && (
            <span className="font-mono font-semibold tabular-nums">
              ¥{Number(card.amount_cny).toFixed(2)}
            </span>
          )}
        </div>
        {card.tax_id && (
          <div className="font-mono text-[11px]">
            {locale === 'en' ? 'Tax ID:' : '税号：'} {card.tax_id}
          </div>
        )}
        {card.red_status === 'red_issued' && (
          <div className="text-[11px] font-medium text-[var(--warning-foreground)]">
            {locale === 'en' ? 'Credit-note red-flush completed & reissued' : '已完成原票红冲并重开新票'}
          </div>
        )}
        {card.email && (
          <div>
            {locale === 'en' ? 'Delivery:' : '收票邮箱：'} {card.email}
          </div>
        )}
        {!card.invoice_id && (card.saved_profiles?.length ?? 0) > 0 && (
          <div className="rounded-lg bg-[var(--secondary)] px-2 py-1.5 text-[11px]">
            {locale === 'en' ? 'Saved billing profile:' : '常用抬头：'} {card.saved_profiles![0].title}
            {card.saved_profiles![0].tax_id ? ` (${card.saved_profiles![0].tax_id})` : ''}
          </div>
        )}
      </div>
    </div>
  )
}
