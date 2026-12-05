import type { OrderCard, ProactivePrompt, ProactivePromptsResponse } from './types'

export interface StarterPromptItem {
  label: string
  prompt: string
  kind?: 'order' | 'policy' | 'handoff'
  orderId?: string
}

function hasLogisticsAnomaly(note?: string): boolean {
  const lower = (note ?? '').trim().toLowerCase()
  if (!lower) return false
  return ['异常', '滞留', '延误', '停滞', '超期', 'delay', 'stagnant'].some((kw) => lower.includes(kw))
}

function orderPriority(ord: OrderCard): number {
  switch (ord.status) {
    case 'in_transit':
      return hasLogisticsAnomaly(ord.shipping_note) ? 0 : 1
    case 'pending_shipment':
    case 'paid':
      return 2
    case 'after_sales':
    case 'return_requested':
    case 'refund_pending':
    case 'return_pending':
      return 3
    case 'delivered':
      return ord.within_7day_return_window === false ? 5 : 4
    case 'refunded':
      return 6
    default:
      return 7
  }
}

function buildOrderPromptFromCard(ord: OrderCard, locale: 'zh' | 'en'): StarterPromptItem | null {
  const prio = orderPriority(ord)
  if (locale === 'en') {
    switch (ord.status) {
      case 'in_transit':
        return prio === 0
          ? {
              label: `Shipping alert · ${ord.order_id}`,
              prompt: `Please check the delivery delay or anomaly for order ${ord.order_id} (${ord.item_name}).`,
              kind: 'order',
              orderId: ord.order_id,
            }
          : {
              label: `Track parcel · ${ord.order_id}`,
              prompt: `What is the latest tracking status for order ${ord.order_id}?`,
              kind: 'order',
              orderId: ord.order_id,
            }
      case 'pending_shipment':
      case 'paid':
        return {
          label: `Dispatch ETA · ${ord.order_id}`,
          prompt: `When will order ${ord.order_id} (${ord.item_name}) ship, and can I update the shipping address?`,
          kind: 'order',
          orderId: ord.order_id,
        }
      case 'after_sales':
      case 'return_requested':
      case 'refund_pending':
      case 'return_pending':
        return {
          label: `After-sales · ${ord.order_id}`,
          prompt: `What is the current refund or return status for order ${ord.order_id}?`,
          kind: 'order',
          orderId: ord.order_id,
        }
      case 'delivered':
        return ord.within_7day_return_window === false
          ? {
              label: `Warranty help · ${ord.order_id}`,
              prompt: `Order ${ord.order_id} (${ord.item_name}) is past the 7-day return window; what warranty or quality support applies?`,
              kind: 'order',
              orderId: ord.order_id,
            }
          : {
              label: `Return / swap · ${ord.order_id}`,
              prompt: `Can I request a return or exchange for order ${ord.order_id} (${ord.item_name})?`,
              kind: 'order',
              orderId: ord.order_id,
            }
      case 'refunded':
        return {
          label: `Refund ETA · ${ord.order_id}`,
          prompt: `Order ${ord.order_id} is refunded. When will the amount arrive back in my payment method?`,
          kind: 'order',
          orderId: ord.order_id,
        }
      default:
        return null
    }
  }

  switch (ord.status) {
    case 'in_transit':
      return prio === 0
        ? {
            label: `物流异常核查 · ${ord.order_id}`,
            prompt: `订单 ${ord.order_id}（${ord.item_name}）物流出现异常，帮我核查一下当前状态和处理方案`,
            kind: 'order',
            orderId: ord.order_id,
          }
        : {
            label: `查物流 · ${ord.order_id}`,
            prompt: `帮我查一下订单 ${ord.order_id} 的最新物流进度`,
            kind: 'order',
            orderId: ord.order_id,
          }
    case 'pending_shipment':
    case 'paid':
      return {
        label: `催发货/改地址 · ${ord.order_id}`,
        prompt: `订单 ${ord.order_id}（${ord.item_name}）什么时候发货？如果需要修改收货地址怎么处理？`,
        kind: 'order',
        orderId: ord.order_id,
      }
    case 'after_sales':
    case 'return_requested':
    case 'refund_pending':
    case 'return_pending':
      return {
        label: `查售后进度 · ${ord.order_id}`,
        prompt: `帮我查一下订单 ${ord.order_id} 当前的售后退款处理进度`,
        kind: 'order',
        orderId: ord.order_id,
      }
    case 'delivered':
      return ord.within_7day_return_window === false
        ? {
            label: `查售后/保修 · ${ord.order_id}`,
            prompt: `订单 ${ord.order_id}（${ord.item_name}）已过7天无理由期，如遇质量问题如何申请售后或保修？`,
            kind: 'order',
            orderId: ord.order_id,
          }
        : {
            label: `申请退换 · ${ord.order_id}`,
            prompt: `我想了解订单 ${ord.order_id}（${ord.item_name}）能否申请退货退款`,
            kind: 'order',
            orderId: ord.order_id,
          }
    case 'refunded':
      return {
        label: `退款到账查询 · ${ord.order_id}`,
        prompt: `订单 ${ord.order_id} 已退款，款项大概多久原路到账？`,
        kind: 'order',
        orderId: ord.order_id,
      }
    default:
      return null
  }
}

export function buildLifecycleStarterPrompts({
  locale,
  proactive,
  orders,
  widgetPrompts,
  defaults,
}: {
  locale: 'zh' | 'en'
  proactive?: ProactivePromptsResponse | null
  orders?: OrderCard[]
  widgetPrompts?: string[]
  defaults: string[]
}): StarterPromptItem[] {
  const out: StarterPromptItem[] = []
  const seen = new Set<string>()
  const pushUnique = (item: StarterPromptItem | null) => {
    if (!item || !item.label.trim() || !item.prompt.trim() || out.length >= 4) return
    const key = `${item.label.trim()}|${item.prompt.trim()}`
    if (seen.has(key)) return
    seen.add(key)
    out.push(item)
  }

  const rankedOrders = [...(orders ?? [])].sort((a, b) => orderPriority(a) - orderPriority(b))

  if (locale === 'zh' && proactive?.prompts?.length) {
    const serverOrderPrompts = proactive.prompts.filter((p) => p.kind === 'order')
    if (serverOrderPrompts.length > 0) {
      for (const p of proactive.prompts) {
        pushUnique({
          label: p.label,
          prompt: p.prompt,
          kind: p.kind,
          orderId: p.order_id,
        })
      }
      return out
    }
  }

  let orderAdded = 0
  for (const ord of rankedOrders) {
    if (orderAdded >= 2) break
    const built = buildOrderPromptFromCard(ord, locale)
    if (built) {
      pushUnique(built)
      orderAdded++
    }
  }

  if (locale === 'zh' && proactive?.prompts?.length) {
    for (const p of proactive.prompts as ProactivePrompt[]) {
      pushUnique({
        label: p.label,
        prompt: p.prompt,
        kind: p.kind,
        orderId: p.order_id,
      })
    }
    return out
  }

  const fallbackPool = widgetPrompts?.length ? widgetPrompts : defaults
  for (const q of fallbackPool) {
    pushUnique({ label: q, prompt: q, kind: 'policy' })
  }
  return out
}
