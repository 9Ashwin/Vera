import type { ButtonHTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'

export type ButtonVariant = 'primary' | 'brand' | 'secondary' | 'ghost' | 'ghost-muted' | 'danger' | 'danger-outline' | 'outline'
export type ButtonSize = 'xs' | 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm'

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant
  size?: ButtonSize
  loading?: boolean
}

export function Button({
  variant = 'secondary',
  size = 'md',
  loading = false,
  disabled,
  className,
  children,
  ...props
}: ButtonProps) {
  return (
    <button
      data-slot="button"
      data-variant={variant}
      data-size={size}
      {...props}
      disabled={disabled || loading}
      className={cn(
        'relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--vera-control-radius)] border font-medium transition-[background-color,border-color,color,box-shadow,transform] duration-150 ease-out active:scale-[0.97] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40 focus-visible:ring-offset-1 focus-visible:ring-offset-[var(--background)] disabled:pointer-events-none disabled:opacity-50',
        size === 'xs' && 'h-7 px-2.5 text-[12px]',
        size === 'sm' && 'h-7.5 px-2.5 text-[13px]',
        size === 'md' && 'h-8 px-3 text-[13px]',
        size === 'lg' && 'h-9 px-3.5 text-sm',
        size === 'icon' && 'h-8 w-8 p-0',
        size === 'icon-sm' && 'h-7 w-7 p-0',
        variant === 'primary' &&
          'border-[var(--btn-primary)] bg-[var(--btn-primary)] text-[var(--btn-primary-foreground)] shadow-2xs hover:bg-[var(--btn-primary-hover)] active:shadow-none',
        variant === 'brand' &&
          'border-[var(--primary)] bg-[var(--primary)] text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] hover:brightness-105 active:shadow-none',
        (variant === 'secondary' || variant === 'outline') &&
          'border-[var(--input)] bg-[var(--popover)] text-[var(--foreground)] shadow-2xs hover:bg-[var(--accent)] active:shadow-none dark:bg-white/[0.04] dark:hover:bg-white/[0.08]',
        variant === 'ghost' &&
          'border-transparent bg-transparent text-[var(--foreground)] hover:bg-[var(--accent)]',
        variant === 'ghost-muted' &&
          'border-transparent bg-transparent text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
        variant === 'danger' &&
          'border-[var(--destructive)] bg-[var(--destructive)] text-white shadow-xs inset-shadow-[0_1px_rgb(255_255_255/16%)] hover:brightness-105 active:shadow-none',
        variant === 'danger-outline' &&
          'border-[var(--error-border)] bg-[var(--error-surface)] text-[var(--error-foreground)] hover:brightness-95 active:shadow-none',
        className,
      )}
    >
      {loading && (
        <span className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent" />
      )}
      {children}
    </button>
  )
}

export function IconButton({
  label,
  size = 'icon-sm',
  variant = 'ghost-muted',
  className,
  ...props
}: ButtonProps & { label: string }) {
  return (
    <Button
      type="button"
      variant={variant}
      size={size}
      aria-label={label}
      title={label}
      className={className}
      {...props}
    />
  )
}

export function ButtonGroup({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      role="group"
      className={cn(
        'inline-flex items-center [&>*]:rounded-none [&>*:first-child]:rounded-l-[var(--vera-control-radius)] [&>*:last-child]:rounded-r-[var(--vera-control-radius)] [&>*:not(:first-child)]:-ml-px',
        className,
      )}
    >
      {children}
    </div>
  )
}

export function CopyButton({
  value,
  copyLabel = 'Copy',
  copiedLabel = 'Copied',
  size = 'xs',
  variant = 'ghost-muted',
  className,
}: {
  value: string
  copyLabel?: string
  copiedLabel?: string
  size?: ButtonSize
  variant?: ButtonVariant
  className?: string
}) {
  const { copied, copy } = useCopyToClipboard()
  return (
    <Button
      type="button"
      size={size}
      variant={variant}
      onClick={() => void copy(value)}
      className={cn(copied && 'text-[var(--success-foreground)]', className)}
    >
      {copied ? copiedLabel : copyLabel}
    </Button>
  )
}
