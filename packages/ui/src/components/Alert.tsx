import type { ReactNode } from 'react'
import { cn } from '../cn'
import type { StatusTone } from './Badge'

const CALLOUT_STYLES: Record<StatusTone, string> = {
  neutral: 'border-[var(--border)] bg-[var(--secondary)] text-[var(--foreground)]',
  info: 'border-[var(--primary)]/25 bg-[var(--primary)]/8 text-[var(--foreground)]',
  success: 'border-[var(--success)]/25 bg-[var(--success-surface)] text-[var(--success-foreground)]',
  warning: 'border-[var(--warning)]/25 bg-[var(--warning-surface)] text-[var(--warning-foreground)]',
  danger: 'border-[var(--error)]/25 bg-[var(--error-surface)] text-[var(--error-foreground)]',
}

export function CalloutBanner({
  tone = 'neutral',
  title,
  description,
  icon,
  action,
  className,
}: {
  tone?: StatusTone
  title?: string
  description?: ReactNode
  icon?: ReactNode
  action?: ReactNode
  className?: string
}) {
  return (
    <div
      role="status"
      className={cn(
        'flex items-start justify-between gap-3 rounded-xl border px-3.5 py-2.5 text-xs',
        CALLOUT_STYLES[tone],
        className,
      )}
    >
      <div className="flex min-w-0 items-start gap-2.5">
        {icon && <span className="mt-0.5 shrink-0">{icon}</span>}
        <div className="min-w-0">
          {title && <div className="font-medium">{title}</div>}
          {description && (
            <div className={cn('text-[11px] leading-relaxed opacity-85', title && 'mt-0.5')}>
              {description}
            </div>
          )}
        </div>
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}

export const Alert = CalloutBanner
