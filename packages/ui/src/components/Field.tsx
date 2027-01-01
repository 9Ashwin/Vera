import type { LabelHTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'

export function Field({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div data-slot="field" className={cn('space-y-1.5', className)}>
      {children}
    </div>
  )
}

export function FieldLabel({
  required,
  className,
  children,
  ...props
}: LabelHTMLAttributes<HTMLLabelElement> & { required?: boolean }) {
  return (
    <label
      data-slot="field-label"
      className={cn('block text-xs font-medium text-[var(--foreground)]', className)}
      {...props}
    >
      {children}
      {required && (
        <span aria-hidden="true" className="ml-0.5 text-[var(--destructive)]">
          *
        </span>
      )}
    </label>
  )
}

export function FieldDescription({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <p
      data-slot="field-description"
      className={cn('text-[11.5px] leading-relaxed text-[var(--muted-foreground)]', className)}
    >
      {children}
    </p>
  )
}

export function FieldError({
  children,
  className,
}: {
  children?: ReactNode
  className?: string
}) {
  if (!children) return null
  return (
    <p
      data-slot="field-error"
      role="alert"
      className={cn('text-[11.5px] font-medium text-[var(--error-foreground)]', className)}
    >
      {children}
    </p>
  )
}
