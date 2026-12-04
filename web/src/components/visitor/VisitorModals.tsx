import { useMemo } from 'react'
import { Headphones, MessageSquarePlus, Star, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { getDeskPortalUrl } from '@/lib/portal'
import type { Citation, Conversation, DemoBuyer, OrderCard } from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { OrderCard as OrderCardView } from '@/components/OrderCard'
import { cn, formatTime } from '@/components/ui'

interface VisitorModalsProps {
  token: string
  embedMode: boolean
  workspaceSlug: string
  orderPickerOpen: boolean
  onCloseOrderPicker: () => void
  orderTab: string
  serverOrderTabs: Array<{ id: string; label: string }> | null
  orderList: OrderCard[]
  onSelectOrderTab: (tab: string) => Promise<void>
  onSendOrder: (text: string, order: OrderCard) => Promise<void>
  csatOpen: boolean
  onCloseCsat: () => void
  csatSubmitted: boolean
  csatScore: number
  onChangeCsatScore: (score: number) => void
  csatTags: string[]
  onChangeCsatTags: React.Dispatch<React.SetStateAction<string[]>>
  csatComment: string
  onChangeCsatComment: (val: string) => void
  onSubmitCsat: () => Promise<void>
  historyOpen: boolean
  onCloseHistory: () => void
  conversations: Conversation[]
  activeConvId?: string
  onNewConversation: () => Promise<void>
  onSelectConversation: (convId: string) => Promise<void>
  buyers: DemoBuyer[]
  selectedBuyerExt: string
  onSwitchBuyer: (externalId: string, displayName: string) => Promise<void>
  activeCitation: Citation | null
  onCloseCitation: () => void
  downModalMsgId: string | null
  onCloseDownModal: () => void
  downReason: string
  onChangeDownReason: (val: string) => void
  onSubmitDownFeedback: () => Promise<void>
  lightboxUrl: string | null
  onCloseLightbox: () => void
}

export function VisitorModals({
  token,
  embedMode,
  workspaceSlug,
  orderPickerOpen,
  onCloseOrderPicker,
  orderTab,
  serverOrderTabs,
  orderList,
  onSelectOrderTab,
  onSendOrder,
  csatOpen,
  onCloseCsat,
  csatSubmitted,
  csatScore,
  onChangeCsatScore,
  csatTags,
  onChangeCsatTags,
  csatComment,
  onChangeCsatComment,
  onSubmitCsat,
  historyOpen,
  onCloseHistory,
  conversations,
  activeConvId,
  onNewConversation,
  onSelectConversation,
  buyers,
  selectedBuyerExt,
  onSwitchBuyer,
  activeCitation,
  onCloseCitation,
  downModalMsgId,
  onCloseDownModal,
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

  const csatTagOptions = useMemo(
    () => [
      t('visitor.csatTag1'),
      t('visitor.csatTag2'),
      t('visitor.csatTag3'),
      t('visitor.csatTag4'),
      t('visitor.csatTag5'),
    ],
    [t],
  )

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
            <div className="mt-3 flex max-w-full flex-wrap items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5">
              {orderTabs.map((tabItem) => (
                <button
                  key={tabItem.id}
                  type="button"
                  onClick={() => void onSelectOrderTab(tabItem.id)}
                  className={cn(
                    'cursor-pointer rounded-md px-2 py-1 text-[12px] font-medium transition-colors',
                    orderTab === tabItem.id
                      ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                      : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                  )}
                >
                  {tabItem.label}
                </button>
              ))}
            </div>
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
                      onClick={() => onChangeCsatScore(star)}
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
                <div className="mt-4 flex flex-wrap justify-center gap-2">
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
                            ? 'border-[var(--primary)]/30 bg-[var(--primary)]/10 font-medium text-[var(--primary)]'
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
                  onClick={() => void onSubmitCsat()}
                  className="mt-4 w-full cursor-pointer rounded-xl bg-[var(--primary)] py-2.5 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
                >
                  {t('visitor.rateSubmit')}
                </button>
              </>
            )}
          </div>
        </div>
      )}

      {/* Drawer / Sheet: Conversation History (Mobile & Embed Mode) */}
      {historyOpen && (
        <div
          className="vera-backdrop absolute inset-0 z-30 flex justify-start"
          onClick={onCloseHistory}
        >
          <div
            className="vera-drawer-left flex h-full w-[min(280px,84%)] flex-col border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex h-[52px] items-center justify-between border-b border-[var(--sidebar-border)] px-4">
              <span className="text-[13.5px] font-semibold text-[var(--foreground)]">
                {t('visitor.historyTitle')}
              </span>
              <button
                type="button"
                onClick={onCloseHistory}
                className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                aria-label={t('visitor.closeMenuAria')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="p-2.5">
              <button
                type="button"
                onClick={() => void onNewConversation()}
                className="flex h-8.5 w-full cursor-pointer items-center justify-center gap-2 rounded-lg bg-[var(--primary)] px-3 text-[13px] font-medium text-[var(--primary-foreground)] shadow-2xs transition-[filter] hover:brightness-105"
              >
                <MessageSquarePlus className="h-3.5 w-3.5" />
                {t('visitor.newChat')}
              </button>
            </div>

            <div className="flex-1 space-y-0.5 overflow-y-auto px-2.5 pb-4">
              {conversations.map((c) => {
                const isActive = activeConvId === c.id
                return (
                  <button
                    key={c.id}
                    type="button"
                    onClick={() => {
                      onCloseHistory()
                      if (token) void onSelectConversation(c.id)
                    }}
                    className={cn(
                      'flex h-9 w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 text-left text-[13px] transition-colors',
                      isActive
                        ? 'bg-[var(--sidebar-row-selected)] font-medium text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/70'
                        : 'text-[var(--sidebar-muted-foreground)] hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]',
                    )}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      {isActive && <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--primary)]" />}
                      <span className="truncate">{t('visitor.historySession', { id: c.id.slice(0, 8) })}</span>
                    </span>
                    <span className="shrink-0 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                      {formatTime(c.updated_at)}
                    </span>
                  </button>
                )
              })}
            </div>

            {!embedMode && (
              <div className="space-y-2.5 border-t border-[var(--sidebar-border)] p-3">
                {buyers.length > 0 && (
                  <div>
                    <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                      {t('visitor.demoBuyer')}
                    </label>
                    <select
                      aria-label={t('visitor.demoBuyerAria')}
                      value={selectedBuyerExt}
                      onChange={(e) => {
                        const found = buyers.find((b) => b.external_id === e.target.value)
                        if (found) {
                          onCloseHistory()
                          void onSwitchBuyer(found.external_id, found.display_name)
                        }
                      }}
                      className="h-8 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-2.5 text-[12.5px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                    >
                      {buyers.map((b) => (
                        <option key={b.external_id} value={b.external_id}>
                          {b.display_name}
                        </option>
                      ))}
                    </select>
                  </div>
                )}
                <a
                  href={getDeskPortalUrl(locale, workspaceSlug)}
                  className="flex h-8 w-full items-center justify-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[12.5px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                >
                  <Headphones className="h-3.5 w-3.5" />
                  {t('nav.switchToDesk')}
                </a>
              </div>
            )}
          </div>
        </div>
      )}

      {/* Modal: Policy Citation Excerpt */}
      {activeCitation && (
        <div
          className="vera-backdrop absolute inset-0 z-30 flex items-end justify-center p-0"
          onClick={onCloseCitation}
        >
          <div
            className="vera-glass-dialog flex max-h-[82%] w-full flex-col overflow-hidden rounded-t-2xl border-t border-[var(--border)] p-4 shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h3 className="text-[15px] font-semibold text-[var(--foreground)]">
                  {activeCitation.title}
                </h3>
                <div className="mt-0.5 text-[12px] text-[var(--muted-foreground)] tabular-nums">
                  {t('visitor.citationRelevance', { score: activeCitation.score.toFixed(2) })}
                </div>
              </div>
              <button
                type="button"
                onClick={onCloseCitation}
                className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                aria-label={t('common.close')}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-3 min-h-0 flex-1 overflow-y-auto rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3.5 text-[12.5px]">
              <MarkdownBody content={activeCitation.excerpt || t('visitor.citationNoExcerpt')} />
            </div>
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
            <div className="mt-3 flex flex-wrap gap-2">
              {downReasonOptions.map((reason) => (
                <button
                  key={reason}
                  type="button"
                  onClick={() => onChangeDownReason(reason)}
                  className={cn(
                    'cursor-pointer rounded-lg border px-2.5 py-1 text-[12.5px] transition-colors',
                    downReason === reason
                      ? 'border-[var(--error)]/30 bg-[var(--error-surface)] font-medium text-[var(--error-foreground)]'
                      : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                  )}
                >
                  {reason}
                </button>
              ))}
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
