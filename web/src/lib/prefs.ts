import { useCallback, useEffect, useState } from 'react'

export interface DeskPreferences {
  showTimelineMinimap: boolean
  defaultInspectorOpen: boolean
  density: 'comfortable' | 'compact'
}

const STORAGE_KEY = 'vera_ui_prefs'

const DEFAULT_PREFS: DeskPreferences = {
  showTimelineMinimap: true,
  defaultInspectorOpen: true,
  density: 'comfortable',
}

export function loadDeskPreferences(): DeskPreferences {
  if (typeof window === 'undefined') return DEFAULT_PREFS
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return DEFAULT_PREFS
    const parsed = JSON.parse(raw) as Partial<DeskPreferences>
    return {
      showTimelineMinimap:
        typeof parsed.showTimelineMinimap === 'boolean'
          ? parsed.showTimelineMinimap
          : DEFAULT_PREFS.showTimelineMinimap,
      defaultInspectorOpen:
        typeof parsed.defaultInspectorOpen === 'boolean'
          ? parsed.defaultInspectorOpen
          : DEFAULT_PREFS.defaultInspectorOpen,
      density: parsed.density === 'compact' ? 'compact' : 'comfortable',
    }
  } catch {
    return DEFAULT_PREFS
  }
}

export function saveDeskPreferences(next: DeskPreferences): void {
  if (typeof window === 'undefined') return
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
    window.dispatchEvent(new CustomEvent('vera:prefs-changed', { detail: next }))
  } catch {
    // ignore storage errors
  }
}

export function useDeskPreferences() {
  const [prefs, setPrefs] = useState<DeskPreferences>(loadDeskPreferences)

  useEffect(() => {
    const onCustom = (ev: Event) => {
      const detail = (ev as CustomEvent<DeskPreferences>).detail
      if (detail) setPrefs(detail)
    }
    const onStorage = (ev: StorageEvent) => {
      if (ev.key === STORAGE_KEY) setPrefs(loadDeskPreferences())
    }
    window.addEventListener('vera:prefs-changed', onCustom)
    window.addEventListener('storage', onStorage)
    return () => {
      window.removeEventListener('vera:prefs-changed', onCustom)
      window.removeEventListener('storage', onStorage)
    }
  }, [])

  const updatePref = useCallback(
    <K extends keyof DeskPreferences>(key: K, value: DeskPreferences[K]) => {
      setPrefs((prev) => {
        const next = { ...prev, [key]: value }
        saveDeskPreferences(next)
        return next
      })
    },
    [],
  )

  return { prefs, updatePref }
}
