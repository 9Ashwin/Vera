import { cn } from '../cn'

export function Progress({
  value,
  max = 100,
  className,
}: {
  value: number
  max?: number
  className?: string
}) {
  const pct = Math.max(0, Math.min(100, (value / (max || 100)) * 100))
  return (
    <div
      role="progressbar"
      aria-valuenow={Math.round(pct)}
      aria-valuemin={0}
      aria-valuemax={100}
      className={cn('h-1.5 w-full overflow-hidden rounded-full bg-[var(--accent)]', className)}
    >
      <div
        className="h-full rounded-full bg-zinc-900 transition-[width] duration-200"
        style={{ width: `${pct}%` }}
      />
    </div>
  )
}

export function Spinner({
  size = 'sm',
  className,
}: {
  size?: 'xs' | 'sm' | 'md'
  className?: string
}) {
  const dim = size === 'xs' ? 'h-3 w-3' : size === 'md' ? 'h-5 w-5' : 'h-4 w-4'
  return (
    <span
      role="status"
      aria-label="Loading"
      className={cn(
        'inline-block animate-spin rounded-full border-2 border-[var(--input)] border-t-zinc-900',
        dim,
        className,
      )}
    />
  )
}

export function InlineLoadingRow({
  label = 'Loading...',
  className,
}: {
  label?: string
  className?: string
}) {
  return (
    <div className={cn('flex items-center gap-2 py-2 text-xs text-[var(--muted-foreground)]', className)}>
      <Spinner size="xs" />
      <span>{label}</span>
    </div>
  )
}

export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('animate-pulse rounded-md bg-[var(--accent)]', className)} />
}
