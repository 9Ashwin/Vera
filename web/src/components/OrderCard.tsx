import { Package, Truck, CheckCircle2, RotateCcw, ChevronRight, AlertTriangle, FileText } from 'lucide-react'
import type { OrderCard as OrderCardData } from '@/lib/types'
import type { RichOrderCard } from '@/lib/commerceTypes'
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
  const richOrder = order as RichOrderCard
  const parcels = Array.isArray(richOrder.parcels) ? richOrder.parcels : []
  const pb = richOrder.payment_breakdown
  const hasCompositePay = Boolean(pb && (pb.coupon_discount_cny > 0 || pb.balance_deducted_cny > 0))
  const snap = richOrder.item_snapshot
  const isFulfillmentUncertain = richOrder.fulfillment_state === 'fulfillment_uncertain'
  const deliveredParcels = parcels.filter((p) => p.status === 'delivered').length
  const exceptionParcels = parcels.filter((p) => p.status === 'exception').length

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
        <div className="flex flex-wrap items-center gap-1.5">
          {isFulfillmentUncertain && (
            <span className="inline-flex items-center gap-0.5 rounded bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--warning-foreground)]">
              <AlertTriangle className="h-2.5 w-2.5 shrink-0" />
              {t('order.fulfillmentUncertain')}
            </span>
          )}
          {richOrder.invoice_status && richOrder.invoice_status !== 'voided' && (
            <span className="inline-flex items-center gap-0.5 rounded bg-[var(--secondary)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--muted-foreground)]">
              <FileText className="h-2.5 w-2.5 shrink-0" />
              {richOrder.invoice_status === 'issued' ? t('order.invoiceIssued') : t('order.invoicePending')}
            </span>
          )}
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

      {(hasCompositePay || parcels.length > 1) && (
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[10.5px]">
          {hasCompositePay && pb && (
            <span className="rounded border border-[var(--border)] bg-[var(--secondary)] px-1.5 py-0.5 text-[var(--muted-foreground)] tabular-nums">
              {t('order.compositePayBadge', {
                cash: pb.cash_paid_cny.toFixed(0),
                balance: pb.balance_deducted_cny.toFixed(0),
                coupon: pb.coupon_discount_cny.toFixed(0),
              })}
            </span>
          )}
          {parcels.length > 1 && (
            <span className="rounded border border-[var(--border)] bg-[var(--secondary)] px-1.5 py-0.5 text-[var(--muted-foreground)]">
              {t('order.multiParcelSummary', {
                total: parcels.length,
                delivered: deliveredParcels,
                exception: exceptionParcels,
              })}
            </span>
          )}
        </div>
      )}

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

      {snap && (
        <details
          className="mt-2 border-t border-[var(--border)] pt-1.5 text-[11px] text-[var(--muted-foreground)]"
          onClick={(e) => e.stopPropagation()}
        >
          <summary
            onClick={(e) => e.stopPropagation()}
            className="cursor-pointer select-none font-medium text-[var(--foreground)]/85 hover:text-[var(--primary)]"
          >
            {t('order.viewSnapshot')}
          </summary>
          <div className="mt-1.5 space-y-1 rounded-lg bg-[var(--secondary)] p-2 text-[10.5px]">
            {snap.specs && snap.specs.length > 0 && (
              <div>
                <span className="font-medium text-[var(--foreground)]">{t('order.snapshotSpecs')}：</span>
                {snap.specs.join(' · ')}
              </div>
            )}
            {snap.warranty_policy && (
              <div>
                <span className="font-medium text-[var(--foreground)]">{t('order.snapshotWarranty')}：</span>
                {snap.warranty_policy}
              </div>
            )}
            <div className="flex items-center justify-between gap-2 text-[var(--muted-foreground)] tabular-nums">
              {snap.unit_price_cny !== undefined && (
                <span>
                  {t('order.snapshotPrice')} ¥{snap.unit_price_cny.toFixed(2)} ×{snap.quantity ?? 1}
                </span>
              )}
              {snap.captured_at && <span>{snap.captured_at}</span>}
            </div>
          </div>
        </details>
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
