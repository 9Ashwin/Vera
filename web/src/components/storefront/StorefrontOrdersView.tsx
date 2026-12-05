import { useMemo, useState } from 'react'
import { CheckCircle2, ChevronDown, MessageCircle, Package, Truck, UserPlus } from 'lucide-react'
import { useI18n } from '@/i18n'
import { localizeOrderTabLabel } from '@/lib/commerceTypes'
import { storefrontApi } from '@/lib/storefrontApi'
import type { StorefrontOrder, StorefrontShippingDetail } from '@/lib/storefrontTypes'
import { cn, formatTime } from '@/components/ui'

interface StorefrontOrdersViewProps {
  isAuthenticatedCustomer: boolean
  visitorToken: string
  orders: StorefrontOrder[]
  loading: boolean
  activeTab: string
  onChangeTab: (tab: string) => void
  onRefreshOrders: () => Promise<void>
  onOpenAuth: () => void
  onGoToShop: () => void
  onConsultOrder: (ord: StorefrontOrder) => void
  onConsultOrderAction?: (ord: StorefrontOrder, prompt: string) => void
  onOpenWeComKF: (contextText?: string) => void
}

export function StorefrontOrdersView({
  isAuthenticatedCustomer,
  visitorToken,
  orders,
  loading,
  activeTab,
  onChangeTab,
  onRefreshOrders,
  onOpenAuth,
  onGoToShop,
  onConsultOrder,
  onConsultOrderAction,
  onOpenWeComKF,
}: StorefrontOrdersViewProps) {
  const { locale, t } = useI18n()
  const [advancingId, setAdvancingId] = useState<string | null>(null)
  const [expandedId, setExpandedId] = useState<string | null>(null)
  const [shippingMap, setShippingMap] = useState<Record<string, StorefrontShippingDetail>>({})
  const [actionError, setActionError] = useState<string | null>(null)

  const orderTabs = useMemo(
    () => [
      { id: 'all', label: t('storefront.orderTabAll') },
      { id: 'pending_shipment', label: t('storefront.orderTabPending') },
      { id: 'in_transit', label: t('storefront.orderTabTransit') },
      { id: 'delivered', label: t('storefront.orderTabDelivered') },
      { id: 'after_sales', label: t('storefront.orderTabAfterSales') },
      { id: 'invoiceable', label: localizeOrderTabLabel('invoiceable', '可开票', locale) },
    ],
    [locale, t],
  )

  const statusMeta = (status: string) => {
    switch (status) {
      case 'pending_shipment':
      case 'paid':
        return { label: t('storefront.statusPendingShipment'), dot: 'bg-[var(--warning)]', text: 'text-[var(--warning-foreground)]' }
      case 'in_transit':
        return { label: t('order.statusInTransit'), dot: 'bg-[var(--primary)]', text: 'text-[var(--primary)]' }
      case 'delivered':
        return { label: t('order.statusDelivered'), dot: 'bg-[var(--success)]', text: 'text-[var(--success-foreground)]' }
      case 'refunded':
        return { label: t('order.statusRefunded'), dot: 'bg-[var(--muted-foreground)]', text: 'text-[var(--muted-foreground)]' }
      case 'return_requested':
        return { label: t('order.statusReturnRequested'), dot: 'bg-[var(--warning)]', text: 'text-[var(--warning-foreground)]' }
      default:
        return { label: status, dot: 'bg-[var(--muted-foreground)]', text: 'text-[var(--muted-foreground)]' }
    }
  }

  const handleToggleShipping = async (orderId: string) => {
    if (expandedId === orderId) {
      setExpandedId(null)
      return
    }
    setExpandedId(orderId)
    if (!visitorToken) return
    try {
      const detail = await storefrontApi.getShipping(visitorToken, orderId)
      setShippingMap((prev) => ({ ...prev, [orderId]: detail }))
    } catch {
      // ignore fetch error on toggle
    }
  }

  const handleAdvance = async (orderId: string) => {
    if (!visitorToken || advancingId) return
    setActionError(null)
    setAdvancingId(orderId)
    try {
      await storefrontApi.advanceOrder(visitorToken, orderId)
      await onRefreshOrders()
      if (expandedId === orderId) {
        const detail = await storefrontApi.getShipping(visitorToken, orderId)
        setShippingMap((prev) => ({ ...prev, [orderId]: detail }))
      }
    } catch (err: unknown) {
      setActionError(err instanceof Error ? err.message : t('storefront.advanceFailed'))
    } finally {
      setAdvancingId(null)
    }
  }

  return (
    <div className="mx-auto max-w-5xl px-4 py-10 pb-28 sm:px-8">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--border)] pb-6">
        <div>
          <h1 className="text-[26px] font-semibold tracking-[-0.025em] text-[var(--foreground)]">
            {t('storefront.ordersPageTitle')}
          </h1>
          <p className="mt-1.5 text-[14px] text-[var(--muted-foreground)]">
            {t('storefront.ordersPageSubtitle')}
          </p>
        </div>
        {isAuthenticatedCustomer && (
          <button
            type="button"
            onClick={() => void onRefreshOrders()}
            className="inline-flex h-8.5 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
          >
            {t('storefront.refreshOrdersBtn')}
          </button>
        )}
      </div>

      {!isAuthenticatedCustomer ? (
        <div className="mt-8 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-8 text-center">
          <div className="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-[var(--accent)] text-[var(--foreground)]">
            <UserPlus className="h-5 w-5" />
          </div>
          <h2 className="mt-4 text-[18px] font-semibold text-[var(--foreground)]">
            {t('storefront.ordersGuestTitle')}
          </h2>
          <p className="mx-auto mt-2 max-w-md text-[14px] text-[var(--muted-foreground)]">
            {t('storefront.ordersGuestDesc')}
          </p>
          <div className="mt-5 flex flex-wrap items-center justify-center gap-2.5">
            <button
              type="button"
              onClick={onOpenAuth}
              className="inline-flex h-10 cursor-pointer items-center rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              {t('storefront.ordersGuestCta')}
            </button>
            <button
              type="button"
              onClick={onGoToShop}
              className="inline-flex h-10 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-4 text-[13.5px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
            >
              {t('storefront.browseCatalogBtn')}
            </button>
          </div>
        </div>
      ) : (
        <div className="mt-6">
          <div
            role="tablist"
            className="inline-flex flex-wrap items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5"
          >
            {orderTabs.map((tb) => (
              <button
                key={tb.id}
                type="button"
                role="tab"
                aria-selected={activeTab === tb.id}
                onClick={() => onChangeTab(tb.id)}
                className={cn(
                  'h-8 cursor-pointer rounded-md px-3 text-[13px] font-medium transition-colors',
                  activeTab === tb.id
                    ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/60'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {tb.label}
              </button>
            ))}
          </div>

          {actionError && (
            <p className="mt-4 rounded-lg bg-[var(--error-surface)] px-3.5 py-2.5 text-[13.5px] text-[var(--error-foreground)]">
              {actionError}
            </p>
          )}

          {loading && orders.length === 0 ? (
            <div className="mt-6 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-8 text-center text-[14px] text-[var(--muted-foreground)]">
              {t('storefront.loadingOrders')}
            </div>
          ) : orders.length === 0 ? (
            <div className="mt-6 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-8 text-center">
              <Package className="mx-auto h-7 w-7 text-[var(--muted-foreground)]" />
              <h2 className="mt-3 text-[16px] font-semibold text-[var(--foreground)]">
                {t('storefront.ordersEmptyTitle')}
              </h2>
              <p className="mt-1 text-[14px] text-[var(--muted-foreground)]">
                {t('storefront.ordersEmptyDesc')}
              </p>
              <button
                type="button"
                onClick={onGoToShop}
                className="mt-4 inline-flex h-9 cursor-pointer items-center rounded-lg bg-[var(--primary)] px-4 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
              >
                {t('storefront.browseCatalogBtn')}
              </button>
            </div>
          ) : (
            <div className="mt-6 space-y-4">
              {orders.map((ord) => {
                const st = statusMeta(ord.status)
                const isPending = ord.status === 'pending_shipment' || ord.status === 'paid'
                const isTransit = ord.status === 'in_transit'
                const shippingDetail = shippingMap[ord.order_id]
                const isExpanded = expandedId === ord.order_id

                return (
                  <article
                    key={ord.order_id}
                    className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--border)] pb-3">
                      <div className="flex flex-wrap items-center gap-3 text-[13.5px]">
                        <span className="font-mono font-medium text-[var(--foreground)]">{ord.order_id}</span>
                        <span className={cn('inline-flex items-center gap-1.5 font-medium', st.text)}>
                          <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                          {st.label}
                        </span>
                      </div>
                      <span className="text-[17px] font-semibold text-[var(--foreground)] tabular-nums">
                        ¥{Number(ord.amount_cny ?? 0).toFixed(2)}
                      </span>
                    </div>

                    <div className="mt-4 flex flex-col justify-between gap-4 sm:flex-row sm:items-start">
                      <div className="space-y-1.5">
                        <h3 className="text-[16px] font-semibold text-[var(--foreground)]">{ord.item_name}</h3>
                        <p className="text-[13.5px] text-[var(--muted-foreground)]">
                          {ord.carrier || t('storefront.defaultCarrier')}
                          {ord.tracking_no ? ` · ${ord.tracking_no}` : ''}
                        </p>
                        {ord.shipping_address && (
                          <p className="text-[13.5px] text-[var(--muted-foreground)]">
                            {t('storefront.labelAddress')}：{ord.shipping_address}
                          </p>
                        )}
                        {ord.shipping_note && (
                          <p className="text-[13.5px] text-[var(--foreground)]/85">{ord.shipping_note}</p>
                        )}
                        {ord.refund_id && (
                          <p className="text-[13px] text-[var(--muted-foreground)] tabular-nums">
                            {t('storefront.refundRefLabel', { id: ord.refund_id })}
                          </p>
                        )}
                      </div>

                      <div className="flex shrink-0 flex-wrap items-center gap-2">
                        {isPending && (
                          <button
                            type="button"
                            disabled={advancingId === ord.order_id}
                            onClick={() => void handleAdvance(ord.order_id)}
                            className="inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
                          >
                            <Truck className="h-3.5 w-3.5 text-[var(--primary)]" />
                            <span>{t('storefront.simulateShipBtn')}</span>
                          </button>
                        )}
                        {isTransit && (
                          <button
                            type="button"
                            disabled={advancingId === ord.order_id}
                            onClick={() => void handleAdvance(ord.order_id)}
                            className="inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
                          >
                            <CheckCircle2 className="h-3.5 w-3.5 text-[var(--success)]" />
                            <span>{t('storefront.simulateDeliverBtn')}</span>
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => void handleToggleShipping(ord.order_id)}
                          className="inline-flex h-8.5 cursor-pointer items-center gap-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                        >
                          <span>{t('storefront.shippingTimelineBtn')}</span>
                          <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', isExpanded && 'rotate-180')} />
                        </button>
                        <button
                          type="button"
                          onClick={() => onConsultOrder(ord)}
                          className="inline-flex h-8.5 cursor-pointer items-center rounded-lg bg-[var(--primary)] px-3 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
                        >
                          {t('storefront.afterSalesWidgetBtn')}
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            onOpenWeComKF(
                              t('storefront.wecomOrderContext', {
                                orderId: ord.order_id,
                                itemName: ord.item_name,
                                status: st.label,
                              }),
                            )
                          }
                          className="inline-flex h-8.5 cursor-pointer items-center gap-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                        >
                          <MessageCircle className="h-3.5 w-3.5 text-[var(--success)]" />
                          <span>{t('storefront.wecomBtn')}</span>
                        </button>
                      </div>
                    </div>

                    {(() => {
                      const quickActions = isPending
                        ? [
                            {
                              label: t('storefront.actionChangeAddressLabel'),
                              prompt: t('storefront.actionChangeAddressPrompt', {
                                orderId: ord.order_id,
                                itemName: ord.item_name,
                              }),
                            },
                            {
                              label: t('storefront.actionExpediteShipLabel'),
                              prompt: t('storefront.actionExpediteShipPrompt', {
                                orderId: ord.order_id,
                                itemName: ord.item_name,
                              }),
                            },
                            {
                              label: t('storefront.actionCancelOrderLabel'),
                              prompt: t('storefront.actionCancelOrderPrompt', {
                                orderId: ord.order_id,
                                itemName: ord.item_name,
                              }),
                            },
                          ]
                        : isTransit
                          ? [
                              {
                                label: t('storefront.actionTrackDeliveryLabel'),
                                prompt: t('storefront.actionTrackDeliveryPrompt', {
                                  orderId: ord.order_id,
                                  itemName: ord.item_name,
                                }),
                              },
                              {
                                label: t('storefront.actionRejectParcelLabel'),
                                prompt: t('storefront.actionRejectParcelPrompt', {
                                  orderId: ord.order_id,
                                  itemName: ord.item_name,
                                }),
                              },
                            ]
                          : ord.status === 'delivered'
                            ? [
                                {
                                  label: t('storefront.actionRequestReturnLabel'),
                                  prompt: t('storefront.actionRequestReturnPrompt', {
                                    orderId: ord.order_id,
                                    itemName: ord.item_name,
                                  }),
                                },
                                {
                                  label: t('storefront.actionDamageClaimLabel'),
                                  prompt: t('storefront.actionDamageClaimPrompt', {
                                    orderId: ord.order_id,
                                    itemName: ord.item_name,
                                  }),
                                },
                                {
                                  label: t('storefront.actionRequestInvoiceLabel'),
                                  prompt: t('storefront.actionRequestInvoicePrompt', {
                                    orderId: ord.order_id,
                                    itemName: ord.item_name,
                                  }),
                                },
                              ]
                            : [
                                {
                                  label: t('storefront.actionAfterSalesProgressLabel'),
                                  prompt: t('storefront.actionAfterSalesProgressPrompt', {
                                    orderId: ord.order_id,
                                    itemName: ord.item_name,
                                  }),
                                },
                              ]

                      return (
                        <div className="mt-4 flex flex-wrap items-center gap-1.5 border-t border-[var(--border)] pt-3">
                          <span className="mr-1 text-[12px] text-[var(--muted-foreground)]">
                            {t('storefront.quickServiceLabel')}:
                          </span>
                          {quickActions.map((act) => (
                            <button
                              key={act.label}
                              type="button"
                              onClick={() =>
                                onConsultOrderAction
                                  ? onConsultOrderAction(ord, act.prompt)
                                  : onConsultOrder(ord)
                              }
                              className="inline-flex h-7 cursor-pointer items-center rounded-md border border-[var(--border)] bg-[var(--background)] px-2.5 text-[12px] font-medium text-[var(--foreground)] transition-colors hover:border-[var(--input)] hover:bg-[var(--accent)]"
                            >
                              {act.label}
                            </button>
                          ))}
                        </div>
                      )
                    })()}

                    {isExpanded && (
                      <div className="mt-4 border-t border-[var(--border)] pt-3.5">
                        {shippingDetail?.events && shippingDetail.events.length > 0 ? (
                          <div className="space-y-2.5 text-[13px]">
                            {shippingDetail.events.map((ev) => (
                              <div key={ev.id} className="flex flex-wrap items-baseline justify-between gap-2">
                                <span className="text-[var(--foreground)]">
                                  <span className="font-medium">{ev.location || shippingDetail.carrier}</span>
                                  {' · '}
                                  {ev.detail}
                                </span>
                                <span className="text-[12.5px] text-[var(--muted-foreground)] tabular-nums">
                                  {formatTime(ev.occurred_at)}
                                </span>
                              </div>
                            ))}
                          </div>
                        ) : (
                          <p className="text-[13px] text-[var(--muted-foreground)]">
                            {ord.shipping_note || t('storefront.shippingNoEvents')}
                          </p>
                        )}
                      </div>
                    )}
                  </article>
                )
              })}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
