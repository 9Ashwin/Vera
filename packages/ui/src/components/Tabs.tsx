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
    <div role="tablist" className={cn('flex items-center gap-6 overflow-x-auto', className)}>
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
              'relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 py-4 text-[13px] font-medium transition-colors duration-150 ease-out focus-visible:outline-none focus-visible:text-[#0D6E6E]',
              active
                ? 'text-[#101B1E] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[#0D6E6E]'
                : 'text-[#4A5A60] hover:text-[#101B1E]',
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
        'inline-flex items-center rounded-lg border border-[var(--vera-border-hairline)] bg-[#EEF1F4] p-0.5 text-[#4A5A60]',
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
              'cursor-pointer whitespace-nowrap rounded-md font-medium transition-[background-color,color,box-shadow] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0D6E6E]/35',
              size === 'xs' ? 'px-2.5 py-1 text-[12px]' : 'px-3 py-1 text-[13px]',
              active
                ? 'bg-white text-[#101B1E] shadow-2xs ring-1 ring-[#101B1E]/[0.06]'
                : 'hover:text-[#101B1E]',
            )}
          >
            {item.label}
          </button>
        )
      })}
    </div>
  )
}
