import type { ReactNode } from 'react'
import { cn } from '../cn'

export function PageHeader({
  title,
  tabs,
  actions,
  className,
}: {
  title: string
  tabs?: ReactNode
  actions?: ReactNode
  className?: string
}) {
  return (
    <header
      className={cn(
        'flex h-[var(--vera-topbar-height)] shrink-0 items-center justify-between border-b border-zinc-200/70 bg-white px-6',
        className,
      )}
    >
      <div className="flex items-center gap-6">
        <h1 className="text-sm font-semibold tracking-tight text-zinc-900">{title}</h1>
        {tabs}
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </header>
  )
}

export function SettingsGroup({
  children,
  className,
}: {
  children: ReactNode
  className?: string
}) {
  return (
    <div
      data-slot="settings-group"
      className={cn(
        'divide-y divide-zinc-200/60 overflow-hidden rounded-xl border border-zinc-200/70 bg-[#FAFAFA]/55',
        className,
      )}
    >
      {children}
    </div>
  )
}

export function SettingsRow({
  title,
  description,
  control,
  children,
  className,
}: {
  title: string
  description?: string
  control?: ReactNode
  children?: ReactNode
  className?: string
}) {
  return (
    <div
      data-slot="settings-row"
      className={cn('px-[var(--vera-density-row-px)] py-[var(--vera-density-row-py)]', className)}
    >
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0">
          <div className="text-xs font-medium text-zinc-900">{title}</div>
          {description && (
            <div className="mt-0.5 text-[11px] leading-relaxed text-zinc-500">{description}</div>
          )}
        </div>
        {control && <div className="shrink-0">{control}</div>}
      </div>
      {children && <div className="mt-3">{children}</div>}
    </div>
  )
}

export function SectionBlock({
  title,
  description,
  action,
  children,
  className,
}: {
  title: string
  description?: string
  action?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={cn('py-6 first:pt-0', className)}>
      <div className="flex items-start justify-between gap-4">
        <div>
          <h3 className="text-sm font-medium text-zinc-900">{title}</h3>
          {description && <p className="mt-0.5 text-xs text-zinc-500">{description}</p>}
        </div>
        {action}
      </div>
      <div className="mt-4">{children}</div>
    </section>
  )
}

export function Separator({
  orientation = 'horizontal',
  className,
}: {
  orientation?: 'horizontal' | 'vertical'
  className?: string
}) {
  return (
    <div
      role="separator"
      aria-orientation={orientation}
      className={cn(
        'shrink-0 bg-zinc-200/70',
        orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px',
        className,
      )}
    />
  )
}
