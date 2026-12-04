import type { ReactNode } from 'react'
import { cn } from '../cn'

export type StatusTone = 'success' | 'info' | 'warning' | 'danger' | 'neutral'

const TONE_DOT: Record<StatusTone, string> = {
  success: 'bg-[var(--success)]',
  info: 'bg-[var(--primary)]',
  warning: 'bg-[var(--warning)]',
  danger: 'bg-[var(--error)]',
  neutral: 'bg-[var(--muted-foreground)]',
}

const BADGE_TONE: Record<StatusTone, string> = {
  neutral: 'border-[var(--border)] bg-[var(--secondary)] text-[var(--muted-foreground)]',
  success: 'border-[var(--success)]/25 bg-[var(--success-surface)] text-[var(--success-foreground)]',
  info: 'border-[var(--primary)]/25 bg-[var(--primary)]/10 text-[var(--primary)]',
  warning: 'border-[var(--warning)]/25 bg-[var(--warning-surface)] text-[var(--warning-foreground)]',
  danger: 'border-[var(--error)]/25 bg-[var(--error-surface)] text-[var(--error-foreground)]',
}

export function Badge({
  tone = 'neutral',
  children,
  className,
}: {
  tone?: StatusTone
  children: ReactNode
  className?: string
}) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[11px] font-medium leading-tight',
        BADGE_TONE[tone],
        className,
      )}
    >
      {children}
    </span>
  )
}

export function StatusDot({
  tone = 'neutral',
  label,
  className,
}: {
  tone?: StatusTone
  label: string
  pulse?: boolean
  className?: string
}) {
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-[12px] font-medium text-[var(--muted-foreground)]', className)}>
      <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', TONE_DOT[tone])} />
      <span>{label}</span>
    </span>
  )
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded border border-[var(--border)] bg-[var(--secondary)] px-1.5 font-sans text-[11px] font-medium text-[var(--muted-foreground)]',
        className,
      )}
    >
      {children}
    </kbd>
  )
}
