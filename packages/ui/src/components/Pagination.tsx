import { cn } from '../cn'
import { Button } from './Button'

export function Pagination({
  page,
  totalPages,
  onPageChange,
  prevLabel = 'Prev',
  nextLabel = 'Next',
  className,
}: {
  page: number
  totalPages: number
  onPageChange: (page: number) => void
  prevLabel?: string
  nextLabel?: string
  className?: string
}) {
  if (totalPages <= 1) return null
  return (
    <div className={cn('flex items-center justify-between gap-2 text-xs', className)}>
      <span className="text-[11px] text-[var(--muted-foreground)]">
        {page} / {totalPages}
      </span>
      <div className="flex items-center gap-1.5">
        <Button
          size="xs"
          variant="secondary"
          disabled={page <= 1}
          onClick={() => onPageChange(page - 1)}
        >
          {prevLabel}
        </Button>
        <Button
          size="xs"
          variant="secondary"
          disabled={page >= totalPages}
          onClick={() => onPageChange(page + 1)}
        >
          {nextLabel}
        </Button>
      </div>
    </div>
  )
}
