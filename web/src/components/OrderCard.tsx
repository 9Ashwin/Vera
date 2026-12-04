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
    in_transit: { label: t('order.statusInTransit'), tone: 'bg-sky-50 text-[#1D5FA7] border-sky-200/80' },
    delivered: { label: t('order.statusDelivered'), tone: 'bg-[#E6F3F2] text-[#0D6E6E] border-[#B9DEDC]' },
    refunded: { label: t('order.statusRefunded'), tone: 'bg-[#EEF1F4] text-[#4A5A60] border-[rgba(16,27,30,0.12)]' },
    return_requested: {
      label: t('order.statusReturnRequested'),
      tone: 'bg-amber-50 text-[#B45309] border-amber-200/80',
    },
  }

  const st = statusMeta[order.status] ?? {
    label: order.status,
    tone: 'bg-[#EEF1F4] text-[#4A5A60] border-[rgba(16,27,30,0.12)]',
  }

  return (
    <div
      className={cn(
        'rounded-xl border border-[rgba(16,27,30,0.09)] bg-white text-left transition-colors',
        compact ? 'p-3' : 'p-3.5',
        onSelect && 'cursor-pointer hover:border-[#0D6E6E]',
      )}
      onClick={() => onSelect?.(order)}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-[#64767E]">
          <Package className="h-3.5 w-3.5 text-[#0D6E6E]" />
          <span className="font-mono text-[#101B1E]">{order.order_id}</span>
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
          <span className="text-[12px] font-medium text-[#0D6E6E]">{t('order.sendCardHint')}</span>
        </div>
      )}
    </div>
  )
}
