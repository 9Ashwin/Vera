import type { ReactNode } from 'react'
import { cn } from '../cn'

export function Switch({
  checked,
  onCheckedChange,
  disabled,
  ariaLabel,
}: {
  checked: boolean
  onCheckedChange: (checked: boolean) => void
  disabled?: boolean
  ariaLabel?: string
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={() => onCheckedChange(!checked)}
      className={cn(
        'relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border border-transparent transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400/60 focus-visible:ring-offset-1 disabled:cursor-not-allowed disabled:opacity-45',
        checked ? 'bg-zinc-900' : 'bg-zinc-200 hover:bg-zinc-300',
      )}
    >
      <span
        className={cn(
          'pointer-events-none block h-4 w-4 rounded-full bg-white shadow-xs transition-transform duration-150',
          checked ? 'translate-x-4' : 'translate-x-0.5',
        )}
      />
    </button>
  )
}

export function Toggle({
  pressed,
  onPressedChange,
  children,
  disabled,
  className,
}: {
  pressed: boolean
  onPressedChange: (pressed: boolean) => void
  children: ReactNode
  disabled?: boolean
  className?: string
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      disabled={disabled}
      onClick={() => onPressedChange(!pressed)}
      className={cn(
        'inline-flex h-7 items-center gap-1.5 rounded-[var(--vera-control-radius)] border px-2.5 text-xs font-medium transition-colors',
        pressed
          ? 'border-zinc-900 bg-zinc-900 text-white'
          : 'border-zinc-200/90 bg-white text-zinc-600 hover:bg-zinc-50 hover:text-zinc-950',
        className,
      )}
    >
      {children}
    </button>
  )
}
