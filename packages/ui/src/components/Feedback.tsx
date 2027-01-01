import type { HTMLAttributes, ReactNode } from 'react'
import { cn } from '../cn'
import { CopyButton } from './Button'

export function Spinner({
  size = 'sm',
  className,
}: {
  size?: 'xs' | 'sm' | 'md'
  className?: string
}) {
  return (
    <span
      data-slot="spinner"
      role="status"
      aria-label="Loading"
      className={cn(
        'inline-block shrink-0 animate-spin rounded-full border-2 border-current border-t-transparent',
        size === 'xs' && 'h-3 w-3',
        size === 'sm' && 'h-3.5 w-3.5',
        size === 'md' && 'h-5 w-5',
        className,
      )}
    />
  )
}

export function Skeleton({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div
      data-slot="skeleton"
      className={cn('animate-pulse rounded-md bg-[var(--muted)]', className)}
      {...props}
    />
  )
}

export function Progress({
  value,
  max = 100,
  className,
}: {
  value: number
  max?: number
  className?: string
}) {
  const pct = Math.min(100, Math.max(0, max > 0 ? (value / max) * 100 : 0))
  return (
    <div
      data-slot="progress"
      role="progressbar"
      aria-valuenow={Math.round(pct)}
      aria-valuemin={0}
      aria-valuemax={100}
      className={cn('h-1.5 w-full overflow-hidden rounded-full bg-[var(--muted)]', className)}
    >
      <div
        className="h-full rounded-full bg-[var(--primary)] transition-[width] duration-200 ease-out"
        style={{ width: `${pct}%` }}
      />
    </div>
  )
}

export type CalloutTone = 'neutral' | 'info' | 'success' | 'warning' | 'danger'

export interface CalloutBannerProps {
  tone?: CalloutTone
  title?: string
  description?: ReactNode
  icon?: ReactNode
  action?: ReactNode
  onDismiss?: () => void
  dismissLabel?: string
  className?: string
}

const CALLOUT_TONES: Record<CalloutTone, string> = {
  neutral: 'border-[var(--border)] bg-[var(--muted)]/50 text-[var(--foreground)]',
  info: 'border-[var(--primary)]/25 bg-[var(--primary-subtle)] text-[var(--foreground)]',
  success: 'border-[var(--success)]/25 bg-[var(--success-subtle)] text-[var(--foreground)]',
  warning: 'border-[var(--warning)]/25 bg-[var(--warning-subtle)] text-[var(--foreground)]',
  danger: 'border-[var(--error)]/25 bg-[var(--error-subtle)] text-[var(--foreground)]',
}

export function CalloutBanner({
  tone = 'neutral',
  title,
  description,
  icon,
  action,
  onDismiss,
  dismissLabel = 'Dismiss',
  className,
}: CalloutBannerProps) {
  return (
    <div
      data-slot="callout-banner"
      data-tone={tone}
      role={tone === 'danger' ? 'alert' : 'status'}
      className={cn(
        'flex items-start gap-2.5 rounded-[var(--vera-panel-radius)] border px-3.5 py-2.5 text-xs',
        CALLOUT_TONES[tone],
        className,
      )}
    >
      {icon && <span className="mt-0.5 shrink-0">{icon}</span>}
      <div className="min-w-0 flex-1">
        {title && <div className="font-medium text-[var(--foreground)]">{title}</div>}
        {description && (
          <div className={cn('leading-relaxed text-[var(--muted-foreground)]', title && 'mt-0.5')}>
            {description}
          </div>
        )}
      </div>
      {action && <div className="shrink-0">{action}</div>}
      {onDismiss && (
        <button
          type="button"
          onClick={onDismiss}
          aria-label={dismissLabel}
          className="flex h-6 w-6 shrink-0 cursor-pointer items-center justify-center rounded-md text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
        >
          ✕
        </button>
      )}
    </div>
  )
}

export interface CodePanelProps {
  code: string
  copyLabel?: string
  copiedLabel?: string
  wrap?: boolean
  className?: string
}

export function CodePanel({
  code,
  copyLabel = 'Copy',
  copiedLabel = 'Copied',
  wrap = false,
  className,
}: CodePanelProps) {
  return (
    <div
      data-slot="code-panel"
      className={cn(
        'flex items-start justify-between gap-2 rounded-[var(--vera-control-radius)] border border-[var(--border)] bg-[var(--muted)]/55 px-3 py-2',
        className,
      )}
    >
      <pre
        className={cn(
          'min-w-0 flex-1 font-mono text-xs leading-relaxed text-[var(--foreground)]',
          wrap ? 'whitespace-pre-wrap break-all' : 'overflow-x-auto whitespace-pre',
        )}
      >
        <code>{code}</code>
      </pre>
      <CopyButton value={code} copyLabel={copyLabel} copiedLabel={copiedLabel} />
    </div>
  )
}
