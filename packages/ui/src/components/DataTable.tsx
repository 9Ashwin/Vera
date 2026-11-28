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
        'w-full overflow-x-auto rounded-xl border border-zinc-200/80 bg-white',
        className,
      )}
    >
      <table className="w-full border-collapse text-left text-xs">{children}</table>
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
    <thead className={cn('border-b border-zinc-200/70 bg-zinc-50/70 text-[11px] text-zinc-500', className)}>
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
  return <tbody className={cn('divide-y divide-zinc-100', className)}>{children}</tbody>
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
        'transition-colors hover:bg-zinc-50/80',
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
  return <th className={cn('px-3.5 py-2.5 font-medium', className)}>{children}</th>
}

export function TableCell({
  children,
  className,
}: {
  children?: ReactNode
  className?: string
}) {
  return <td className={cn('px-3.5 py-2.5 text-zinc-700', className)}>{children}</td>
}
