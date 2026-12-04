import { cn } from '../cn'

export interface BreadcrumbItem {
  label: string
  onClick?: () => void
}

export function Breadcrumb({
  items,
  className,
}: {
  items: BreadcrumbItem[]
  className?: string
}) {
  return (
    <nav aria-label="Breadcrumb" className={cn('flex items-center gap-1.5 text-xs', className)}>
      {items.map((item, idx) => {
        const isLast = idx === items.length - 1
        return (
          <span key={`${item.label}-${idx}`} className="inline-flex items-center gap-1.5">
            {idx > 0 && <span className="text-zinc-300">/</span>}
            {item.onClick && !isLast ? (
              <button
                type="button"
                onClick={item.onClick}
                className="text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)]"
              >
                {item.label}
              </button>
            ) : (
              <span className={cn(isLast ? 'font-medium text-[var(--foreground)]' : 'text-[var(--muted-foreground)]')}>
                {item.label}
              </span>
            )}
          </span>
        )
      })}
    </nav>
  )
}
