import type { ReactNode } from 'react'
import { cn } from '../cn'

export type StatusTone = 'neutral' | 'outline' | 'success' | 'info' | 'warning' | 'danger'
export type BadgeSize = 'sm' | 'md'

const TONE_DOT: Record<StatusTone, string> = {
  neutral: 'bg-[var(--muted-foreground)]',
  outline: 'bg-[var(--muted-foreground)]',
  success: 'bg-[var(--success)]',
  info: 'bg-[var(--info)]',
  warning: 'bg-[var(--warning)]',
  danger: 'bg-[var(--error)]',
}

const BADGE_TONE: Record<StatusTone, string> = {
  neutral: 'border-transparent bg-[var(--secondary)] text-[var(--secondary-foreground)]',
  outline: 'border-[var(--border)] bg-transparent text-[var(--muted-foreground)]',
  success: 'border-transparent bg-[var(--success-surface)] text-[var(--success-foreground)]',
  info: 'border-transparent bg-[var(--info-surface)] text-[var(--info-foreground)]',
  warning: 'border-transparent bg-[var(--warning-surface)] text-[var(--warning-foreground)]',
  danger: 'border-transparent bg-[var(--error-surface)] text-[var(--error-foreground)]',
}

export function Badge({
  tone = 'neutral',
  size = 'md',
  mono = false,
  dot = false,
  children,
  className,
}: {
  tone?: StatusTone
  size?: BadgeSize
  mono?: boolean
  dot?: boolean
  children: ReactNode
  className?: string
}) {
  return (
    <span
      data-slot="badge"
      data-tone={tone}
      className={cn(
        'inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-md border font-medium leading-tight',
        size === 'sm' ? 'px-1.5 py-0.5 text-[10.5px]' : 'px-2 py-0.5 text-[11px]',
        mono && 'font-mono',
        BADGE_TONE[tone],
        className,
      )}
    >
      {dot && <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', TONE_DOT[tone])} />}
      {children}
    </span>
  )
}

export function StatusDot({
  tone = 'neutral',
  label,
  pulse = false,
  className,
}: {
  tone?: StatusTone
  label: string
  pulse?: boolean
  className?: string
}) {
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-[12px] font-medium text-[var(--muted-foreground)]', className)}>
      <span
        className={cn(
          'h-1.5 w-1.5 shrink-0 rounded-full',
          TONE_DOT[tone],
          pulse && 'animate-pulse',
        )}
      />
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
