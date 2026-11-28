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
          'flex h-full w-full max-w-md flex-col bg-white shadow-2xl',
          side === 'right'
            ? 'vera-drawer-right border-l border-zinc-200/80'
            : 'vera-drawer-left border-r border-zinc-200/80',
          className,
        )}
      >
        {(title || description) && (
          <div className="flex items-start justify-between gap-3 border-b border-zinc-200/70 px-5 py-4">
            <div className="min-w-0">
              {title && (
                <h3 className="text-sm font-semibold tracking-tight text-zinc-950">{title}</h3>
              )}
              {description && <p className="mt-0.5 text-xs text-zinc-500">{description}</p>}
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label={closeLabel}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-800"
            >
              ✕
            </button>
          </div>
        )}
        <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>
        {footer && (
          <div className="flex items-center justify-end gap-2 border-t border-zinc-200/70 px-5 py-3">
            {footer}
          </div>
        )}
      </aside>
    </div>
  )
}

export const Sheet = Drawer
