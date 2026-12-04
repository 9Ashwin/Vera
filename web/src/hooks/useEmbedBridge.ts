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

export function useEmbedBridge(channelId: string, callbacks: EmbedBridgeCallbacks) {
  const callbacksRef = useRef(callbacks)
  useEffect(() => {
    callbacksRef.current = callbacks
  }, [callbacks])

  const pinnedHostOriginRef = useRef<string | null>(null)
  const [history, setHistory] = useState<EmbedSessionHandle[]>(() => readHistory(channelId))
  const [visitorID] = useState<string>(() => getOrCreateVisitorID(channelId))

  const postToHost = useCallback(
    (event: string, payload?: Record<string, unknown>) => {
      if (typeof window === 'undefined' || !window.parent || window.parent === window) return
      const targetOrigin = pinnedHostOriginRef.current || window.location.origin
      if (!targetOrigin || targetOrigin === 'null') return
      try {
        window.parent.postMessage(
          {
            source: 'vera-embed',
            event,
            type: event,
            channel_id: channelId,
            payload: payload ?? {},
          },
          targetOrigin,
        )
      } catch {
        // Ignore postMessage mismatch before host handshake completes
      }
    },
    [channelId],
  )

  useEffect(() => {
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
      }
    }

    window.addEventListener('message', onMessage)
    if (window.parent && window.parent !== window) {
      // Initial handshake can target parent document referrer origin or same-origin
      let bootstrapTarget = window.location.origin
      try {
        if (document.referrer) {
          const refOrigin = new URL(document.referrer).origin
          if (refOrigin && refOrigin !== 'null') {
            bootstrapTarget = refOrigin
            pinnedHostOriginRef.current = refOrigin
          }
        }
      } catch {
        // ignore invalid referrer
      }
      try {
        window.parent.postMessage(
          { source: 'vera-embed', event: 'bootstrap_request', type: 'bootstrap_request', channel_id: channelId },
          bootstrapTarget,
        )
      } catch {
        // ignore
      }
    }
    return () => window.removeEventListener('message', onMessage)
  }, [channelId])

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
