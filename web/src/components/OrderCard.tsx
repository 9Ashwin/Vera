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

  const statusMeta: Record<string, { label: string; dot: string; text: string }> = {
    in_transit: { label: t('order.statusInTransit'), dot: 'bg-[#2563EB]', text: 'text-[#1D4ED8]' },
    delivered: { label: t('order.statusDelivered'), dot: 'bg-emerald-500', text: 'text-emerald-700' },
    refunded: { label: t('order.statusRefunded'), dot: 'bg-slate-400', text: 'text-[#475569]' },
    return_requested: {
      label: t('order.statusReturnRequested'),
      dot: 'bg-amber-500',
      text: 'text-amber-700',
    },
  }

  const st = statusMeta[order.status] ?? {
    label: order.status,
    dot: 'bg-slate-400',
    text: 'text-[#475569]',
  }

  return (
    <div
      className={cn(
        'rounded-xl border border-slate-200/80 bg-white text-left transition-colors',
        compact ? 'p-3' : 'p-3.5',
        onSelect && 'cursor-pointer hover:border-[#2563EB]',
      )}
      onClick={() => onSelect?.(order)}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-[#64748B]">
          <Package className="h-3.5 w-3.5 text-[#2563EB]" />
          <span className="font-mono text-[#0F172A]">{order.order_id}</span>
        </div>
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
          <span className="text-[12px] font-medium text-[#2563EB]">{t('order.sendCardHint')}</span>
        </div>
      )}
    </div>
  )
}
