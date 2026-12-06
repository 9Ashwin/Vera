import { useMemo } from 'react'
import { Clock, Star, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { localizeOrderTabLabel, type ServiceHoursHint } from '@/lib/commerceTypes'
import type { OrderCard } from '@/lib/types'
import { OrderCard as OrderCardView } from '@/components/OrderCard'
import { cn } from '@/components/ui'

interface VisitorModalsProps {
  orderPickerOpen: boolean
  onCloseOrderPicker: () => void
  orderTab: string
  serverOrderTabs: Array<{ id: string; label: string }> | null
  orderList: OrderCard[]
  serviceHours?: ServiceHoursHint | null
  onSelectOrderTab: (tab: string) => Promise<void>
  onSendOrder: (text: string, order: OrderCard) => Promise<void>
  csatOpen: boolean
  onCloseCsat: () => void
  csatSubmitted: boolean
  csatSubmitting?: boolean
  csatScore: number
  onChangeCsatScore: (score: number) => void
  csatTags: string[]
  onChangeCsatTags: React.Dispatch<React.SetStateAction<string[]>>
  csatComment: string
  onChangeCsatComment: (val: string) => void
  onSubmitCsat: () => Promise<void>
  downModalMsgId: string | null
  onCloseDownModal: () => void
  downTags: string[]
  onChangeDownTags: React.Dispatch<React.SetStateAction<string[]>>
  downReason: string
  onChangeDownReason: (val: string) => void
  onSubmitDownFeedback: () => Promise<void>
  lightboxUrl: string | null
  onCloseLightbox: () => void
}

export function VisitorModals({
  orderPickerOpen,
  onCloseOrderPicker,
  orderTab,
  serverOrderTabs,
  orderList,
  serviceHours = null,
  onSelectOrderTab,
  onSendOrder,
  csatOpen,
  onCloseCsat,
  csatSubmitted,
  csatSubmitting = false,
  csatScore,
  onChangeCsatScore,
  csatTags,
  onChangeCsatTags,
  csatComment,
  onChangeCsatComment,
  onSubmitCsat,
  downModalMsgId,
  onCloseDownModal,
  downTags,
  onChangeDownTags,
  downReason,
  onChangeDownReason,
  onSubmitDownFeedback,
  lightboxUrl,
  onCloseLightbox,
}: VisitorModalsProps) {
  const { locale, t } = useI18n()

  const defaultOrderTabs = useMemo(
    () => [
      { id: 'all', label: t('visitor.orderTabAll') },
      { id: 'refundable', label: t('visitor.orderTabRefundable') },
      { id: 'in_transit', label: t('visitor.orderTabInTransit') },
    ],
    [t],
  )
  const orderTabs = serverOrderTabs ?? defaultOrderTabs

  const csatPositiveOptions = useMemo(
    () => [t('visitor.csatTag1'), t('visitor.csatTag2'), t('visitor.csatTag3'), t('visitor.csatTag4')],
    [t],
  )
  const csatNegativeOptions = useMemo(
    () => [
      t('visitor.csatNegTag1'),
      t('visitor.csatNegTag2'),
      t('visitor.csatNegTag3'),
      t('visitor.csatNegTag4'),
      t('visitor.csatNegTag5'),
    ],
    [t],
  )
  const isLowScore = csatScore <= 3
  const csatTagOptions = isLowScore ? csatNegativeOptions : csatPositiveOptions

  const handleStarSelect = (star: number) => {
    if ((csatScore <= 3) !== (star <= 3)) {
      onChangeCsatTags([])
    }
    onChangeCsatScore(star)
  }

  const downReasonOptions = useMemo(
    () => [
      t('visitor.downReason1'),
      t('visitor.downReason2'),
      t('visitor.downReason3'),
      t('visitor.downReason4'),
    ],
    [t],
  )

  return (
    <>
      {/* Modal: Order Picker */}
      {orderPickerOpen && (
        <div
          className="vera-backdrop absolute inset-0 z-30 flex items-end justify-center p-0"
          onClick={onCloseOrderPicker}
        >
          <div
            className="vera-glass-dialog flex max-h-[84%] w-full flex-col rounded-t-2xl border-t border-[var(--border)] p-4 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[var(--foreground)]">
                {t('visitor.selectOrderTitle')}
              </h3>
              <button
                type="button"
                onClick={onCloseOrderPicker}
                className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-3 flex max-w-full flex-wrap items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-1">
              {orderTabs.map((tabItem) => (
                <button
                  key={tabItem.id}
                  type="button"
                  onClick={() => void onSelectOrderTab(tabItem.id)}
                  className={cn(
                    'shrink-0 cursor-pointer whitespace-nowrap rounded-md px-2 py-1 text-[12px] font-medium transition-colors',
                    orderTab === tabItem.id
                      ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  {localizeOrderTabLabel(tabItem.id, tabItem.label, locale)}
                </button>
              ))}
            </div>
            {serviceHours && (
              <div className="mt-2 flex items-center gap-1.5 rounded-lg bg-[var(--secondary)] px-2.5 py-1.5 text-[11px] text-[var(--muted-foreground)]">
                <Clock className="h-3 w-3 shrink-0" />
                <span
                  className={cn(
                    'h-1.5 w-1.5 shrink-0 rounded-full',
                    serviceHours.is_online ? 'bg-[var(--success)]' : 'bg-[var(--warning)]',
                  )}
                />
                <span>
                  {t('visitor.humanServiceHours', {
                    hours: serviceHours.summary,
                    status: serviceHours.is_online
                      ? t('visitor.humanServiceOnline')
                      : t('visitor.humanServiceOffline'),
                  })}
                </span>
              </div>
            )}
            <div className="mt-3 flex-1 space-y-3 overflow-y-auto pr-0.5">
              {orderList.map((o) => (
                <div key={o.order_id} className="space-y-2">
                  <OrderCardView order={o} compact />
                  <button
                    type="button"
                    onClick={() => {
                      onCloseOrderPicker()
                      void onSendOrder(t('visitor.orderAskPrompt', { orderId: o.order_id }), o)
                    }}
                    className="w-full cursor-pointer rounded-lg bg-[var(--primary)] py-2 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
                  >
                    {t('visitor.sendOrderCta')}
                  </button>
                </div>
              ))}
              {orderList.length === 0 && (
                <p className="py-8 text-center text-[13px] text-[var(--muted-foreground)]">
                  {t('visitor.noOrdersInCategory')}
                </p>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Modal: CSAT Rating */}
      {csatOpen && (
        <div
          className="vera-backdrop absolute inset-0 z-30 flex items-end justify-center p-0"
          onClick={onCloseCsat}
        >
          <div
            className="vera-glass-dialog max-h-[88%] w-full overflow-y-auto rounded-t-2xl border-t border-[var(--border)] p-4 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[var(--foreground)]">
                {t('visitor.rateTitle')}
              </h3>
              <button
                type="button"
                onClick={onCloseCsat}
                className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            {csatSubmitted ? (
              <p className="py-6 text-center text-[13px] font-medium text-[var(--success-foreground)]">
                {t('visitor.rateThanks')}
              </p>
            ) : (
              <>
                <div className="mt-4 flex justify-center gap-2">
                  {[1, 2, 3, 4, 5].map((star) => (
                    <button
                      key={star}
                      type="button"
                      onClick={() => handleStarSelect(star)}
                      className="cursor-pointer p-1 transition-transform duration-150 hover:scale-110"
                      aria-label={`${star}`}
                    >
                      <Star
                        className={cn(
                          'h-7 w-7',
                          star <= csatScore
                            ? 'fill-amber-400 text-amber-400'
                            : 'text-[var(--input)]',
                        )}
                      />
                    </button>
                  ))}
                </div>
                {isLowScore && (
                  <p className="mt-3 text-center text-[11.5px] font-medium text-[var(--error-foreground)]">
                    {t('visitor.csatNegPrompt')}
                  </p>
                )}
                <div className="mt-3 flex flex-wrap justify-center gap-2">
                  {csatTagOptions.map((tag) => {
                    const active = csatTags.includes(tag)
                    return (
                      <button
                        key={tag}
                        type="button"
                        onClick={() =>
                          onChangeCsatTags((prev) =>
                            prev.includes(tag) ? prev.filter((x) => x !== tag) : [...prev, tag],
                          )
                        }
                        className={cn(
                          'cursor-pointer rounded-lg border px-2.5 py-1 text-[12.5px] transition-colors',
                          active
                            ? isLowScore
                              ? 'border-[var(--error)]/30 bg-[var(--error-surface)] font-medium text-[var(--error-foreground)]'
                              : 'border-[var(--primary)]/30 bg-[var(--primary)]/10 font-medium text-[var(--primary)]'
                            : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                        )}
                      >
                        {tag}
                      </button>
                    )
                  })}
                </div>
                <textarea
                  value={csatComment}
                  onChange={(e) => onChangeCsatComment(e.target.value)}
                  rows={2}
                  placeholder={t('visitor.ratePlaceholder')}
                  className="mt-4 w-full rounded-xl border border-[var(--input)] bg-[var(--background)] p-3 text-[13px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
                <button
                  type="button"
                  disabled={csatSubmitting}
                  onClick={() => void onSubmitCsat()}
                  className="mt-4 w-full cursor-pointer rounded-xl bg-[var(--primary)] py-2.5 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-60"
                >
                  {t('visitor.rateSubmit')}
                </button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Modal: Downvote Feedback */}
      {downModalMsgId && (
        <div
          className="vera-backdrop absolute inset-0 z-30 flex items-end justify-center p-0"
          onClick={onCloseDownModal}
        >
          <div
            className="vera-glass-dialog max-h-[86%] w-full overflow-y-auto rounded-t-2xl border-t border-[var(--border)] p-4 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between gap-2">
              <h3 className="text-[15px] font-semibold text-[var(--foreground)]">
                {t('visitor.feedbackTitle')}
              </h3>
              <button
                type="button"
                onClick={onCloseDownModal}
                className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <p className="mt-1.5 text-[11.5px] text-[var(--muted-foreground)]">
              {t('visitor.downMultiHint')}
            </p>
            <div className="mt-2.5 flex flex-wrap gap-2">
              {downReasonOptions.map((reason) => {
                const selected = downTags.includes(reason)
                return (
                  <button
                    key={reason}
                    type="button"
                    onClick={() =>
                      onChangeDownTags((prev) =>
                        prev.includes(reason) ? prev.filter((x) => x !== reason) : [...prev, reason],
                      )
                    }
                    className={cn(
                      'cursor-pointer rounded-lg border px-2.5 py-1 text-[12.5px] transition-colors',
                      selected
                        ? 'border-[var(--error)]/30 bg-[var(--error-surface)] font-medium text-[var(--error-foreground)]'
                        : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                    )}
                  >
                    {reason}
                  </button>
                )
              })}
            </div>
            <textarea
              value={downReason}
              onChange={(e) => onChangeDownReason(e.target.value)}
              rows={2}
              placeholder={t('visitor.feedbackPlaceholder')}
              className="mt-3 w-full rounded-xl border border-[var(--input)] bg-[var(--background)] p-3 text-[13px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
            />
            <button
              type="button"
              onClick={() => void onSubmitDownFeedback()}
              className="mt-3 w-full cursor-pointer rounded-xl bg-[var(--primary)] py-2.5 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              {t('visitor.feedbackSubmit')}
            </button>
          </div>
        </div>
      )}

      {/* Image Lightbox */}
      {lightboxUrl && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 p-4"
          onClick={onCloseLightbox}
        >
          <img
            src={lightboxUrl}
            alt={t('visitor.previewImageAlt')}
            className="max-h-full max-w-full rounded-xl object-contain"
          />
        </div>
      )}
    </>
  )
}
