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
    <div role="tablist" className={cn('flex items-center gap-5', className)}>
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
              'relative inline-flex items-center gap-1.5 py-3.5 text-xs font-medium transition-colors',
              active
                ? 'text-zinc-950 after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-zinc-900'
                : 'text-zinc-500 hover:text-zinc-900',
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
        'inline-flex items-center rounded-lg bg-zinc-100 p-0.5 text-zinc-500',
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
              'rounded-md font-medium transition-all',
              size === 'xs' ? 'px-2 py-0.5 text-[11px]' : 'px-2.5 py-1 text-xs',
              active ? 'bg-white text-zinc-950 shadow-2xs' : 'hover:text-zinc-900',
            )}
          >
            {item.label}
          </button>
        )
      })}
    </div>
  )
}
