import { Loader2, Sparkles } from 'lucide-react'
import { useI18n } from '@/i18n'
import { ModalDialog } from '@vera/ui'

interface CreateTicketModalProps {
  open: boolean
  onClose: () => void
  busy: boolean
  assistLoading?: boolean
  title: string
  onChangeTitle: (val: string) => void
  category: string
  onChangeCategory: (val: string) => void
  priority: string
  onChangePriority: (val: string) => void
  description: string
  onChangeDescription: (val: string) => void
  onAutoFillSummary?: () => void
  onSubmit: () => void
}

export function CreateTicketModal({
  open,
  onClose,
  busy,
  assistLoading = false,
  title,
  onChangeTitle,
  category,
  onChangeCategory,
  priority,
  onChangePriority,
  description,
  onChangeDescription,
  onAutoFillSummary,
  onSubmit,
}: CreateTicketModalProps) {
  const { locale, t } = useI18n()

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t('tickets.createModalTitle')}
      description={
        locale === 'en'
          ? 'Link the current customer & transcript to track SLA resolution in Tickets.'
          : '关联当前客户与对话上下文，进入工单台跟进 SLA'
      }
      footer={
        <>
          <button
            type="button"
            onClick={onClose}
            className="h-8 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] px-3.5 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] active:scale-[0.97]"
          >
            {t('common.cancel')}
          </button>
          <button
            type="button"
            disabled={busy || !title.trim()}
            onClick={onSubmit}
            className="h-8 cursor-pointer rounded-lg bg-[var(--primary)] px-4 text-xs font-medium text-[var(--primary-foreground)] shadow-2xs transition-[filter,transform] hover:brightness-105 active:scale-[0.97] disabled:opacity-40"
          >
            {t('tickets.createSubmit')}
          </button>
        </>
      }
    >
      <div className="space-y-3 text-xs">
        <div>
          <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldTitle')}</label>
          <input
            value={title}
            onChange={(e) => onChangeTitle(e.target.value)}
            className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
        </div>
        <div className="grid grid-cols-2 gap-3">
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldCategory')}</label>
            <select
              value={category}
              onChange={(e) => onChangeCategory(e.target.value)}
              className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            >
              <option value="refund">{t('tickets.catRefund')}</option>
              <option value="shipping">{t('tickets.catShipping')}</option>
              <option value="invoice">{t('tickets.catInvoice')}</option>
              <option value="complaint">{t('tickets.catComplaint')}</option>
              <option value="general">{t('tickets.catGeneral')}</option>
            </select>
          </div>
          <div>
            <label className="mb-1 block font-medium text-[var(--foreground)]">{t('tickets.fieldPriority')}</label>
            <select
              value={priority}
              onChange={(e) => onChangePriority(e.target.value)}
              className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            >
              <option value="low">{t('tickets.priorityLow')} (SLA 72h)</option>
              <option value="normal">{t('tickets.priorityNormal')} (SLA 24h)</option>
              <option value="urgent">{t('tickets.priorityUrgent')} (SLA 4h)</option>
              <option value="critical">{t('tickets.priorityCritical')} (SLA 2h)</option>
            </select>
          </div>
        </div>
        <div>
          <div className="mb-1 flex items-center justify-between gap-2">
            <label className="font-medium text-[var(--foreground)]">{t('tickets.fieldDesc')}</label>
            {onAutoFillSummary && (
              <button
                type="button"
                disabled={assistLoading || busy}
                onClick={onAutoFillSummary}
                className="inline-flex cursor-pointer items-center gap-1 rounded-md px-2 py-0.5 text-[11px] font-medium text-[var(--primary)] transition-colors hover:bg-[var(--primary)]/10 disabled:opacity-50"
              >
                {assistLoading ? (
                  <Loader2 className="h-3 w-3 animate-spin" />
                ) : (
                  <Sparkles className="h-3 w-3" />
                )}
                {t('tickets.autoFillSummaryBtn')}
              </button>
            )}
          </div>
          <textarea
            rows={4}
            value={description}
            onChange={(e) => onChangeDescription(e.target.value)}
            className="w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 py-2 text-sm text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
          />
        </div>
      </div>
    </ModalDialog>
  )
}
