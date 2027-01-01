import { useState } from 'react'
import { ChevronDown, ChevronRight } from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@vera/ui'
import type { ContextDebugCompaction } from '@/lib/api/contextDebugApi'

interface ContextDebugCompactionSectionProps {
  compaction?: ContextDebugCompaction
}

function formatCompactionTimestamp(iso: string, locale: string): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(locale === 'en' ? 'en-US' : 'zh-CN', { hour12: false })
}

export function ContextDebugCompactionSection({ compaction }: ContextDebugCompactionSectionProps) {
  const { locale, t } = useI18n()
  const [summaryOpen, setSummaryOpen] = useState(true)
  const source = compaction?.source ?? 'unavailable'
  const available = source === 'adk_session'
  const threshold = compaction?.threshold_tokens ?? 6000
  const retention = compaction?.event_retention_size ?? 10
  const sourceLabel =
    source === 'adk_session'
      ? t('workbench.contextDebug.compactionSourceAdkSession')
      : t('workbench.contextDebug.compactionSourceUnavailable')

  const metaItems = [
    {
      key: 'threshold',
      label: t('workbench.contextDebug.compactionThreshold'),
      value: t('workbench.contextDebug.tokenCount', { count: threshold }),
    },
    {
      key: 'retention',
      label: t('workbench.contextDebug.compactionRetention'),
      value: String(retention),
    },
    {
      key: 'source',
      label: t('workbench.contextDebug.compactionSource'),
      value: sourceLabel,
    },
    {
      key: 'session',
      label: t('workbench.contextDebug.compactionSessionId'),
      value: compaction?.session_id || '—',
    },
  ]

  const stats = compaction
    ? [
        {
          key: 'events',
          label: t('workbench.contextDebug.compactionEventCount'),
          value: String(compaction.adk_event_count),
        },
        {
          key: 'compactions',
          label: t('workbench.contextDebug.compactionCount'),
          value: String(compaction.compaction_count),
        },
        {
          key: 'retained',
          label: t('workbench.contextDebug.compactionRetainedEvents'),
          value: String(compaction.retained_events),
        },
        {
          key: 'latest',
          label: t('workbench.contextDebug.compactionLatestAt'),
          value: formatCompactionTimestamp(compaction.latest_compacted_at, locale),
        },
      ]
    : []

  return (
    <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--muted-foreground)]">
          {t('workbench.contextDebug.compactionTitle')}
        </div>
        <div className="flex items-center gap-1.5">
          <span
            className={cn(
              'rounded-md px-1.5 py-0.5 text-[10px] font-semibold',
              available
                ? 'bg-[var(--primary)]/10 text-[var(--primary)]'
                : 'bg-[var(--secondary)] text-[var(--muted-foreground)]',
            )}
          >
            {sourceLabel}
          </span>
          <span
            className={cn(
              'rounded-md px-1.5 py-0.5 text-[10px] font-medium',
              compaction?.enabled
                ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                : 'bg-[var(--secondary)] text-[var(--muted-foreground)]',
            )}
          >
            {compaction?.enabled
              ? t('workbench.contextDebug.compactionEnabled')
              : t('workbench.contextDebug.compactionDisabled')}
          </span>
        </div>
      </div>

      <div className="mt-2.5 grid gap-2 sm:grid-cols-2">
        {metaItems.map((item) => (
          <div key={item.key} className="rounded-lg border border-[var(--border)] p-2">
            <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
              {item.label}
            </div>
            <div className="mt-0.5 break-all font-mono text-[11.5px] text-[var(--foreground)]">
              {item.value}
            </div>
          </div>
        ))}
      </div>

      {!available ? (
        <div className="mt-3 rounded-xl border border-dashed border-[var(--border)] px-3 py-5 text-center text-[11px] text-[var(--muted-foreground)]">
          {t('workbench.contextDebug.compactionUnavailable')}
        </div>
      ) : (
        <>
          <div className="mt-2.5 grid grid-cols-2 gap-2 sm:grid-cols-4">
            {stats.map((stat) => (
              <div key={stat.key} className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-2">
                <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                  {stat.label}
                </div>
                <div className="mt-0.5 text-[12px] font-semibold tabular-nums text-[var(--foreground)]">
                  {stat.value}
                </div>
              </div>
            ))}
          </div>

          <div className="mt-2.5 rounded-lg border border-[var(--border)]">
            {compaction && compaction.latest_summary ? (
              <>
                <button
                  type="button"
                  onClick={() => setSummaryOpen((open) => !open)}
                  className="flex w-full cursor-pointer items-center justify-between gap-2 px-2.5 py-2 text-left"
                >
                  <span className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--foreground)]">
                    {summaryOpen ? (
                      <ChevronDown className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    ) : (
                      <ChevronRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                    )}
                    {t('workbench.contextDebug.compactionLatestSummary')}
                  </span>
                  <span className="text-[10.5px] text-[var(--muted-foreground)]">
                    {summaryOpen
                      ? t('workbench.contextDebug.collapse')
                      : t('workbench.contextDebug.expand')}
                  </span>
                </button>
                {summaryOpen && (
                  <pre className="mx-2.5 mb-2.5 max-h-40 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-[var(--border)] bg-[var(--secondary)] p-2.5 font-mono text-[11px] leading-relaxed text-[var(--foreground)]">
                    {compaction.latest_summary}
                  </pre>
                )}
              </>
            ) : (
              <div className="px-2.5 py-3 text-center text-[11px] text-[var(--muted-foreground)]">
                {compaction && compaction.compaction_count > 0
                  ? t('workbench.contextDebug.compactionNoSummary')
                  : t('workbench.contextDebug.compactionNoCompaction')}
              </div>
            )}
          </div>
        </>
      )}
    </section>
  )
}
