import { useState, type ReactNode } from 'react'
import { cn } from '../cn'

export function Collapsible({
  title,
  subtitle,
  defaultOpen = false,
  children,
  className,
}: {
  title: ReactNode
  subtitle?: ReactNode
  defaultOpen?: boolean
  children: ReactNode
  className?: string
}) {
  const [open, setOpen] = useState(defaultOpen)
  return (
    <div className={cn('rounded-xl border border-zinc-200/75 bg-white', className)}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="flex w-full items-center justify-between gap-3 px-3.5 py-2.5 text-left transition-colors hover:bg-zinc-50/80"
      >
        <div className="min-w-0">
          <div className="text-xs font-medium text-zinc-900">{title}</div>
          {subtitle && <div className="mt-0.5 text-[11px] text-zinc-500">{subtitle}</div>}
        </div>
        <span
          className={cn(
            'shrink-0 text-[10px] text-zinc-400 transition-transform duration-150',
            open && 'rotate-180',
          )}
        >
          ▾
        </span>
      </button>
      {open && <div className="border-t border-zinc-100 px-3.5 py-3 text-xs">{children}</div>}
    </div>
  )
}

export interface AccordionItem {
  id: string
  title: ReactNode
  subtitle?: ReactNode
  content: ReactNode
}

export function Accordion({
  items,
  defaultOpenId,
  className,
}: {
  items: AccordionItem[]
  defaultOpenId?: string
  className?: string
}) {
  const [openId, setOpenId] = useState<string | null>(defaultOpenId ?? null)
  return (
    <div
      className={cn(
        'divide-y divide-zinc-200/70 overflow-hidden rounded-xl border border-zinc-200/80 bg-white',
        className,
      )}
    >
      {items.map((item) => {
        const open = openId === item.id
        return (
          <div key={item.id}>
            <button
              type="button"
              aria-expanded={open}
              onClick={() => setOpenId(open ? null : item.id)}
              className="flex w-full items-center justify-between gap-3 px-4 py-3 text-left transition-colors hover:bg-zinc-50/70"
            >
              <div className="min-w-0">
                <div className="text-xs font-medium text-zinc-900">{item.title}</div>
                {item.subtitle && (
                  <div className="mt-0.5 text-[11px] text-zinc-500">{item.subtitle}</div>
                )}
              </div>
              <span
                className={cn(
                  'shrink-0 text-[10px] text-zinc-400 transition-transform duration-150',
                  open && 'rotate-180',
                )}
              >
                ▾
              </span>
            </button>
            {open && <div className="bg-zinc-50/40 px-4 pb-3.5 pt-1 text-xs">{item.content}</div>}
          </div>
        )
      })}
    </div>
  )
}
