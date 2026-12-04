import { useState, type ReactNode } from 'react'
import { cn } from '../cn'

export function Tooltip({
  content,
  side = 'top',
  children,
  className,
}: {
  content: ReactNode
  side?: 'top' | 'bottom' | 'left' | 'right'
  children: ReactNode
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const pos =
    side === 'bottom'
      ? 'top-full left-1/2 mt-1.5 -translate-x-1/2'
      : side === 'left'
        ? 'right-full top-1/2 mr-1.5 -translate-y-1/2'
        : side === 'right'
          ? 'left-full top-1/2 ml-1.5 -translate-y-1/2'
          : 'bottom-full left-1/2 mb-1.5 -translate-x-1/2'

  return (
    <span
      className={cn('relative inline-flex', className)}
      onMouseEnter={() => setOpen(true)}
      onMouseLeave={() => setOpen(false)}
      onFocus={() => setOpen(true)}
      onBlur={() => setOpen(false)}
    >
      {children}
      {open && (
        <span
          role="tooltip"
          className={cn(
            'pointer-events-none absolute z-50 whitespace-nowrap rounded-md bg-[var(--primary)] text-[var(--primary-foreground)] px-2 py-1 text-[10px] font-medium text-white shadow-md',
            pos,
          )}
        >
          {content}
        </span>
      )}
    </span>
  )
}

export function InfoHint({ text, className }: { text: string; className?: string }) {
  return (
    <Tooltip content={text} className={className}>
      <span
        tabIndex={0}
        aria-label={text}
        className="inline-flex h-4 w-4 cursor-help items-center justify-center rounded-full border border-[var(--input)] text-[10px] font-medium text-[var(--muted-foreground)] hover:border-zinc-500 hover:text-[var(--foreground)]"
      >
        ?
      </span>
    </Tooltip>
  )
}
