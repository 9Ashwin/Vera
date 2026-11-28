import type { ReactNode } from 'react'
import { cn } from '../cn'

export type StatusTone = 'success' | 'info' | 'warning' | 'danger' | 'neutral'

const TONE_DOT: Record<StatusTone, string> = {
  success: 'bg-emerald-500',
  info: 'bg-blue-500',
  warning: 'bg-amber-500',
  danger: 'bg-rose-500',
  neutral: 'bg-zinc-400',
}

const BADGE_TONE: Record<StatusTone, string> = {
  neutral: 'border-zinc-200/80 bg-zinc-100/80 text-zinc-700',
  success: 'border-emerald-200/80 bg-emerald-50 text-emerald-700',
  info: 'border-blue-200/80 bg-blue-50 text-blue-700',
  warning: 'border-amber-200/80 bg-amber-50 text-amber-800',
  danger: 'border-rose-200/80 bg-rose-50 text-rose-700',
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
        'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium leading-tight',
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
  pulse = false,
  className,
}: {
  tone?: StatusTone
  label: string
  pulse?: boolean
  className?: string
}) {
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-[11px] text-zinc-500', className)}>
      <span className={cn('h-1.5 w-1.5 rounded-full', TONE_DOT[tone], pulse && 'animate-pulse')} />
      <span>{label}</span>
    </span>
  )
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded border border-zinc-200/90 bg-zinc-50 px-1 font-sans text-[10px] font-medium text-zinc-500 shadow-[0_1px_0_rgba(24,24,27,0.05)]',
        className,
      )}
    >
      {children}
    </kbd>
  )
}
