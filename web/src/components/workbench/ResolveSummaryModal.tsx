import { CheckCircle2, Loader2, Sparkles } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { StructuredSessionSummary } from '@/lib/sessionSummary'
import { ModalDialog } from '@vera/ui'

interface ResolveSummaryModalProps {
  open: boolean
  busy: boolean
  assistLoading: boolean
  summary: StructuredSessionSummary
  onChangeSummary: (next: StructuredSessionSummary) => void
  onRefreshAI: () => void
  onClose: () => void
  onConfirm: () => void
}

export function ResolveSummaryModal({
  open,
  busy,
  assistLoading,
  summary,
  onChangeSummary,
  onRefreshAI,
  onClose,
  onConfirm,
}: ResolveSummaryModalProps) {
  const { t } = useI18n()

  const fields: Array<{ key: keyof StructuredSessionSummary; label: string; rows: number }> = [
    { key: 'background', label: t('wb.copilotFieldBackground'), rows: 2 },
    { key: 'customer_issue', label: t('wb.copilotFieldIssue'), rows: 2 },
    { key: 'progress', label: t('wb.copilotFieldProgress'), rows: 2 },
    { key: 'resolution', label: t('wb.copilotFieldResolution'), rows: 2 },
  ]

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t('wb.resolveModalTitle')}
      description={t('wb.resolveModalDesc')}
      closeLabel={t('common.close')}
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <button
            type="button"
            disabled={assistLoading || busy}
            onClick={onRefreshAI}
            className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
          >
            {assistLoading ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin text-[var(--primary)]" />
            ) : (
              <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
            )}
            {t('wb.resolveModalRefreshAI')}
          </button>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="h-8 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] px-3.5 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
            >
              {t('common.cancel')}
            </button>
            <button
              type="button"
              disabled={busy || !summary.resolution.trim()}
              onClick={onConfirm}
              className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 text-xs font-medium text-[var(--primary-foreground)] shadow-2xs transition-[filter] hover:brightness-105 disabled:opacity-40"
            >
              <CheckCircle2 className="h-3.5 w-3.5" />
              {t('wb.resolveModalConfirm')}
            </button>
          </div>
        </div>
      }
    >
      <div className="space-y-2.5 text-xs">
        {fields.map((f) => (
          <div key={f.key}>
            <label className="mb-1 block font-medium text-[var(--foreground)]">{f.label}</label>
            <textarea
              rows={f.rows}
              value={summary[f.key]}
              onChange={(e) => onChangeSummary({ ...summary, [f.key]: e.target.value })}
              className="w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 py-1.5 text-xs leading-relaxed text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
        ))}
      </div>
    </ModalDialog>
  )
}

export function ResolvedSummaryCard({
  summary,
  heading,
  labels,
}: {
  summary: StructuredSessionSummary
  heading: string
  labels: {
    background: string
    issue: string
    progress: string
    resolution: string
  }
}) {
  return (
    <div className="mx-auto mt-2 max-w-md rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 text-left text-[11.5px] shadow-2xs">
      <div className="mb-1.5 font-medium text-[var(--foreground)]">{heading}</div>
      <dl className="space-y-1 text-[var(--muted-foreground)]">
        {summary.background && (
          <div>
            <dt className="inline font-medium text-[var(--foreground)]/85">{labels.background}：</dt>
            <dd className="inline">{summary.background}</dd>
          </div>
        )}
        {summary.customer_issue && (
          <div>
            <dt className="inline font-medium text-[var(--foreground)]/85">{labels.issue}：</dt>
            <dd className="inline">{summary.customer_issue}</dd>
          </div>
        )}
        {summary.progress && (
          <div>
            <dt className="inline font-medium text-[var(--foreground)]/85">{labels.progress}：</dt>
            <dd className="inline">{summary.progress}</dd>
          </div>
        )}
        {summary.resolution && (
          <div>
            <dt className="inline font-medium text-[var(--foreground)]/85">{labels.resolution}：</dt>
            <dd className="inline">{summary.resolution}</dd>
          </div>
        )}
      </dl>
    </div>
  )
}
