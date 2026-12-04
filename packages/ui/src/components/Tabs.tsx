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
              'relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 py-4 text-[13px] font-medium transition-colors duration-150 ease-out focus-visible:outline-none focus-visible:text-[#2563EB]',
              active
                ? 'text-[#0F172A] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[#2563EB]'
                : 'text-[#475569] hover:text-[#0F172A]',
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
        'inline-flex items-center rounded-lg border border-[var(--vera-border-hairline)] bg-[#F1F5F9] p-0.5 text-[#475569]',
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
              'cursor-pointer whitespace-nowrap rounded-md font-medium transition-[background-color,color,box-shadow] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2563EB]/30',
              size === 'xs' ? 'px-2.5 py-1 text-[12px]' : 'px-3 py-1 text-[13px]',
              active
                ? 'bg-white text-[#0F172A] shadow-2xs ring-1 ring-slate-200/80'
                : 'hover:text-[#0F172A]',
            )}
          >
            {item.label}
          </button>
        )
      })}
    </div>
  )
}
