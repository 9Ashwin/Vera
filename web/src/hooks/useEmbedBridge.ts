import { useCallback, useEffect, useRef, useState } from 'react'
import type { OrderCard } from '@/lib/types'

export interface EmbedSessionHandle {
  id: string
  sig: string
  title: string
  updatedAt: string
}

export interface EmbedBridgeCallbacks {
  onToken?: (token: string) => void
  onContext?: (ctx: Record<string, unknown>) => void
  onOpenWithQuery?: (query: string) => void
  onSetLocale?: (locale: string) => void
  onSendProductCard?: (card: OrderCard) => void
  onRequestHuman?: () => void
  onTrackEvent?: (evt: {
    event_type?: string
    title?: string
    page_url?: string
    metadata?: Record<string, unknown>
  }) => void
}

export interface EmbedBridgeOptions {
  enabled?: boolean
  bootstrapEvent?: 'bootstrap_request' | 'ready' | 'none'
}

function getInitialParentOrigin(): string | null {
  if (typeof window === 'undefined') return null
  try {
    if (document.referrer) {
      const refOrigin = new URL(document.referrer).origin
      if (refOrigin && refOrigin !== 'null') return refOrigin
    }
  } catch {
    // ignore invalid referrer
  }
  return null
}

const MAX_HISTORY_SESSIONS = 30

function historyKey(channelId: string): string {
  return `vera:embed:history:${channelId}`
}

function visitorKey(channelId: string): string {
  return `vera:embed:visitor:${channelId}`
}

function readHistory(channelId: string): EmbedSessionHandle[] {
  if (!channelId) return []
  try {
    const raw = localStorage.getItem(historyKey(channelId))
    if (!raw) return []
    const parsed = JSON.parse(raw) as unknown
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter((item): item is EmbedSessionHandle => Boolean(item && typeof item === 'object' && 'id' in item && 'sig' in item))
      .slice(0, MAX_HISTORY_SESSIONS)
  } catch {
    return []
  }
}

function getOrCreateVisitorID(channelId: string): string {
  if (!channelId) return ''
  try {
    const existing = localStorage.getItem(visitorKey(channelId))
    if (existing) return existing
    const fresh =
      typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
        ? crypto.randomUUID()
        : `v-${Date.now()}-${Math.random().toString(16).slice(2, 10)}`
    localStorage.setItem(visitorKey(channelId), fresh)
    return fresh
  } catch {
    return `v-${Date.now()}`
  }
}

export function useEmbedBridge(
  channelId: string,
  callbacks: EmbedBridgeCallbacks,
  options?: EmbedBridgeOptions,
) {
  const enabled = options?.enabled ?? true
  const bootstrapEvent = options?.bootstrapEvent ?? 'bootstrap_request'

  const callbacksRef = useRef(callbacks)
  useEffect(() => {
    callbacksRef.current = callbacks
  }, [callbacks])

  const pinnedHostOriginRef = useRef<string | null>(enabled ? getInitialParentOrigin() : null)
  const [history, setHistory] = useState<EmbedSessionHandle[]>(() => readHistory(channelId))
  const [visitorID] = useState<string>(() => getOrCreateVisitorID(channelId))

  const postToHost = useCallback(
    (event: string, payload?: Record<string, unknown>) => {
      if (!enabled || typeof window === 'undefined' || !window.parent || window.parent === window) return
      const targetOrigin = pinnedHostOriginRef.current || window.location.origin
      if (!targetOrigin || targetOrigin === 'null') return
      try {
        window.parent.postMessage(
          {
            source: 'vera-embed',
            event,
            type: event,
            ...(channelId ? { channel_id: channelId } : {}),
            payload: payload ?? {},
          },
          targetOrigin,
        )
      } catch {
        // Ignore postMessage mismatch before host handshake completes
      }
    },
    [channelId, enabled],
  )

  useEffect(() => {
    if (!enabled) return
    const onMessage = (ev: MessageEvent) => {
      if (!ev.origin || ev.origin === 'null') return
      const data = ev.data as {
        source?: string
        target?: string
        type?: string
        action?: string
        token?: string
        channel_id?: string
        payload?: unknown
      } | null
      if (!data) return
      if (data.source !== 'vera-host' && data.target !== 'vera-embed') return
      if (data.channel_id && channelId && data.channel_id !== channelId) return

      if (!pinnedHostOriginRef.current) {
        pinnedHostOriginRef.current = ev.origin
      } else if (ev.origin !== pinnedHostOriginRef.current && ev.origin !== window.location.origin) {
        return
      }

      const kind = data.type || data.action || ''
      if (kind === 'provide_token' && typeof data.token === 'string' && data.token.trim()) {
        callbacksRef.current.onToken?.(data.token.trim())
      } else if (kind === 'set_context' && data.payload && typeof data.payload === 'object') {
        callbacksRef.current.onContext?.(data.payload as Record<string, unknown>)
      } else if (kind === 'open_with_query' && data.payload && typeof data.payload === 'object') {
        const q = (data.payload as { query?: unknown }).query
        if (typeof q === 'string' && q.trim()) {
          callbacksRef.current.onOpenWithQuery?.(q.trim())
        }
      } else if (kind === 'set_locale' && data.payload && typeof data.payload === 'object') {
        const loc = (data.payload as { locale?: unknown }).locale
        if (typeof loc === 'string' && loc.trim()) {
          callbacksRef.current.onSetLocale?.(loc.trim())
        }
      } else if ((kind === 'send_product_card' || kind === 'sendProductCard') && data.payload && typeof data.payload === 'object') {
        callbacksRef.current.onSendProductCard?.(data.payload as OrderCard)
      } else if (kind === 'request_human' || kind === 'requestHuman') {
        callbacksRef.current.onRequestHuman?.()
      } else if ((kind === 'track_event' || kind === 'trackEvent') && data.payload && typeof data.payload === 'object') {
        callbacksRef.current.onTrackEvent?.(
          data.payload as {
            event_type?: string
            title?: string
            page_url?: string
            metadata?: Record<string, unknown>
          },
        )
      }
    }

    window.addEventListener('message', onMessage)
    if (bootstrapEvent !== 'none' && window.parent && window.parent !== window) {
      // Initial handshake can target parent document referrer origin or same-origin
      let bootstrapTarget = window.location.origin
      const initialRef = getInitialParentOrigin()
      if (initialRef) {
        bootstrapTarget = initialRef
        pinnedHostOriginRef.current = initialRef
      }
      try {
        window.parent.postMessage(
          {
            source: 'vera-embed',
            event: bootstrapEvent,
            type: bootstrapEvent,
            ...(channelId ? { channel_id: channelId } : {}),
            payload: {},
          },
          bootstrapTarget,
        )
      } catch {
        // ignore
      }
    }
    return () => window.removeEventListener('message', onMessage)
  }, [bootstrapEvent, channelId, enabled])

  const saveSessionHandle = useCallback(
    (entry: EmbedSessionHandle) => {
      if (!channelId || !entry.id || !entry.sig) return
      setHistory((prev) => {
        const next = [entry, ...prev.filter((item) => item.id !== entry.id)].slice(0, MAX_HISTORY_SESSIONS)
        try {
          localStorage.setItem(historyKey(channelId), JSON.stringify(next))
        } catch {
          // ignore quota error
        }
        return next
      })
    },
    [channelId],
  )

  const removeSessionHandle = useCallback(
    (convId: string) => {
      if (!channelId) return
      setHistory((prev) => {
        const next = prev.filter((item) => item.id !== convId)
        try {
          localStorage.setItem(historyKey(channelId), JSON.stringify(next))
        } catch {
          // ignore
        }
        return next
      })
    },
    [channelId],
  )

  const clearHistory = useCallback(() => {
    if (!channelId) return
    setHistory([])
    try {
      localStorage.removeItem(historyKey(channelId))
    } catch {
      // ignore
    }
  }, [channelId])

  return {
    history,
    visitorID,
    postToHost,
    saveSessionHandle,
    removeSessionHandle,
    clearHistory,
  }
}
