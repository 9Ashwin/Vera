import type { ReactNode } from 'react'
import { cn } from '../cn'

export type StatusTone = 'success' | 'info' | 'warning' | 'danger' | 'neutral'

const TONE_DOT: Record<StatusTone, string> = {
  success: 'bg-emerald-500',
  info: 'bg-[#2563EB]',
  warning: 'bg-amber-500',
  danger: 'bg-rose-500',
  neutral: 'bg-[#64748B]',
}

const BADGE_TONE: Record<StatusTone, string> = {
  neutral: 'border-slate-200/80 bg-[#F8FAFC] text-[#475569]',
  success: 'border-emerald-200/80 bg-emerald-50/70 text-emerald-700',
  info: 'border-[#BFDBFE] bg-[#EFF6FF] text-[#1D4ED8]',
  warning: 'border-amber-200/80 bg-amber-50/70 text-amber-700',
  danger: 'border-rose-200/80 bg-rose-50/70 text-rose-700',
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
        'inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[12px] font-medium leading-tight',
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
    <span className={cn('inline-flex items-center gap-1.5 text-[13px] font-medium text-[#475569]', className)}>
      <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', TONE_DOT[tone])} />
      <span>{label}</span>
    </span>
  )
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded border border-slate-200 bg-[#F8FAFC] px-1.5 font-sans text-[11px] font-medium text-[#475569] shadow-[0_1px_0_rgba(15,23,42,0.05)]',
        className,
      )}
    >
      {children}
    </kbd>
  )
}
