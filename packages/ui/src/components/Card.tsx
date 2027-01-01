import type { HTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'

export function Card({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="card"
      className={cn(
        'rounded-[var(--vera-panel-radius)] border border-[var(--border)] bg-[var(--card)] text-[var(--card-foreground)]',
        className,
      )}
      {...props}
    />
  )
}

export function CardHeader({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="card-header"
      className={cn('flex items-start justify-between gap-3 px-4 pt-4 pb-2', className)}
      {...props}
    />
  )
}

export function CardTitle({ className, ...props }: HTMLAttributes<HTMLHeadingElement>) {
  return (
    <h3
      data-slot="card-title"
      className={cn('text-sm font-semibold tracking-tight text-[var(--foreground)]', className)}
      {...props}
    />
  )
}

export function CardDescription({ className, ...props }: HTMLAttributes<HTMLParagraphElement>) {
  return (
    <p
      data-slot="card-description"
      className={cn('mt-0.5 text-xs leading-relaxed text-[var(--muted-foreground)]', className)}
      {...props}
    />
  )
}

export function CardContent({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div data-slot="card-content" className={cn('px-4 pb-4', className)} {...props} />
}

export function CardFooter({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="card-footer"
      className={cn(
        'flex items-center justify-end gap-2 border-t border-[var(--border)] px-4 py-3',
        className,
      )}
      {...props}
    />
  )
}

export interface ActionCardProps {
  title: string
  description?: string
  icon?: ReactNode
  trailing?: ReactNode
  onClick?: () => void
  disabled?: boolean
  className?: string
}

export function ActionCard({
  title,
  description,
  icon,
  trailing,
  onClick,
  disabled = false,
  className,
}: ActionCardProps) {
  return (
    <button
      type="button"
      data-slot="action-card"
      disabled={disabled}
      onClick={onClick}
      className={cn(
        'group flex w-full cursor-pointer items-center gap-3 rounded-[var(--vera-panel-radius)] border border-[var(--border)] bg-[var(--card)] px-4 py-3 text-left transition-colors hover:border-[var(--border-strong)] hover:bg-[var(--accent)]/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40 disabled:pointer-events-none disabled:opacity-50',
        className,
      )}
    >
      {icon && (
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-[var(--muted)] text-[var(--muted-foreground)] transition-colors group-hover:text-[var(--foreground)]">
          {icon}
        </span>
      )}
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[13.5px] font-medium text-[var(--foreground)]">
          {title}
        </span>
        {description && (
          <span className="mt-0.5 block text-xs leading-relaxed text-[var(--muted-foreground)]">
            {description}
          </span>
        )}
      </span>
      {trailing && <span className="shrink-0 text-[var(--muted-foreground)]">{trailing}</span>}
    </button>
  )
}
