import { useEffect, type FormEvent, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { cn } from '../cn'
import { useEscapeKey } from '../hooks/useEscapeKey'
import { Button } from './Button'

export type ModalPlacement = 'center' | 'responsive'

export interface ModalDialogProps {
  open: boolean
  onClose: () => void
  title?: string
  description?: string
  children: ReactNode
  footer?: ReactNode
  closeLabel?: string
  /** `center`: centered on all viewports; `responsive`: bottom sheet on mobile, centered on `sm+`. */
  placement?: ModalPlacement
  /** Set false when rendering a custom header inside `children`. */
  showHeader?: boolean
  /** Accessible label fallback when `title` is omitted. */
  ariaLabel?: string
  className?: string
  backdropClassName?: string
}

export function ModalDialog({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  closeLabel = 'Close',
  placement = 'center',
  showHeader = Boolean(title),
  ariaLabel,
  className,
  backdropClassName,
}: ModalDialogProps) {
  useEscapeKey(open, onClose)

  useEffect(() => {
    if (!open || typeof document === 'undefined') return
    const prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = prevOverflow
    }
  }, [open])

  if (!open || typeof document === 'undefined') return null

  return createPortal(
    <div
      data-slot="dialog-backdrop"
      className={cn(
        'vera-backdrop fixed inset-0 z-50 flex justify-center',
        placement === 'responsive' ? 'items-end p-0 sm:items-center sm:p-4' : 'items-center p-4',
        backdropClassName,
      )}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel ?? title}
        data-slot="dialog"
        className={cn(
          'vera-glass-dialog w-full max-w-md text-[var(--foreground)]',
          placement === 'responsive' ? 'rounded-t-2xl sm:rounded-2xl' : 'rounded-2xl',
          showHeader ? 'p-5' : '',
          className,
        )}
      >
        {showHeader && (
          <div data-slot="dialog-header" className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              {title && (
                <h3 className="text-sm font-semibold tracking-tight text-[var(--foreground)]">{title}</h3>
              )}
              {description && (
                <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{description}</p>
              )}
            </div>
            <button
              type="button"
              onClick={onClose}
              aria-label={closeLabel}
              className="flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              ✕
            </button>
          </div>
        )}
        <div data-slot="dialog-body" className={showHeader ? 'mt-4' : undefined}>
          {children}
        </div>
        {footer && (
          <div data-slot="dialog-footer" className="mt-5 flex items-center justify-end gap-2">
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body,
  )
}

export interface FormDialogShellProps {
  open: boolean
  onClose: () => void
  onSubmit: (e: FormEvent) => void
  title: string
  description?: string
  submitLabel?: string
  cancelLabel?: string
  closeLabel?: string
  submitting?: boolean
  submitDisabled?: boolean
  placement?: ModalPlacement
  children: ReactNode
  className?: string
}

export function FormDialogShell({
  open,
  onClose,
  onSubmit,
  title,
  description,
  submitLabel = 'Save',
  cancelLabel = 'Cancel',
  closeLabel = 'Close',
  submitting = false,
  submitDisabled = false,
  placement = 'center',
  children,
  className,
}: FormDialogShellProps) {
  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={title}
      description={description}
      closeLabel={closeLabel}
      placement={placement}
      className={className}
    >
      <form onSubmit={onSubmit} className="space-y-4">
        <div className="space-y-3">{children}</div>
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose} disabled={submitting}>
            {cancelLabel}
          </Button>
          <Button type="submit" variant="primary" loading={submitting} disabled={submitDisabled}>
            {submitLabel}
          </Button>
        </div>
      </form>
    </ModalDialog>
  )
}

export interface ConfirmDialogProps {
  open: boolean
  onClose: () => void
  onConfirm: () => void | Promise<void>
  title: string
  description?: string
  confirmLabel?: string
  cancelLabel?: string
  closeLabel?: string
  tone?: 'primary' | 'danger'
  loading?: boolean
  children?: ReactNode
  className?: string
}

export function ConfirmDialog({
  open,
  onClose,
  onConfirm,
  title,
  description,
  confirmLabel = 'Confirm',
  cancelLabel = 'Cancel',
  closeLabel = 'Close',
  tone = 'primary',
  loading = false,
  children,
  className,
}: ConfirmDialogProps) {
  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={title}
      description={description}
      closeLabel={closeLabel}
      className={className}
      footer={
        <>
          <Button type="button" variant="secondary" onClick={onClose} disabled={loading}>
            {cancelLabel}
          </Button>
          <Button
            type="button"
            variant={tone === 'danger' ? 'danger' : 'primary'}
            loading={loading}
            onClick={() => void onConfirm()}
          >
            {confirmLabel}
          </Button>
        </>
      }
    >
      {children}
    </ModalDialog>
  )
}

export interface ImageLightboxProps {
  src: string | null
  alt?: string
  onClose: () => void
  closeLabel?: string
}

export function ImageLightbox({
  src,
  alt = 'Image preview',
  onClose,
  closeLabel = 'Close',
}: ImageLightboxProps) {
  useEscapeKey(Boolean(src), onClose)

  if (!src || typeof document === 'undefined') return null

  return createPortal(
    <div
      data-slot="image-lightbox"
      role="dialog"
      aria-modal="true"
      aria-label={alt}
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <button
        type="button"
        onClick={onClose}
        aria-label={closeLabel}
        className="absolute top-4 right-4 flex h-9 w-9 cursor-pointer items-center justify-center rounded-full bg-white/15 text-sm text-white backdrop-blur-sm transition-colors hover:bg-white/25"
      >
        ✕
      </button>
      <img
        src={src}
        alt={alt}
        onClick={(e) => e.stopPropagation()}
        className="max-h-[88vh] max-w-[92vw] rounded-xl object-contain shadow-2xl"
      />
    </div>,
    document.body,
  )
}
