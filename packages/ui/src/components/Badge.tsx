import type { ReactNode } from 'react'
import { cn } from '../cn'

export type StatusTone = 'success' | 'info' | 'warning' | 'danger' | 'neutral'

const TONE_DOT: Record<StatusTone, string> = {
  success: 'bg-[#0F7B55]',
  info: 'bg-[#1D5FA7]',
  warning: 'bg-[#B45309]',
  danger: 'bg-[#C82838]',
  neutral: 'bg-[#64767E]',
}

const BADGE_TONE: Record<StatusTone, string> = {
  neutral: 'border-[var(--vera-border-hairline)] bg-[#EEF1F4] text-[#4A5A60]',
  success: 'border-[#0F7B55]/25 bg-[#0F7B55]/10 text-[#0F7B55]',
  info: 'border-[#1D5FA7]/25 bg-[#1D5FA7]/10 text-[#1D5FA7]',
  warning: 'border-[#B45309]/25 bg-[#B45309]/10 text-[#B45309]',
  danger: 'border-[#C82838]/25 bg-[#C82838]/10 text-[#C82838]',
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
        'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[12px] font-medium leading-tight',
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
    <span className={cn('inline-flex items-center gap-1.5 text-[13px] font-medium text-[#4A5A60]', className)}>
      <span className={cn('h-2 w-2 shrink-0 rounded-full', TONE_DOT[tone])} />
      <span>{label}</span>
    </span>
  )
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        'inline-flex h-5 min-w-5 items-center justify-center rounded border border-[var(--vera-border-control)] bg-[#F6F7F9] px-1.5 font-sans text-[11px] font-medium text-[#4A5A60] shadow-[0_1px_0_rgba(16,27,30,0.06)]',
        className,
      )}
    >
      {children}
    </kbd>
  )
}
