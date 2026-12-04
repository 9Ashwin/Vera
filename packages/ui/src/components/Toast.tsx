import { useEffect } from 'react'
import { cn } from '../cn'

export function FloatingToast({
  message,
  tone = 'default',
  durationMs = 3000,
  onClose,
}: {
  message: string | null
  tone?: 'default' | 'error'
  durationMs?: number
  onClose: () => void
}) {
  useEffect(() => {
    if (!message) return
    const timer = window.setTimeout(onClose, durationMs)
    return () => window.clearTimeout(timer)
  }, [message, durationMs, onClose])

  if (!message) return null
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-5 z-50 flex justify-center px-4">
      <div
        role="status"
        className={cn(
          'vera-glass-popover pointer-events-auto flex items-center gap-2.5 rounded-full px-4 py-2 text-[13px] font-medium',
          tone === 'error'
            ? 'border-[var(--error)]/30 text-[var(--error-foreground)]'
            : 'text-[var(--foreground)]',
        )}
      >
        <span
          className={cn(
            'h-2 w-2 shrink-0 rounded-full',
            tone === 'error' ? 'bg-[var(--error)]' : 'bg-[var(--success)]',
          )}
        />
        <span>{message}</span>
      </div>
    </div>
  )
}
