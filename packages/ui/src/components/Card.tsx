import type { ReactNode } from 'react'
import { cn } from '../cn'

export function Card({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'rounded-[var(--vera-panel-radius)] border border-zinc-200/80 bg-white',
        className,
      )}
    >
      {children}
    </div>
  )
}

export function CardHeader({
  title,
  description,
  action,
  className,
}: {
  title: string
  description?: string
  action?: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'flex items-start justify-between gap-3 border-b border-zinc-200/60 px-4 py-3',
        className,
      )}
    >
      <div className="min-w-0">
        <h3 className="text-xs font-semibold text-zinc-900">{title}</h3>
        {description && <p className="mt-0.5 text-[11px] text-zinc-500">{description}</p>}
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}

export function CardContent({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return <div className={cn('p-4', className)}>{children}</div>
}

export function CardFooter({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'flex items-center justify-end gap-2 border-t border-zinc-200/60 bg-zinc-50/50 px-4 py-2.5',
        className,
      )}
    >
      {children}
    </div>
  )
}

export function ActionCard({
  icon,
  title,
  description,
  action,
  onClick,
  className,
}: {
  icon?: ReactNode
  title: string
  description?: string
  action?: ReactNode
  onClick?: () => void
  className?: string
}) {
  const interactive = Boolean(onClick)
  return (
    <div
      onClick={onClick}
      role={interactive ? 'button' : undefined}
      tabIndex={interactive ? 0 : undefined}
      onKeyDown={(e) => {
        if (interactive && (e.key === 'Enter' || e.key === ' ')) {
          e.preventDefault()
          onClick?.()
        }
      }}
      className={cn(
        'flex items-center justify-between gap-3 rounded-xl border border-zinc-200/80 bg-white px-4 py-3 transition-colors',
        interactive && 'cursor-pointer hover:border-zinc-300 hover:bg-zinc-50/70',
        className,
      )}
    >
      <div className="flex min-w-0 items-center gap-3">
        {icon && (
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-zinc-100 text-zinc-600">
            {icon}
          </span>
        )}
        <div className="min-w-0">
          <div className="truncate text-xs font-medium text-zinc-900">{title}</div>
          {description && (
            <div className="mt-0.5 truncate text-[11px] text-zinc-500">{description}</div>
          )}
        </div>
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}
