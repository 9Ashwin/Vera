import type { ReactNode } from 'react'
import { cn } from '../cn'
import { useEscapeKey } from '../hooks/useEscapeKey'

export function Drawer({
  open,
  onClose,
  title,
  description,
  side = 'right',
  closeLabel = 'Close',
  children,
  footer,
  className,
}: {
  open: boolean
  onClose: () => void
  title?: string
  description?: string
  side?: 'left' | 'right'
  closeLabel?: string
  children: ReactNode
  footer?: ReactNode
  className?: string
}) {
  useEscapeKey(open, onClose)

  if (!open) return null
  return (
    <div
      className={cn(
        'vera-backdrop fixed inset-0 z-50 flex',
        side === 'right' ? 'justify-end' : 'justify-start',
      )}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <aside
        role="dialog"
        aria-modal="true"
        aria-label={title || 'Panel'}
        className={cn(
          'flex h-full w-full max-w-md flex-col bg-[var(--card)] text-[var(--foreground)] shadow-2xl',
          side === 'right'
            ? 'vera-drawer-right border-l border-[var(--border)]'
            : 'vera-drawer-left border-r border-[var(--border)]',
          className,
        )}
      >
        {(title || description) && (
          <div className="flex items-start justify-between gap-3 border-b border-[var(--border)] px-5 py-4">
            <div className="min-w-0">
              {title && (
                <h3 className="text-sm font-semibold tracking-tight text-[var(--foreground)]">{title}</h3>
              )}
              {description && <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{description}</p>}
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label={closeLabel}
              className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              ✕
            </button>
          </div>
        )}
        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
        {footer && (
          <div className="flex items-center justify-end gap-2 border-t border-[var(--border)] px-5 py-3">
            {footer}
          </div>
        )}
      </aside>
    </div>
  )
}

export const Sheet = Drawer
