import type { ReactNode } from 'react'
import { cn } from '../cn'

export function EmptyState({
  icon,
  title,
  message,
  action,
  className,
}: {
  icon?: ReactNode
  title?: string
  message: string
  action?: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center gap-2 py-12 text-center text-[13px] text-[#64748B]',
        className,
      )}
    >
      {icon && <div className="text-[#64748B]">{icon}</div>}
      {title && <div className="text-sm font-semibold text-[#0F172A]">{title}</div>}
      <span className="max-w-sm leading-relaxed text-[#475569]">{message}</span>
      {action && <div className="mt-3">{action}</div>}
    </div>
  )
}

export function PanePlaceholder({
  icon,
  title,
  description,
  className,
}: {
  icon?: ReactNode
  title: string
  description?: string
  className?: string
}) {
  return (
    <div
      className={cn(
        'flex h-full flex-col items-center justify-center px-6 text-center',
        className,
      )}
    >
      {icon && (
        <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-xl bg-[#F1F5F9] text-[#475569]">
          {icon}
        </div>
      )}
      <div className="text-sm font-medium text-[#0F172A]">{title}</div>
      {description && <p className="mt-1 max-w-xs text-[13px] text-[#475569]">{description}</p>}
    </div>
  )
}
