import { Package, Truck, CheckCircle2, RotateCcw } from 'lucide-react'
import type { OrderCard as OrderCardData } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn } from './ui'

export function OrderCard({
  order,
  compact = false,
  onSelect,
}: {
  order: OrderCardData
  compact?: boolean
  onSelect?: (order: OrderCardData) => void
}) {
  const { t } = useI18n()

  const statusMeta: Record<string, { label: string; tone: string }> = {
    in_transit: { label: t('order.statusInTransit'), tone: 'bg-sky-50 text-sky-700 border-sky-200/80' },
    delivered: { label: t('order.statusDelivered'), tone: 'bg-indigo-50 text-indigo-700 border-indigo-200/80' },
    refunded: { label: t('order.statusRefunded'), tone: 'bg-zinc-100 text-zinc-600 border-zinc-200' },
    return_requested: {
      label: t('order.statusReturnRequested'),
      tone: 'bg-amber-50 text-amber-700 border-amber-200/80',
    },
  }

  const st = statusMeta[order.status] ?? {
    label: order.status,
    tone: 'bg-zinc-100 text-zinc-700 border-zinc-200',
  }

  return (
    <div
      className={cn(
        'rounded-xl border border-zinc-200/90 bg-white text-left shadow-2xs transition-all',
        compact ? 'p-3' : 'p-3.5',
        onSelect && 'cursor-pointer hover:border-indigo-300 hover:shadow-sm',
      )}
      onClick={() => onSelect?.(order)}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-zinc-500">
          <Package className="h-3.5 w-3.5 text-indigo-600" />
          <span className="font-mono text-zinc-700">{order.order_id}</span>
        </div>
        <span
          className={cn(
            'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium',
            st.tone,
          )}
        >
          {order.status === 'in_transit' && <Truck className="h-3 w-3" />}
          {order.status === 'delivered' && <CheckCircle2 className="h-3 w-3" />}
          {order.status === 'refunded' && <RotateCcw className="h-3 w-3" />}
          {st.label}
        </span>
      </div>

      <div className="mt-1.5 flex items-baseline justify-between gap-3">
        <div className="truncate text-sm font-semibold text-zinc-900">{order.item_name}</div>
        <div className="shrink-0 font-mono text-sm font-semibold text-zinc-900 tabular-nums">
          ¥{Number(order.amount_cny ?? 0).toFixed(2)}
        </div>
      </div>

      {(order.carrier || order.shipping_note) && (
        <div className="mt-2 space-y-0.5 border-t border-zinc-100 pt-1.5 text-[11px] text-zinc-500">
          {order.carrier && (
            <div className="flex items-center justify-between gap-2">
              <span>{order.carrier}</span>
              {order.tracking_no && <span className="font-mono text-zinc-600">{order.tracking_no}</span>}
            </div>
          )}
          {order.shipping_note && <div className="text-zinc-600">{order.shipping_note}</div>}
        </div>
      )}

      {onSelect && (
        <div className="mt-2 flex justify-end">
          <span className="text-[11px] font-medium text-indigo-600">{t('order.sendCardHint')}</span>
        </div>
      )}
    </div>
  )
}
