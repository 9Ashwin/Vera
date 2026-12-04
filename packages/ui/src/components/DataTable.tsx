import type { ReactNode } from 'react'
import { cn } from '../cn'

export function Table({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      className={cn(
        'w-full overflow-x-auto rounded-[var(--vera-panel-radius)] border border-[var(--border)] bg-[var(--card)]',
        className,
      )}
    >
      <table className="w-full border-collapse text-left text-[13px]">{children}</table>
    </div>
  )
}

export function TableHead({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <thead
      className={cn(
        'border-b border-[var(--border)] bg-[var(--secondary)] text-[12px] text-[var(--muted-foreground)]',
        className,
      )}
    >
      {children}
    </thead>
  )
}

export function TableBody({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return <tbody className={cn('divide-y divide-[var(--border)]', className)}>{children}</tbody>
}

export function TableRow({
  children,
  onClick,
  className,
}: {
  children: ReactNode
  onClick?: () => void
  className?: string
}) {
  return (
    <tr
      onClick={onClick}
      className={cn(
        'transition-colors duration-150 ease-out hover:bg-[var(--accent)]',
        onClick && 'cursor-pointer',
        className,
      )}
    >
      {children}
    </tr>
  )
}

export function TableHeaderCell({
  children,
  className,
}: {
  children?: ReactNode
  className?: string
}) {
  return <th className={cn('px-4 py-2.5 font-medium', className)}>{children}</th>
}

export function TableCell({
  children,
  className,
}: {
  children?: ReactNode
  className?: string
}) {
  return <td className={cn('px-4 py-3 text-[var(--foreground)]', className)}>{children}</td>
}
