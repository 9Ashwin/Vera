import type { LabelHTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'

export function Label({
  className,
  required,
  children,
  ...props
}: LabelHTMLAttributes<HTMLLabelElement> & { required?: boolean }) {
  return (
    <label
      {...props}
      className={cn('block text-[11px] font-medium text-[var(--foreground)]/85', className)}
    >
      {children}
      {required && <span className="ml-0.5 text-rose-500">*</span>}
    </label>
  )
}

export function Field({
  label,
  hint,
  error,
  required,
  htmlFor,
  children,
  className,
}: {
  label?: string
  hint?: string
  error?: string | null
  required?: boolean
  htmlFor?: string
  children: ReactNode
  className?: string
}) {
  return (
    <div className={cn('space-y-1', className)}>
      {label && (
        <Label htmlFor={htmlFor} required={required}>
          {label}
        </Label>
      )}
      {children}
      {error ? (
        <p className="text-[11px] text-[var(--error-foreground)]">{error}</p>
      ) : hint ? (
        <p className="text-[11px] text-[var(--muted-foreground)]">{hint}</p>
      ) : null}
    </div>
  )
}
