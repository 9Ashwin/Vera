import { describe, expect, it } from 'vitest'
import { buildLifecycleStarterPrompts } from './visitorPrompts'
import type { OrderCard } from './types'

const sampleOrders: OrderCard[] = [
  {
    order_id: 'ORD-DELIV',
    item_name: 'Noise-Canceling Earbuds',
    amount_cny: 199,
    status: 'delivered',
    within_7day_return_window: true,
  },
  {
    order_id: 'ORD-STUCK',
    item_name: 'Smart Watch Ultra',
    amount_cny: 1299,
    status: 'in_transit',
    shipping_note: 'Parcel stagnant in transit hub',
  },
]

describe('buildLifecycleStarterPrompts', () => {
  it('ranks abnormal in-transit orders ahead of delivered orders in English mode', () => {
    const res = buildLifecycleStarterPrompts({
      locale: 'en',
      orders: sampleOrders,
      defaults: ['Return policy', 'Shipping protection'],
    })
    expect(res).toHaveLength(4)
    expect(res[0].kind).toBe('order')
    expect(res[0].orderId).toBe('ORD-STUCK')
    expect(res[0].label).toContain('Shipping alert')
    expect(res[1].orderId).toBe('ORD-DELIV')
    expect(res[1].label).toContain('Return / swap')
  })

  it('prefers server proactive order prompts in Chinese mode when present', () => {
    const res = buildLifecycleStarterPrompts({
      locale: 'zh',
      proactive: {
        greeting: 'hi',
        prompts: [
          { label: '物流异常核查 · ORD-STUCK', prompt: '核查 ORD-STUCK', kind: 'order', order_id: 'ORD-STUCK' },
          { label: '运费险怎么赔付？', prompt: '运费险赔付规则', kind: 'policy' },
        ],
      },
      orders: sampleOrders,
      defaults: ['默认问题'],
    })
    expect(res[0].label).toBe('物流异常核查 · ORD-STUCK')
    expect(res[0].kind).toBe('order')
  })

  it('augments Chinese mode with local customer orders when server proactive lacks order prompts', () => {
    const res = buildLifecycleStarterPrompts({
      locale: 'zh',
      proactive: {
        greeting: 'hi',
        prompts: [{ label: '运费险怎么赔付？', prompt: '运费险赔付规则', kind: 'policy' }],
      },
      orders: [sampleOrders[1]],
      defaults: ['默认问题'],
    })
    expect(res[0].orderId).toBe('ORD-STUCK')
    expect(res[1].label).toBe('运费险怎么赔付？')
  })
})
