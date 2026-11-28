import type { ButtonHTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'

export type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'outline'
export type ButtonSize = 'xs' | 'sm' | 'md' | 'lg' | 'icon'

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
      {...props}
      disabled={disabled || loading}
      className={cn(
        'relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--vera-control-radius)] border font-medium transition-[background-color,border-color,color,box-shadow,transform] duration-100 active:scale-[0.97] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400/50 focus-visible:ring-offset-1 disabled:pointer-events-none disabled:opacity-45',
        size === 'xs' && 'h-6 px-2 text-[11px]',
        size === 'sm' && 'h-7 px-2.5 text-xs',
        size === 'md' && 'h-8 px-3 text-xs',
        size === 'lg' && 'h-9 px-4 text-sm',
        size === 'icon' && 'h-8 w-8 p-0',
        variant === 'primary' &&
          'border-zinc-900 bg-zinc-900 text-white shadow-2xs inset-shadow-[0_1px_rgba(255,255,255,0.16)] hover:bg-zinc-800 active:shadow-none',
        (variant === 'secondary' || variant === 'outline') &&
          'border-zinc-200/90 bg-white text-zinc-700 shadow-2xs hover:bg-zinc-50 hover:text-zinc-950 active:shadow-none',
        variant === 'ghost' &&
          'border-transparent bg-transparent text-zinc-600 hover:bg-zinc-900/[0.05] hover:text-zinc-950',
        variant === 'danger' &&
          'border-rose-600 bg-rose-600 text-white shadow-2xs inset-shadow-[0_1px_rgba(255,255,255,0.16)] hover:bg-rose-700 active:shadow-none',
        className,
      )}
    >
      {loading && (
        <span className="h-3 w-3 animate-spin rounded-full border-2 border-current border-t-transparent" />
      )}
      {children}
    </button>
  )
}

export function IconButton({
  label,
  size = 'icon',
  variant = 'ghost',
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
  variant = 'ghost',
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
      className={cn(copied && 'text-emerald-700', className)}
    >
      {copied ? copiedLabel : copyLabel}
    </Button>
  )
}
