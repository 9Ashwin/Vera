import { describe, expect, it } from 'vitest'
import { formatCouponRestoreLabel, localizeOrderTabLabel } from './commerceTypes'

describe('commerceTypes helpers', () => {
  it('localizes extended 6-tab order picker labels in Chinese and English', () => {
    expect(localizeOrderTabLabel('pending_shipment', '待发货/核验', 'en')).toBe('Pending')
    expect(localizeOrderTabLabel('invoiceable', '可开票', 'en')).toBe('Invoiceable')
    expect(localizeOrderTabLabel('invoiceable', 'Fallback', 'zh')).toBe('可开票')
    expect(localizeOrderTabLabel('custom', 'Custom Tab', 'zh')).toBe('Custom Tab')
  })

  it('formats coupon disposition statuses clearly without ambiguous jargon', () => {
    expect(formatCouponRestoreLabel('unlocked', 'zh')).toContain('解锁')
    expect(formatCouponRestoreLabel('forfeited', 'zh')).toContain('满减券')
    expect(formatCouponRestoreLabel('unlocked', 'en')).toContain('unlocked')
  })
})
