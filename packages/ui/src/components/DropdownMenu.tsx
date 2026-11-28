import { useRef, useState, type ReactNode } from 'react'
import { cn } from '../cn'
import { useClickOutside } from '../hooks/useClickOutside'
import { useEscapeKey } from '../hooks/useEscapeKey'

export interface DropdownMenuItem {
  id: string
  label: string
  icon?: ReactNode
  shortcut?: string
  danger?: boolean
  disabled?: boolean
  onSelect: () => void
}

export function DropdownMenu({
  trigger,
  items,
  align = 'right',
  className,
}: {
  trigger: ReactNode
  items: DropdownMenuItem[]
  align?: 'left' | 'right'
  className?: string
}) {
  const [open, setOpen] = useState(false)
  const containerRef = useRef<HTMLDivElement>(null)
  useEscapeKey(open, () => setOpen(false))
  useClickOutside(containerRef, open, () => setOpen(false))

  return (
    <div ref={containerRef} className={cn('relative inline-flex', className)}>
      <div onClick={() => setOpen((v) => !v)}>{trigger}</div>
      {open && (
        <div
          role="menu"
          className={cn(
            'vera-glass-popover absolute top-full z-50 mt-1.5 min-w-[180px] rounded-xl p-1',
            align === 'right' ? 'right-0' : 'left-0',
          )}
        >
          {items.map((item) => (
            <button
              key={item.id}
              type="button"
              role="menuitem"
              disabled={item.disabled}
              onClick={() => {
                setOpen(false)
                item.onSelect()
              }}
              className={cn(
                'flex w-full items-center justify-between gap-3 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors disabled:pointer-events-none disabled:opacity-40',
                item.danger
                  ? 'text-rose-600 hover:bg-rose-50'
                  : 'text-zinc-700 hover:bg-zinc-900/[0.05] hover:text-zinc-950',
              )}
            >
              <span className="flex min-w-0 items-center gap-2">
                {item.icon && <span className="shrink-0 opacity-75">{item.icon}</span>}
                <span className="truncate">{item.label}</span>
              </span>
              {item.shortcut && (
                <span className="shrink-0 text-[10px] text-zinc-400">{item.shortcut}</span>
              )}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
