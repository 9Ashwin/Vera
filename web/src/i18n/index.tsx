import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import enCatalog from './locales/en.json'
import zhCatalog from './locales/zh.json'

export type Locale = 'zh' | 'en'

const STORAGE_KEY = 'vera_locale'

type NestedRecord = { [key: string]: string | NestedRecord }

type FlattenKeys<T, Prefix extends string = ''> = {
  [K in keyof T & string]: T[K] extends string
    ? `${Prefix}${K}`
    : T[K] extends Record<string, unknown>
      ? FlattenKeys<T[K], `${Prefix}${K}.`>
      : never
}[keyof T & string]

export type MessageKey = FlattenKeys<typeof enCatalog>

function flattenCatalog(obj: NestedRecord, prefix = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [k, v] of Object.entries(obj)) {
    const full = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'string') {
      out[full] = v
    } else if (v && typeof v === 'object') {
      flattenCatalog(v as NestedRecord, full, out)
    }
  }
  return out
}

const FLAT_MESSAGES: Record<Locale, Record<string, string>> = {
  en: flattenCatalog(enCatalog as NestedRecord),
  zh: flattenCatalog(zhCatalog as NestedRecord),
}

export type TranslationParams = Record<string, string | number>

export function translate(locale: Locale, key: MessageKey, params?: TranslationParams): string {
  const raw = FLAT_MESSAGES[locale][key] ?? FLAT_MESSAGES.en[key] ?? key
  if (!params) return raw
  return raw.replace(/\{(\w+)\}/g, (_, name: string) =>
    name in params ? String(params[name]) : `{${name}}`,
  )
}

interface I18nContextValue {
  locale: Locale
  setLocale: (locale: Locale) => void
  toggleLocale: () => void
  t: (key: MessageKey, params?: TranslationParams) => string
}

const I18nContext = createContext<I18nContextValue>({
  locale: 'zh',
  setLocale: () => {},
  toggleLocale: () => {},
  t: (key, params) => translate('zh', key, params),
})

function detectInitialLocale(): Locale {
  if (typeof window !== 'undefined') {
    const params = new URLSearchParams(window.location.search)
    const q = params.get('lang')
    if (q === 'en' || q === 'zh') {
      try {
        localStorage.setItem(STORAGE_KEY, q)
      } catch {
        // ignore storage restrictions
      }
      return q
    }
    try {
      const saved = localStorage.getItem(STORAGE_KEY)
      if (saved === 'en' || saved === 'zh') return saved
    } catch {
      // ignore
    }
  }
  return 'zh'
}

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(detectInitialLocale)

  useEffect(() => {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = locale === 'en' ? 'en' : 'zh-CN'
    }
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next)
    try {
      localStorage.setItem(STORAGE_KEY, next)
    } catch {
      // ignore
    }
  }, [])

  const toggleLocale = useCallback(() => {
    setLocale(locale === 'zh' ? 'en' : 'zh')
  }, [locale, setLocale])

  const t = useCallback(
    (key: MessageKey, params?: TranslationParams) => translate(locale, key, params),
    [locale],
  )

  return (
    <I18nContext.Provider value={{ locale, setLocale, toggleLocale, t }}>
      {children}
    </I18nContext.Provider>
  )
}

export function useI18n() {
  return useContext(I18nContext)
}
