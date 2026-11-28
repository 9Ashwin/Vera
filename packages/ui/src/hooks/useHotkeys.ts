import { useEffect } from 'react'

export interface HotkeyBinding {
  key: string
  metaOrCtrl?: boolean
  shift?: boolean
  alt?: boolean
  handler: (e: KeyboardEvent) => void
  ignoreInputs?: boolean
}

function isEditableElement(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

export function useHotkeys(bindings: HotkeyBinding[], enabled = true) {
  useEffect(() => {
    if (!enabled) return
    const onKeyDown = (e: KeyboardEvent) => {
      for (const b of bindings) {
        if (b.ignoreInputs && isEditableElement(e.target)) continue
        const modOk = b.metaOrCtrl ? e.metaKey || e.ctrlKey : true
        const shiftOk = b.shift ? e.shiftKey : true
        const altOk = b.alt ? e.altKey : true
        if (modOk && shiftOk && altOk && e.key.toLowerCase() === b.key.toLowerCase()) {
          b.handler(e)
          return
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [bindings, enabled])
}
