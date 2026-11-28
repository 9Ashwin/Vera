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
        'flex flex-col items-center justify-center gap-2 py-12 text-center text-xs text-zinc-400',
        className,
      )}
    >
      {icon && <div className="text-zinc-300">{icon}</div>}
      {title && <div className="text-xs font-medium text-zinc-700">{title}</div>}
      <span className="max-w-xs leading-relaxed">{message}</span>
      {action && <div className="mt-2">{action}</div>}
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
        <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-xl bg-zinc-100 text-zinc-400">
          {icon}
        </div>
      )}
      <div className="text-xs font-medium text-zinc-700">{title}</div>
      {description && <p className="mt-1 max-w-xs text-[11px] text-zinc-400">{description}</p>}
    </div>
  )
}
