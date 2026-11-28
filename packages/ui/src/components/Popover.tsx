import { useRef, type ReactNode } from 'react'
import { cn } from '../cn'
import { useClickOutside } from '../hooks/useClickOutside'
import { useEscapeKey } from '../hooks/useEscapeKey'

export function PopoverPanel({
  open,
  onClose,
  children,
  className,
}: {
  open: boolean
  onClose: () => void
  children: ReactNode
  className?: string
}) {
  const ref = useRef<HTMLDivElement>(null)
  useEscapeKey(open, onClose)
  useClickOutside(ref, open, onClose)

  if (!open) return null
  return (
    <div ref={ref} className={cn('vera-glass-popover z-50 rounded-xl p-3.5', className)}>
      {children}
    </div>
  )
}
