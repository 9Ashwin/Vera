import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { cn } from '../cn'
import { Kbd } from './Badge'

export interface CommandPaletteItem {
  id: string
  label: string
  hint?: string
  group?: string
  keywords?: string
  shortcut?: string
  icon?: ReactNode
  onSelect: () => void
}

export function CommandPalette({
  open,
  onClose,
  items,
  placeholder = 'Search pages, actions, or settings...',
  emptyText = 'No matching commands',
  ariaLabel = 'Command Palette',
  footerNavHint = '↑↓ Navigate · ↵ Run',
  footerShortcutHint = '⌘K Command Palette',
}: {
  open: boolean
  onClose: () => void
  items: CommandPaletteItem[]
  placeholder?: string
  emptyText?: string
  ariaLabel?: string
  footerNavHint?: string
  footerShortcutHint?: string
}) {
  const [query, setQuery] = useState('')
  const [activeIdx, setActiveIdx] = useState(0)
  const inputRef = useRef<HTMLInputElement>(null)

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return items
    return items.filter(
      (it) =>
        it.label.toLowerCase().includes(q) ||
        (it.hint ?? '').toLowerCase().includes(q) ||
        (it.group ?? '').toLowerCase().includes(q) ||
        (it.keywords ?? '').toLowerCase().includes(q),
    )
  }, [items, query])

  useEffect(() => {
    if (!open) {
      setQuery('')
      setActiveIdx(0)
      return
    }
    requestAnimationFrame(() => inputRef.current?.focus())
  }, [open])

  useEffect(() => {
    setActiveIdx(0)
  }, [query])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
      } else if (e.key === 'ArrowDown') {
        e.preventDefault()
        setActiveIdx((cur) => (filtered.length === 0 ? 0 : (cur + 1) % filtered.length))
      } else if (e.key === 'ArrowUp') {
        e.preventDefault()
        setActiveIdx((cur) =>
          filtered.length === 0 ? 0 : (cur - 1 + filtered.length) % filtered.length,
        )
      } else if (e.key === 'Enter' && filtered[activeIdx]) {
        e.preventDefault()
        const target = filtered[activeIdx]
        onClose()
        target.onSelect()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [open, filtered, activeIdx, onClose])

  if (!open) return null

  return (
    <div
      className="vera-backdrop fixed inset-0 z-50 flex items-start justify-center px-4 pt-[14vh]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        className="vera-glass-dialog w-full max-w-[540px] overflow-hidden rounded-2xl"
      >
        <div className="flex items-center gap-2.5 border-b border-[var(--border)] px-4 py-3">
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={placeholder}
            className="min-w-0 flex-1 bg-transparent text-sm text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:outline-none"
          />
          <Kbd>Esc</Kbd>
        </div>
        <div className="max-h-[340px] overflow-y-auto p-1.5">
          {filtered.length === 0 ? (
            <div className="py-10 text-center text-xs text-[var(--muted-foreground)]">{emptyText}</div>
          ) : (
            filtered.map((item, idx) => {
              const selected = idx === activeIdx
              return (
                <button
                  key={item.id}
                  type="button"
                  onMouseEnter={() => setActiveIdx(idx)}
                  onClick={() => {
                    onClose()
                    item.onSelect()
                  }}
                  className={cn(
                    'flex w-full cursor-pointer items-center justify-between gap-3 rounded-xl px-3 py-2 text-left transition-colors',
                    selected
                      ? 'bg-[var(--accent)] text-[var(--foreground)]'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  <div className="flex min-w-0 items-center gap-2.5">
                    {item.icon && <span className="shrink-0 text-[var(--muted-foreground)]">{item.icon}</span>}
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-[var(--foreground)]">{item.label}</div>
                      {item.hint && (
                        <div className="truncate text-[11px] text-[var(--muted-foreground)]">{item.hint}</div>
                      )}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {item.group && (
                      <span className="text-[10px] text-[var(--muted-foreground)]">{item.group}</span>
                    )}
                    {item.shortcut && <Kbd>{item.shortcut}</Kbd>}
                  </div>
                </button>
              )
            })
          )}
        </div>
        <div className="flex items-center justify-between border-t border-[var(--border)] bg-[var(--secondary)] px-4 py-2 text-[10px] text-[var(--muted-foreground)]">
          <span>{footerNavHint}</span>
          <span>{footerShortcutHint}</span>
        </div>
      </div>
    </div>
  )
}
