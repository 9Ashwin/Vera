import type { ReactNode } from 'react'
import { cn } from '../cn'
import type { StatusTone } from './Badge'

const CALLOUT_STYLES: Record<StatusTone, string> = {
  neutral: 'border-zinc-200/80 bg-zinc-50 text-zinc-700',
  info: 'border-blue-200/80 bg-blue-50/70 text-blue-900',
  success: 'border-emerald-200/80 bg-emerald-50/70 text-emerald-900',
  warning: 'border-amber-200/80 bg-amber-50/80 text-amber-900',
  danger: 'border-rose-200/80 bg-rose-50/80 text-rose-900',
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
