import type { OrderCard, Principal } from './types'

export interface StorefrontCatalogItem {
  sku: string
  item_name: string
  price_cny: number
  available: number
  warehouse: string
  subtitle?: string
  description?: string
  category?: string
  image_url?: string
  specs?: string[]
  warranty_policy?: string
  updated_at?: string
}

export interface StorefrontCustomer {
  customer_id: string
  handle: string
  display_name: string
  phone?: string
  default_address?: string
  created_at?: string
}

export type StorefrontSessionMode = 'guest' | 'customer' | 'demo'

export interface StorefrontSession {
  mode: StorefrontSessionMode
  token: string
  expires_at?: string
  workspace_slug?: string
  visitor: Principal
  customer?: StorefrontCustomer
}

export interface StorefrontAuthResponse {
  mode: 'guest' | 'customer'
  token: string
  expires_at: string
  visitor: Principal
  customer?: StorefrontCustomer
}

export interface StorefrontCheckoutInput {
  sku: string
  quantity: number
  shipping_address: string
  recipient_name?: string
  note?: string
}

export interface StorefrontShipmentEvent {
  id: number
  order_id: string
  location: string
  status: string
  detail: string
  occurred_at: string
}

export interface StorefrontShippingDetail {
  order_id: string
  carrier: string
  tracking_no: string
  status: string
  shipping_address?: string
  shipping_note: string
  events?: StorefrontShipmentEvent[]
}

export interface StorefrontOrder extends OrderCard {
  sku?: string
  buyer_external_id?: string
  shipping_address?: string
  delivered_at?: string
}

export interface StorefrontOrderTab {
  id: string
  label: string
}
