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
        'rounded-[var(--vera-panel-radius)] border border-[var(--vera-border-hairline)] bg-white',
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
        'flex items-start justify-between gap-3 border-b border-[var(--vera-border-hairline)] px-4 py-3.5',
        className,
      )}
    >
      <div className="min-w-0">
        <h3 className="text-sm font-semibold text-[#0F172A]">{title}</h3>
        {description && <p className="mt-0.5 text-[13px] text-[#475569]">{description}</p>}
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
        'flex items-center justify-end gap-2 border-t border-[var(--vera-border-hairline)] bg-[#F8FAFC] px-4 py-3',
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
        'flex items-center justify-between gap-3 rounded-[var(--vera-panel-radius)] border border-[var(--vera-border-hairline)] bg-white px-4 py-3 transition-colors duration-150 ease-out',
        interactive && 'cursor-pointer hover:border-[#2563EB]/35 hover:bg-[#F8FAFC]',
        className,
      )}
    >
      <div className="flex min-w-0 items-center gap-3">
        {icon && (
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[#F1F5F9] text-[#475569]">
            {icon}
          </span>
        )}
        <div className="min-w-0">
          <div className="truncate text-[13px] font-medium text-[#0F172A]">{title}</div>
          {description && (
            <div className="mt-0.5 truncate text-[13px] text-[#475569]">{description}</div>
          )}
        </div>
      </div>
      {action && <div className="shrink-0">{action}</div>}
    </div>
  )
}
