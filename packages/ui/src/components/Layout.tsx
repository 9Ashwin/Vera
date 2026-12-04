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
        'flex shrink-0 flex-col border-b border-[var(--vera-border-hairline)] bg-white px-4 md:min-h-[var(--vera-topbar-height)] md:flex-row md:items-center md:justify-between md:gap-4 md:px-6',
        className,
      )}
    >
      <div className="flex min-w-0 items-center justify-between gap-3 py-3 md:justify-start md:gap-6 md:py-0">
        <h1 className="shrink-0 text-[18px] font-semibold tracking-[-0.02em] text-[#0F172A]">
          {title}
        </h1>
        {tabs && <div className="hidden min-w-0 md:block">{tabs}</div>}
        {actions && <div className="flex shrink-0 items-center gap-2 md:hidden">{actions}</div>}
      </div>
      {tabs && (
        <div className="-mx-4 border-t border-[var(--vera-border-hairline)] px-4 md:hidden">
          {tabs}
        </div>
      )}
      {actions && <div className="hidden shrink-0 items-center gap-2 py-2 md:flex">{actions}</div>}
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
        'divide-y divide-[var(--vera-border-hairline)] overflow-hidden rounded-[var(--vera-panel-radius)] border border-[var(--vera-border-hairline)] bg-white',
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
          <div className="text-[14px] font-medium text-[#0F172A]">{title}</div>
          {description && (
            <div className="mt-0.5 text-[13px] leading-relaxed text-[#475569]">{description}</div>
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
          <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[#0F172A]">{title}</h2>
          {description && <p className="mt-1 text-[13px] text-[#475569]">{description}</p>}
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
        'shrink-0 bg-[var(--vera-border-hairline)]',
        orientation === 'horizontal' ? 'h-px w-full' : 'h-full w-px',
        className,
      )}
    />
  )
}
