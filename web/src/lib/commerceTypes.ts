import type {
  AfterSalesOptionsCard,
  CRMProfileResponse,
  LogisticsTimelineCard,
  OrderCard,
} from '@/lib/types'

export interface PaymentBreakdown {
  subtotal_cny: number
  coupon_discount_cny: number
  balance_deducted_cny: number
  shipping_fee_cny: number
  cash_paid_cny: number
}

export interface RefundBreakdown {
  refund_mode: 'full' | 'partial' | string
  cash_refund_cny: number
  cash_refund_status: string
  balance_refund_cny: number
  balance_refund_status: string
  coupon_restore_status: string
  shipping_refund_cny: number
  parcel_id?: string
}

export interface OrderItemSnapshot {
  sku?: string
  item_name?: string
  specs?: string[]
  unit_price_cny?: number
  quantity?: number
  image_url?: string
  warranty_policy?: string
  captured_at?: string
}

export interface ShipmentEventItem {
  id?: number
  order_id?: string
  parcel_id?: string
  location: string
  status: string
  detail: string
  occurred_at: string
}

export interface OrderParcel {
  parcel_id: string
  order_id?: string
  warehouse?: string
  carrier: string
  tracking_no?: string
  items_summary: string
  status: 'pending_shipment' | 'in_transit' | 'delivered' | 'exception' | string
  shipping_note?: string
  delivered_at?: string
  events?: ShipmentEventItem[]
}

export interface RichOrderCard extends OrderCard {
  shipping_address?: string
  payment_breakdown?: PaymentBreakdown
  refund_breakdown?: RefundBreakdown
  item_snapshot?: OrderItemSnapshot
  fulfillment_state?: string
  parcels?: OrderParcel[]
  invoice_status?: string
}

export interface RichLogisticsTimelineCard extends LogisticsTimelineCard {
  fulfillment_state?: string
  parcels?: OrderParcel[]
}

export interface InvoiceProfileItem {
  profile_id: string
  buyer_external_id: string
  title_type: string
  title: string
  tax_id?: string
  email?: string
  is_default: boolean
}

export interface InvoiceCardPayload {
  type: 'invoice_card'
  order_id: string
  item_name?: string
  amount_cny?: number
  order_status?: string
  invoice_id?: string
  title?: string
  tax_id?: string
  invoice_type?: string
  email?: string
  status: string
  red_status?: string
  pdf_url?: string
  saved_profiles?: InvoiceProfileItem[]
}

export type ExtendedRichCard =
  | RichOrderCard
  | RichLogisticsTimelineCard
  | AfterSalesOptionsCard
  | InvoiceCardPayload

export interface ServiceHoursHint {
  enabled: boolean
  is_online: boolean
  summary: string
  timezone: string
  off_hours_message?: string
}

export interface CRMPiiMasking {
  masked: boolean
  can_reveal: boolean
}

export interface RichCRMProfileResponse extends Omit<CRMProfileResponse, 'visitor' | 'orders'> {
  visitor: CRMProfileResponse['visitor'] & {
    phone_masked?: string
  }
  pii_masking?: CRMPiiMasking
  orders: RichOrderCard[]
}

export interface CRMRevealRequest {
  field: 'phone' | 'shipping_address'
  order_id?: string
  reason?: string
}

export interface CRMRevealResponse {
  field: 'phone' | 'shipping_address'
  order_id?: string
  value: string
  expires_in_seconds: number
}

const ORDER_TAB_LABELS: Record<string, { zh: string; en: string }> = {
  all: { zh: '全部订单', en: 'All' },
  pending_shipment: { zh: '待发货/核验', en: 'Pending' },
  in_transit: { zh: '运输中', en: 'In Transit' },
  delivered: { zh: '已签收', en: 'Delivered' },
  after_sales: { zh: '售后中', en: 'After-Sales' },
  invoiceable: { zh: '可开票', en: 'Invoiceable' },
}

export function localizeOrderTabLabel(tabId: string, fallback: string, locale: 'zh' | 'en'): string {
  const hit = ORDER_TAB_LABELS[tabId]
  if (hit) return locale === 'en' ? hit.en : hit.zh
  return fallback
}

export function formatCouponRestoreLabel(status: string, locale: 'zh' | 'en'): string {
  switch (status) {
    case 'unlocked':
      return locale === 'en' ? 'Coupon unlocked & restored' : '优惠券已退回解锁'
    case 'restored':
      return locale === 'en' ? 'Coupon restored' : '优惠券已退回'
    case 'forfeited':
      return locale === 'en' ? 'Threshold coupon forfeited on partial refund' : '部分退未达门槛，满减券扣回'
    default:
      return locale === 'en' ? 'No coupon' : '无用券'
  }
}
