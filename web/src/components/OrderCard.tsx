import { Package, Truck, CheckCircle2, RotateCcw, ChevronRight } from 'lucide-react'
import type { OrderCard as OrderCardData } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from './ui'

export function OrderCard({
  order,
  compact = false,
  actionLabel,
  lockedLabel,
  onSelect,
}: {
  order: OrderCardData
  compact?: boolean
  actionLabel?: string
  lockedLabel?: string
  onSelect?: (order: OrderCardData) => void
}) {
  const { t } = useI18n()

  const statusMeta: Record<string, { label: string; dot: string; text: string }> = {
    pending_shipment: {
      label: t('storefront.statusPendingShipment'),
      dot: 'bg-[var(--warning)]',
      text: 'text-[var(--warning-foreground)]',
    },
    paid: {
      label: t('storefront.statusPendingShipment'),
      dot: 'bg-[var(--warning)]',
      text: 'text-[var(--warning-foreground)]',
    },
    in_transit: { label: t('order.statusInTransit'), dot: 'bg-[var(--primary)]', text: 'text-[var(--primary)]' },
    delivered: { label: t('order.statusDelivered'), dot: 'bg-[var(--success)]', text: 'text-[var(--success-foreground)]' },
    refunded: { label: t('order.statusRefunded'), dot: 'bg-[var(--muted-foreground)]', text: 'text-[var(--muted-foreground)]' },
    return_requested: {
      label: t('order.statusReturnRequested'),
      dot: 'bg-[var(--warning)]',
      text: 'text-[var(--warning-foreground)]',
    },
  }

  const st = statusMeta[order.status] ?? {
    label: order.status,
    dot: 'bg-[var(--muted-foreground)]',
    text: 'text-[var(--muted-foreground)]',
  }

  const pastReturnWindow = order.status === 'delivered' && order.within_7day_return_window === false

  return (
    <div
      role={onSelect ? 'button' : undefined}
      tabIndex={onSelect ? 0 : undefined}
      className={cn(
        'rounded-xl border border-[var(--border)] bg-[var(--card)] text-left transition-colors',
        compact ? 'p-3' : 'p-3.5',
        onSelect && 'cursor-pointer hover:border-[var(--primary)]/50 hover:bg-[var(--accent)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--ring)]',
      )}
      onClick={() => onSelect?.(order)}
      onKeyDown={(e) => {
        if (onSelect && (e.key === 'Enter' || e.key === ' ')) {
          e.preventDefault()
          onSelect(order)
        }
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--muted-foreground)]">
          <Package className="h-3.5 w-3.5 text-[var(--primary)]" />
          <span className="font-mono text-[var(--foreground)]">{order.order_id}</span>
        </div>
        <div className="flex items-center gap-1.5">
          {pastReturnWindow && (
            <span className="rounded bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--warning-foreground)]">
              {t('order.pastReturnWindow')}
            </span>
          )}
          <span className={cn('inline-flex items-center gap-1.5 text-[11px] font-medium', st.text)}>
            {order.status === 'in_transit' ? (
              <Truck className="h-3 w-3" />
            ) : order.status === 'delivered' ? (
              <CheckCircle2 className="h-3 w-3" />
            ) : order.status === 'refunded' ? (
              <RotateCcw className="h-3 w-3" />
            ) : (
              <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
            )}
            {st.label}
          </span>
        </div>
      </div>

      <div className="mt-1.5 flex items-baseline justify-between gap-3">
        <div className="truncate text-sm font-semibold text-[var(--foreground)]">{order.item_name}</div>
        <div className="shrink-0 font-mono text-sm font-semibold text-[var(--foreground)] tabular-nums">
          ¥{Number(order.amount_cny ?? 0).toFixed(2)}
        </div>
      </div>

      {(order.carrier || order.shipping_note) && (
        <div className="mt-2 space-y-0.5 border-t border-[var(--border)] pt-1.5 text-[11px] text-[var(--muted-foreground)]">
          {order.carrier && (
            <div className="flex items-center justify-between gap-2">
              <span>{order.carrier}</span>
              {order.tracking_no && <span className="font-mono text-[var(--foreground)]/80">{order.tracking_no}</span>}
            </div>
          )}
          {order.shipping_note && <div className="text-[var(--muted-foreground)]">{order.shipping_note}</div>}
        </div>
      )}

      {onSelect ? (
        <div className="mt-2 flex items-center justify-end gap-0.5 text-[12px] font-medium text-[var(--primary)]">
          <span>{actionLabel || t('order.sendCardHint')}</span>
          {actionLabel && <ChevronRight className="h-3.5 w-3.5 shrink-0" />}
        </div>
      ) : (
        lockedLabel && (
          <div className="mt-2 flex items-center justify-end gap-1 text-[11px] font-medium text-[var(--muted-foreground)]">
            <CheckCircle2 className="h-3 w-3 shrink-0" />
            <span>{lockedLabel}</span>
          </div>
        )
      )}
    </div>
  )
}
