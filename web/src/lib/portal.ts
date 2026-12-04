import type { Locale } from '@/i18n'

function appendParams(url: string, locale?: Locale, workspaceSlug?: string): string {
  const params = new URLSearchParams()
  if (workspaceSlug && workspaceSlug !== 'default') {
    params.set('workspace', workspaceSlug)
  }
  if (locale) {
    params.set('lang', locale)
  }
  const qs = params.toString()
  if (!qs) return url
  const sep = url.includes('?') ? '&' : '?'
  return `${url}${sep}${qs}`
}

export function getDeskPortalUrl(locale?: Locale, workspaceSlug?: string): string {
  const configured = import.meta.env.VITE_DESK_URL as string | undefined
  if (configured) return appendParams(configured, locale, workspaceSlug)
  if (typeof window !== 'undefined') {
    if (window.location.port === '5173') {
      return appendParams(
        `${window.location.protocol}//${window.location.hostname}:5174/desk`,
        locale,
        workspaceSlug,
      )
    }
    return appendParams('/desk', locale, workspaceSlug)
  }
  return appendParams('/desk', locale, workspaceSlug)
}

export function getVisitorPortalUrl(locale?: Locale, workspaceSlug?: string): string {
  const configured = import.meta.env.VITE_VISITOR_URL as string | undefined
  if (configured) return appendParams(configured, locale, workspaceSlug)
  if (typeof window !== 'undefined') {
    if (window.location.port === '5174') {
      return appendParams(
        `${window.location.protocol}//${window.location.hostname}:5173/`,
        locale,
        workspaceSlug,
      )
    }
    return appendParams('/', locale, workspaceSlug)
  }
  return appendParams('/', locale, workspaceSlug)
}

export function getVisitorEmbedUrl(locale?: Locale, workspaceSlug?: string): string {
  const base = getVisitorPortalUrl(locale, workspaceSlug)
  try {
    const u = new URL(base, typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:5173')
    if (u.pathname === '/' || u.pathname === '/chat') {
      u.pathname = '/embed'
    }
    return u.toString()
  } catch {
    return appendParams('/embed', locale, workspaceSlug)
  }
}
