import { Package, Truck, CheckCircle2, RotateCcw } from 'lucide-react'
import type { OrderCard as OrderCardData } from '@/lib/types'
import { cn } from './ui'

const statusMeta: Record<string, { label: string; tone: string }> = {
  in_transit: { label: '运输中', tone: 'bg-sky-50 text-sky-700 border-sky-200' },
  delivered: { label: '已签收', tone: 'bg-emerald-50 text-emerald-700 border-emerald-200' },
  refunded: { label: '已退款', tone: 'bg-slate-100 text-slate-600 border-slate-200' },
  return_requested: { label: '退货中', tone: 'bg-amber-50 text-amber-700 border-amber-200' },
}

export function OrderCard({
  order,
  compact = false,
  onSelect,
}: {
  order: OrderCardData
  compact?: boolean
  onSelect?: (order: OrderCardData) => void
}) {
  const st = statusMeta[order.status] ?? {
    label: order.status,
    tone: 'bg-slate-100 text-slate-700 border-slate-200',
  }

  return (
    <div
      className={cn(
        'rounded-xl border border-slate-200 bg-white text-left shadow-xs transition-colors',
        compact ? 'p-2.5' : 'p-3.5',
        onSelect && 'cursor-pointer hover:border-teal-400 hover:bg-teal-50/30',
      )}
      onClick={() => onSelect?.(order)}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1.5 text-xs font-medium text-slate-500">
          <Package className="h-3.5 w-3.5 text-teal-600" />
          <span className="font-mono text-slate-700">{order.order_id}</span>
        </div>
        <span className={cn('inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium', st.tone)}>
          {order.status === 'in_transit' && <Truck className="h-3 w-3" />}
          {order.status === 'delivered' && <CheckCircle2 className="h-3 w-3" />}
          {order.status === 'refunded' && <RotateCcw className="h-3 w-3" />}
          {st.label}
        </span>
      </div>

      <div className="mt-1.5 flex items-baseline justify-between gap-3">
        <div className="truncate text-sm font-semibold text-slate-900">{order.item_name}</div>
        <div className="shrink-0 font-mono text-sm font-semibold text-teal-700">
          ¥{Number(order.amount_cny ?? 0).toFixed(2)}
        </div>
      </div>

      {(order.carrier || order.shipping_note) && (
        <div className="mt-2 space-y-0.5 border-t border-slate-100 pt-1.5 text-[11px] text-slate-500">
          {order.carrier && (
            <div className="flex items-center justify-between gap-2">
              <span>{order.carrier}</span>
              {order.tracking_no && <span className="font-mono text-slate-600">{order.tracking_no}</span>}
            </div>
          )}
          {order.shipping_note && <div className="text-slate-600">{order.shipping_note}</div>}
        </div>
      )}

      {onSelect && (
        <div className="mt-2 flex justify-end">
          <span className="text-[11px] font-medium text-teal-700">点击发送订单卡片 →</span>
        </div>
      )}
    </div>
  )
}
