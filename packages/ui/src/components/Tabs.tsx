import type { ReactNode } from 'react'
import { cn } from '../cn'

export interface TabOption<T extends string> {
  id: T
  label: string
  badge?: ReactNode
}

export function UnderlineTabs<T extends string>({
  items,
  value,
  onChange,
  className,
}: {
  items: TabOption<T>[]
  value: T
  onChange: (value: T) => void
  className?: string
}) {
  return (
    <div role="tablist" className={cn('flex items-center gap-5 overflow-x-auto', className)}>
      {items.map((item) => {
        const active = item.id === value
        return (
          <button
            key={item.id}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(item.id)}
            className={cn(
              'relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 py-3.5 text-[13px] font-medium transition-colors duration-150 ease-out focus-visible:outline-none focus-visible:text-[var(--primary)]',
              active
                ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
            )}
          >
            <span>{item.label}</span>
            {item.badge}
          </button>
        )
      })}
    </div>
  )
}

export function SegmentedControl<T extends string>({
  items,
  value,
  onChange,
  size = 'sm',
  className,
}: {
  items: TabOption<T>[]
  value: T
  onChange: (value: T) => void
  size?: 'xs' | 'sm'
  className?: string
}) {
  return (
    <div
      role="radiogroup"
      className={cn(
        'inline-flex items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5 text-[var(--muted-foreground)]',
        className,
      )}
    >
      {items.map((item) => {
        const active = item.id === value
        return (
          <button
            key={item.id}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(item.id)}
            className={cn(
              'cursor-pointer whitespace-nowrap rounded-md font-medium transition-[background-color,color,box-shadow] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/30',
              size === 'xs' ? 'px-2.5 py-1 text-[12px]' : 'px-2.5 py-1 text-[12.5px]',
              active
                ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]'
                : 'hover:text-[var(--foreground)]',
            )}
          >
            {item.label}
          </button>
        )
      })}
    </div>
  )
}
