import { requestJSON } from '@/lib/http'
import type {
  StorefrontAuthResponse,
  StorefrontCatalogItem,
  StorefrontCheckoutInput,
  StorefrontOrder,
  StorefrontOrderTab,
  StorefrontSession,
  StorefrontShippingDetail,
} from './storefrontTypes'

const SESSION_KEY_PREFIX = 'vera:storefront:session:v2:'
const GUEST_ID_STORAGE_KEY = 'vera:storefront:guest_id:v1'

function sessionKey(workspaceSlug = 'default'): string {
  return `${SESSION_KEY_PREFIX}${workspaceSlug.trim() || 'default'}`
}

export function loadStoredGuestId(): string {
  try {
    return localStorage.getItem(GUEST_ID_STORAGE_KEY)?.trim() ?? ''
  } catch {
    return ''
  }
}

export function saveStoredGuestId(guestId: string): void {
  if (!guestId) return
  try {
    localStorage.setItem(GUEST_ID_STORAGE_KEY, guestId)
  } catch {
    // ignore storage quota errors
  }
}

export function loadStoredSession(workspaceSlug = 'default'): StorefrontSession | null {
  try {
    const key = sessionKey(workspaceSlug)
    const raw = localStorage.getItem(key)
    if (!raw) return null
    const parsed = JSON.parse(raw) as StorefrontSession | null
    if (!parsed || !parsed.token || !parsed.visitor?.external_id) return null
    if (parsed.expires_at && Date.parse(parsed.expires_at) <= Date.now() + 60_000) {
      localStorage.removeItem(key)
      return null
    }
    return parsed
  } catch {
    return null
  }
}

export function saveStoredSession(session: StorefrontSession, workspaceSlug?: string): void {
  try {
    const slug = workspaceSlug ?? session.workspace_slug ?? 'default'
    localStorage.setItem(sessionKey(slug), JSON.stringify({ ...session, workspace_slug: slug }))
  } catch {
    // ignore storage quota errors
  }
}

export function clearStoredSession(workspaceSlug = 'default'): void {
  try {
    localStorage.removeItem(sessionKey(workspaceSlug))
  } catch {
    // ignore
  }
}

export const storefrontApi = {
  listCatalog: (category = 'all') =>
    requestJSON<{ items: StorefrontCatalogItem[]; wecom_kf_url?: string }>(
      `/api/v1/storefront/catalog?category=${encodeURIComponent(category)}`,
    ),

  authGuest: (guestId?: string, workspace = 'default') =>
    requestJSON<StorefrontAuthResponse>('/api/v1/storefront/auth/guest', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ guest_id: guestId ?? '', workspace }),
    }),

  register: (payload: {
    handle: string
    display_name?: string
    password: string
    phone?: string
    default_address?: string
    workspace?: string
  }) =>
    requestJSON<StorefrontAuthResponse>('/api/v1/storefront/auth/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  login: (payload: { handle: string; password: string; workspace?: string }) =>
    requestJSON<StorefrontAuthResponse>('/api/v1/storefront/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  listOrders: (token: string, tab = 'all') =>
    requestJSON<{ orders: StorefrontOrder[]; tab: string; tabs: StorefrontOrderTab[] }>(
      `/api/v1/storefront/orders?tab=${encodeURIComponent(tab)}`,
      { headers: { 'X-Visitor-Token': token } },
    ),

  getShipping: (token: string, orderId: string) =>
    requestJSON<StorefrontShippingDetail>(
      `/api/v1/storefront/orders/${encodeURIComponent(orderId)}/shipping`,
      { headers: { 'X-Visitor-Token': token } },
    ),

  checkout: (token: string, input: StorefrontCheckoutInput) =>
    requestJSON<StorefrontOrder>('/api/v1/storefront/orders', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify(input),
    }),

  advanceOrder: (token: string, orderId: string, targetStatus = '') =>
    requestJSON<StorefrontOrder>(`/api/v1/storefront/orders/${encodeURIComponent(orderId)}/advance`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ target_status: targetStatus }),
    }),

  updateAddress: (token: string, defaultAddress: string) =>
    requestJSON<import('./storefrontTypes').StorefrontCustomer>('/api/v1/storefront/profile/address', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ default_address: defaultAddress }),
    }),
}
