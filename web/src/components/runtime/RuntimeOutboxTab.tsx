import { Link } from 'react-router-dom'
import { RotateCcw, Send } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { ChannelOutboxItem } from '@/lib/types'
import {
  Button,
  EmptyState,
  SegmentedControl,
  StatusDot,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  formatTime,
  type StatusTone,
} from '@vera/ui'
import { cn } from '@/components/ui'

export type OutboxFilter = '' | 'pending' | 'processing' | 'sent' | 'dead'

interface RuntimeOutboxTabProps {
  items: ChannelOutboxItem[]
  counts: Record<string, number>
  statusFilter: OutboxFilter
  onChangeStatusFilter: (val: OutboxFilter) => void
  error: string | null
  retryingId: string | null
  onRetry: (item: ChannelOutboxItem) => void
}

export function RuntimeOutboxTab({
  items,
  counts,
  statusFilter,
  onChangeStatusFilter,
  error,
  retryingId,
  onRetry,
}: RuntimeOutboxTabProps) {
  const { t } = useI18n()

  const renderOutboxStatus = (status: string): { tone: StatusTone; label: string } => {
    switch (status) {
      case 'sent':
        return { tone: 'success', label: t('runtime.outbox.statSent') }
      case 'pending':
        return { tone: 'warning', label: t('runtime.outbox.statPending') }
      case 'processing':
        return { tone: 'info', label: t('runtime.outbox.statProcessing') }
      case 'dead':
        return { tone: 'danger', label: t('runtime.outbox.statDead') }
      default:
        return { tone: 'neutral', label: status }
    }
  }

  return (
    <>
      {error && (
        <div
          role="alert"
          className="rounded-xl border border-[var(--error-border)] bg-[var(--error-surface)] px-4 py-3 text-[13px] text-[var(--error-foreground)]"
        >
          {error}
        </div>
      )}

      <section className="space-y-4">
        <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
          {t('runtime.outbox.heading')}
        </h2>

        <div className="grid grid-cols-2 divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] sm:grid-cols-4 sm:divide-x sm:divide-y-0">
          {[
            { key: 'pending', label: t('runtime.outbox.statPending'), count: counts.pending ?? 0, dot: 'bg-[var(--warning)]' },
            { key: 'processing', label: t('runtime.outbox.statProcessing'), count: counts.processing ?? 0, dot: 'bg-[var(--primary)]' },
            { key: 'sent', label: t('runtime.outbox.statSent'), count: counts.sent ?? 0, dot: 'bg-[var(--success)]' },
            { key: 'dead', label: t('runtime.outbox.statDead'), count: counts.dead ?? 0, dot: 'bg-[var(--error)]' },
          ].map((stat) => (
            <div key={stat.key} className="px-5 py-4">
              <div className="flex items-center gap-2 text-[13px] font-medium text-[var(--muted-foreground)]">
                <span className={cn('h-1.5 w-1.5 rounded-full', stat.dot)} />
                <span>{stat.label}</span>
              </div>
              <div className="mt-1.5 text-[24px] font-semibold tracking-[-0.02em] text-[var(--foreground)] tabular-nums">
                {stat.count}
              </div>
            </div>
          ))}
        </div>

        <div className="overflow-x-auto pb-0.5">
          <SegmentedControl<OutboxFilter>
            value={statusFilter}
            onChange={onChangeStatusFilter}
            items={[
              { id: '', label: t('common.all') },
              { id: 'pending', label: t('runtime.outbox.statPending') },
              { id: 'processing', label: t('runtime.outbox.statProcessing') },
              { id: 'sent', label: t('runtime.outbox.statSent') },
              { id: 'dead', label: t('runtime.outbox.statDead') },
            ]}
          />
        </div>

        {items.length === 0 ? (
          <div className="rounded-xl border border-[var(--border)] bg-[var(--card)]">
            <EmptyState
              icon={<Send className="h-7 w-7 text-[var(--muted-foreground)]" />}
              title={t('runtime.outbox.emptyTitle')}
              message={t('runtime.outbox.emptyDesc')}
              action={
                <Link
                  to="/desk/settings?tab=channels"
                  className="inline-flex h-9 items-center justify-center rounded-lg border border-[var(--border)] bg-[var(--card)] px-3.5 text-[13px] font-medium text-[var(--foreground)] shadow-2xs transition-colors duration-150 hover:bg-[var(--secondary)]"
                >
                  {t('runtime.outbox.configureChannels')}
                </Link>
              }
            />
          </div>
        ) : (
          <Table>
            <TableHead>
              <tr>
                <TableHeaderCell>{t('runtime.outbox.colChannel')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.outbox.colRecipient')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.outbox.colStatus')}</TableHeaderCell>
                <TableHeaderCell className="text-right">{t('runtime.outbox.colAttempts')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.outbox.colTimestamp')}</TableHeaderCell>
                <TableHeaderCell>{t('runtime.outbox.colLastError')}</TableHeaderCell>
                <TableHeaderCell className="text-right">{t('runtime.outbox.colAction')}</TableHeaderCell>
              </tr>
            </TableHead>
            <TableBody>
              {items.map((row) => {
                const statusMeta = renderOutboxStatus(row.status)
                const ts = row.sent_at || row.next_attempt_at || row.created_at
                return (
                  <TableRow key={row.id}>
                    <TableCell className="font-medium text-[var(--foreground)]">{row.channel_type}</TableCell>
                    <TableCell>
                      <div className="max-w-[180px] truncate text-[var(--foreground)]">{row.external_user_id}</div>
                      <div className="max-w-[180px] truncate text-[12px] text-[var(--muted-foreground)]" title={row.idempotency_key}>
                        {row.idempotency_key}
                      </div>
                    </TableCell>
                    <TableCell>
                      <StatusDot tone={statusMeta.tone} label={statusMeta.label} />
                    </TableCell>
                    <TableCell className="text-right text-[var(--muted-foreground)] tabular-nums">
                      {row.attempts} / {row.max_attempts}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-[var(--muted-foreground)] tabular-nums">
                      {ts ? formatTime(ts) : '-'}
                    </TableCell>
                    <TableCell>
                      <div
                        className={cn(
                          'max-w-[260px] truncate',
                          row.last_error ? 'text-[var(--error-foreground)]' : 'text-[var(--muted-foreground)]',
                        )}
                        title={row.last_error || undefined}
                      >
                        {row.last_error || '-'}
                      </div>
                    </TableCell>
                    <TableCell className="text-right">
                      {row.status === 'dead' ? (
                        <Button
                          type="button"
                          size="xs"
                          variant="secondary"
                          loading={retryingId === row.id}
                          onClick={() => onRetry(row)}
                        >
                          <RotateCcw className="h-3.5 w-3.5" />
                          {retryingId === row.id ? t('common.retrying') : t('common.retry')}
                        </Button>
                      ) : (
                        <span className="text-[var(--muted-foreground)]">-</span>
                      )}
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        )}
      </section>
    </>
  )
}
