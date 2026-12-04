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
        'relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--vera-control-radius)] border font-medium transition-[background-color,border-color,color,box-shadow,transform] duration-150 ease-out active:scale-[0.98] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0D6E6E]/35 focus-visible:ring-offset-1 disabled:pointer-events-none disabled:opacity-45',
        size === 'xs' && 'h-7 px-2.5 text-[12px]',
        size === 'sm' && 'h-8 px-3 text-[13px]',
        size === 'md' && 'h-9 px-3.5 text-[13px]',
        size === 'lg' && 'h-10 px-4 text-sm',
        size === 'icon' && 'h-8 w-8 p-0',
        variant === 'primary' &&
          'border-[#0D6E6E] bg-[#0D6E6E] text-white shadow-2xs hover:border-[#095757] hover:bg-[#095757] active:shadow-none',
        (variant === 'secondary' || variant === 'outline') &&
          'border-[var(--vera-border-control)] bg-white text-[#101B1E] shadow-2xs hover:border-[#101B1E]/25 hover:bg-[#EEF1F4]/60 active:shadow-none',
        variant === 'ghost' &&
          'border-transparent bg-transparent text-[#4A5A60] hover:bg-[#101B1E]/[0.05] hover:text-[#101B1E]',
        variant === 'danger' &&
          'border-[#C82838] bg-[#C82838] text-white shadow-2xs hover:border-[#A61F2D] hover:bg-[#A61F2D] active:shadow-none',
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
      className={cn(copied && 'text-[#0F7B55]', className)}
    >
      {copied ? copiedLabel : copyLabel}
    </Button>
  )
}
