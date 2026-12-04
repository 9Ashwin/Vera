import type { FormEvent, ReactNode } from 'react'
import { cn } from '../cn'
import { useEscapeKey } from '../hooks/useEscapeKey'
import { Button } from './Button'

export function ModalDialog({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  closeLabel = 'Close',
  className,
}: {
  open: boolean
  onClose: () => void
  title: string
  description?: string
  children: ReactNode
  footer?: ReactNode
  closeLabel?: string
  className?: string
}) {
  useEscapeKey(open, onClose)

  if (!open) return null
  return (
    <div
      className="vera-backdrop fixed inset-0 z-50 flex items-center justify-center p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={cn('vera-glass-dialog w-full max-w-md rounded-2xl p-5 text-[var(--foreground)]', className)}
      >
        <div className="flex items-start justify-between gap-3">
          <div>
            <h3 className="text-sm font-semibold tracking-tight text-[var(--foreground)]">{title}</h3>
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
        <div className="mt-4">{children}</div>
        {footer && <div className="mt-5 flex items-center justify-end gap-2">{footer}</div>}
      </div>
    </div>
  )
}

export function FormDialogShell({
  open,
  onClose,
  onSubmit,
  title,
  description,
  submitLabel = 'Save',
  cancelLabel = 'Cancel',
  submitting = false,
  children,
  className,
}: {
  open: boolean
  onClose: () => void
  onSubmit: (e: FormEvent) => void
  title: string
  description?: string
  submitLabel?: string
  cancelLabel?: string
  submitting?: boolean
  children: ReactNode
  className?: string
}) {
  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={title}
      description={description}
      className={className}
    >
      <form onSubmit={onSubmit} className="space-y-4">
        <div className="space-y-3">{children}</div>
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose} disabled={submitting}>
            {cancelLabel}
          </Button>
          <Button type="submit" variant="primary" loading={submitting}>
            {submitLabel}
          </Button>
        </div>
      </form>
    </ModalDialog>
  )
}
