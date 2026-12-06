import { useMemo, useState } from 'react'
import { ArrowRight, CheckCircle2, MessageCircle, Minus, Plus, ShieldCheck, ShoppingBag, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { storefrontApi } from '@/lib/storefrontApi'
import type { StorefrontCatalogItem, StorefrontCustomer, StorefrontOrder } from '@/lib/storefrontTypes'
import { cn } from '@/components/ui'
import { type ShowcaseScenarioInput, ShowcaseTourStrip } from '@/components/storefront/ShowcaseTourStrip'

interface StorefrontShopViewProps {
  workspaceSlug?: string
  items: StorefrontCatalogItem[]
  loading: boolean
  isAuthenticatedCustomer: boolean
  visitorToken: string
  customer?: StorefrontCustomer
  defaultRecipient: string
  launchingShowcase?: boolean
  onRequireAuth: () => void
  onAskPreSales: (item?: StorefrontCatalogItem) => void
  onRunShowcaseScenario?: (scenario: ShowcaseScenarioInput) => Promise<void> | void
  onAskProductQuestion?: (item: StorefrontCatalogItem, prompt: string) => void
  onTrackProductView?: (item: StorefrontCatalogItem) => void
  onOpenPolicies?: () => void
  onOrderCreated: (ord: StorefrontOrder) => Promise<void>
  onGoToOrders: () => void
  onConsultCreatedOrder: (ord: StorefrontOrder) => void
  onOpenWeComKF: (contextText?: string) => void
}

export function StorefrontShopView({
  workspaceSlug = 'default',
  items,
  loading,
  isAuthenticatedCustomer,
  visitorToken,
  customer,
  defaultRecipient,
  launchingShowcase = false,
  onRequireAuth,
  onAskPreSales,
  onRunShowcaseScenario,
  onAskProductQuestion,
  onTrackProductView,
  onOpenPolicies,
  onOrderCreated,
  onGoToOrders,
  onConsultCreatedOrder,
  onOpenWeComKF,
}: StorefrontShopViewProps) {
  const { t } = useI18n()
  const [category, setCategory] = useState('all')
  const [selectedProduct, setSelectedProduct] = useState<StorefrontCatalogItem | null>(null)
  const [quantity, setQuantity] = useState(1)
  const [recipientName, setRecipientName] = useState('')
  const [shippingAddress, setShippingAddress] = useState('')
  const [orderNote, setOrderNote] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [checkoutError, setCheckoutError] = useState<string | null>(null)
  const [createdOrder, setCreatedOrder] = useState<StorefrontOrder | null>(null)

  const categories = useMemo(
    () => [
      { id: 'all', label: t('storefront.catAll') },
      { id: 'audio', label: t('storefront.catAudio') },
      { id: 'desk', label: t('storefront.catDesk') },
      { id: 'living', label: t('storefront.catLiving') },
    ],
    [t],
  )

  const filteredItems = useMemo(() => {
    if (category === 'all') return items
    return items.filter((it) => it.category === category)
  }, [category, items])

  const openProductModal = (prod: StorefrontCatalogItem) => {
    onTrackProductView?.(prod)
    setSelectedProduct(prod)
    setQuantity(1)
    setRecipientName(customer?.display_name || defaultRecipient || '')
    setShippingAddress(customer?.default_address || t('storefront.defaultSampleAddress'))
    setOrderNote('')
    setCheckoutError(null)
    setCreatedOrder(null)
  }

  const handleCheckout = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!selectedProduct || submitting) return
    if (!isAuthenticatedCustomer) {
      onRequireAuth()
      return
    }
    setCheckoutError(null)
    setSubmitting(true)
    try {
      const ord = await storefrontApi.checkout(visitorToken, {
        sku: selectedProduct.sku,
        quantity,
        recipient_name: recipientName.trim() || customer?.display_name || defaultRecipient,
        shipping_address: shippingAddress.trim(),
        note: orderNote.trim(),
      })
      setCreatedOrder(ord)
      await onOrderCreated(ord)
    } catch (err: unknown) {
      setCheckoutError(err instanceof Error ? err.message : t('storefront.checkoutFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="w-full pb-28">
      {/* Editorial Open-Canvas Storefront Header */}
      <section className="w-full border-b border-[var(--border)] bg-[var(--card)]/40 px-4 py-10 sm:px-8 sm:py-14">
        <div className="mx-auto flex max-w-6xl flex-col gap-6 sm:flex-row sm:items-end sm:justify-between">
          <div className="max-w-2xl">
            <h1 className="text-[clamp(1.85rem,3.6vw,2.75rem)] leading-[1.1] font-semibold tracking-[-0.03em] text-[var(--foreground)]">
              {t('storefront.heroTitle')}
            </h1>
            <p className="mt-3 max-w-[54ch] text-[15px] leading-relaxed text-[var(--muted-foreground)]">
              {t('storefront.heroSubtitle')}
            </p>
            <div className="mt-4 flex flex-wrap items-center gap-x-3 gap-y-1.5 text-[13px] text-[var(--muted-foreground)]">
              <span className="inline-flex items-center gap-1.5">
                <ShieldCheck className="h-4 w-4 shrink-0 text-[var(--success)]" />
                <span>{t('storefront.assuranceStrip')}</span>
              </span>
              {onOpenPolicies && (
                <button
                  type="button"
                  onClick={onOpenPolicies}
                  className="inline-flex cursor-pointer items-center gap-1 font-medium text-[var(--primary)] transition-opacity hover:opacity-80"
                >
                  <span>{t('storefront.viewPoliciesLink')}</span>
                  <ArrowRight className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
          </div>
          <button
            type="button"
            onClick={() => onAskPreSales()}
            className="inline-flex h-10 shrink-0 cursor-pointer items-center justify-center gap-2 rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
          >
            <ShoppingBag className="h-4 w-4" />
            <span>{t('storefront.heroPrimaryCta')}</span>
          </button>
        </div>
      </section>

      {onRunShowcaseScenario && (
        <ShowcaseTourStrip
          workspaceSlug={workspaceSlug}
          launching={launchingShowcase}
          onRunScenario={onRunShowcaseScenario}
        />
      )}

      {/* Filter Bar + Catalog Grid */}
      <section className="mx-auto max-w-6xl px-4 py-8 sm:px-8 sm:py-10">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div
            role="tablist"
            aria-label={t('storefront.catFilterAria')}
            className="inline-flex flex-wrap items-center rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5"
          >
            {categories.map((cat) => (
              <button
                key={cat.id}
                type="button"
                role="tab"
                aria-selected={category === cat.id}
                onClick={() => setCategory(cat.id)}
                className={cn(
                  'h-8 cursor-pointer rounded-md px-3 text-[13px] font-medium transition-colors',
                  category === cat.id
                    ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/60'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {cat.label}
              </button>
            ))}
          </div>
          <span className="text-[13.5px] text-[var(--muted-foreground)] tabular-nums">
            {loading
              ? t('storefront.loadingCatalog')
              : t('storefront.catalogCountLabel', { count: filteredItems.length })}
          </span>
        </div>

        <div className="mt-6 grid grid-cols-1 gap-6 sm:grid-cols-2 lg:grid-cols-3">
          {filteredItems.map((prod) => {
            const inStock = prod.available > 0
            return (
              <article
                key={prod.sku}
                className="group flex flex-col justify-between overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--card)] transition-colors hover:border-[var(--input)]"
              >
                <div>
                  <button
                    type="button"
                    onClick={() => openProductModal(prod)}
                    className="block aspect-[4/3] w-full cursor-pointer overflow-hidden bg-[var(--accent)] focus:outline-none"
                  >
                    {prod.image_url ? (
                      <img
                        src={prod.image_url}
                        alt={prod.item_name}
                        className="h-full w-full object-cover transition-transform duration-200 ease-out group-hover:scale-[1.02]"
                      />
                    ) : (
                      <div className="flex h-full w-full items-center justify-center text-[13px] text-[var(--muted-foreground)]">
                        {prod.sku}
                      </div>
                    )}
                  </button>

                  <div className="p-5 pb-0">
                    <div className="flex items-center justify-between gap-2 text-[13px] text-[var(--muted-foreground)] tabular-nums">
                      <span>{prod.warehouse}</span>
                      <span>
                        {inStock
                          ? t('storefront.stockAvailable', { count: prod.available })
                          : t('storefront.stockEmpty')}
                      </span>
                    </div>

                    <h2 className="mt-2 text-[17px] font-semibold tracking-[-0.015em] text-[var(--foreground)]">
                      <button
                        type="button"
                        onClick={() => openProductModal(prod)}
                        className="cursor-pointer text-left hover:text-[var(--primary)]"
                      >
                        {prod.item_name}
                      </button>
                    </h2>

                    <p className="mt-1.5 line-clamp-2 text-[14px] leading-relaxed text-[var(--muted-foreground)]">
                      {prod.subtitle || prod.description}
                    </p>
                  </div>
                </div>

                <div className="m-5 mt-5 flex items-center justify-between gap-2 border-t border-[var(--border)] pt-4">
                  <span className="text-[18px] font-semibold text-[var(--foreground)] tabular-nums">
                    ¥{prod.price_cny.toLocaleString()}
                  </span>
                  <div className="flex items-center gap-2">
                    <button
                      type="button"
                      onClick={() => onAskPreSales(prod)}
                      className="inline-flex h-8.5 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                    >
                      {t('storefront.askPreSalesBtn')}
                    </button>
                    <button
                      type="button"
                      disabled={!inStock}
                      onClick={() => openProductModal(prod)}
                      className="inline-flex h-8.5 cursor-pointer items-center gap-1 rounded-lg bg-[var(--primary)] px-3 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter,opacity] hover:brightness-105 disabled:cursor-not-allowed disabled:opacity-45"
                    >
                      <span>{inStock ? t('storefront.buyNowBtn') : t('storefront.stockEmpty')}</span>
                    </button>
                  </div>
                </div>
              </article>
            )
          })}
        </div>
      </section>

      {/* Product Detail + Simulated Checkout Modal */}
      {selectedProduct && (
        <div
          className="vera-backdrop fixed inset-0 z-50 flex items-end justify-center p-0 sm:items-center sm:p-4"
          onClick={() => setSelectedProduct(null)}
        >
          <div
            className="vera-glass-dialog max-h-[90vh] w-full max-w-2xl overflow-y-auto rounded-t-2xl p-6 sm:rounded-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-3">
              <div>
                <h2 className="text-[19px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                  {selectedProduct.item_name}
                </h2>
                <p className="mt-1 text-[13.5px] text-[var(--muted-foreground)] tabular-nums">
                  {selectedProduct.sku} · {selectedProduct.warehouse} ·{' '}
                  {t('storefront.stockAvailable', { count: selectedProduct.available })}
                </p>
              </div>
              <button
                type="button"
                onClick={() => setSelectedProduct(null)}
                aria-label={t('common.close')}
                className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {createdOrder ? (
              <div className="mt-5 space-y-4 border-t border-[var(--border)] pt-5">
                <div className="flex items-start gap-3">
                  <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-[var(--success)]" />
                  <div>
                    <h3 className="text-[16px] font-semibold text-[var(--foreground)]">
                      {t('storefront.checkoutSuccessTitle')}
                    </h3>
                    <p className="mt-1 text-[14px] text-[var(--muted-foreground)]">
                      {t('storefront.checkoutSuccessDesc', {
                        orderId: createdOrder.order_id,
                        amount: createdOrder.amount_cny.toFixed(2),
                      })}
                    </p>
                  </div>
                </div>

                <div className="space-y-1.5 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-[13.5px]">
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--muted-foreground)]">{t('storefront.labelOrderId')}</span>
                    <span className="font-mono font-medium text-[var(--foreground)]">{createdOrder.order_id}</span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--muted-foreground)]">{t('storefront.labelStatus')}</span>
                    <span className="font-medium text-[var(--warning-foreground)]">
                      {t('storefront.statusPendingShipment')}
                    </span>
                  </div>
                  <div className="flex justify-between gap-2">
                    <span className="text-[var(--muted-foreground)]">{t('storefront.labelAddress')}</span>
                    <span className="text-right text-[var(--foreground)]">{createdOrder.shipping_address}</span>
                  </div>
                </div>

                <div className="flex flex-wrap items-center gap-2.5">
                  <button
                    type="button"
                    onClick={() => {
                      setSelectedProduct(null)
                      onGoToOrders()
                    }}
                    className="inline-flex h-10 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
                  >
                    <span>{t('storefront.goToOrdersBtn')}</span>
                    <ArrowRight className="h-4 w-4" />
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      const ord = createdOrder
                      setSelectedProduct(null)
                      onConsultCreatedOrder(ord)
                    }}
                    className="inline-flex h-10 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-4 text-[13.5px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                  >
                    {t('storefront.consultAddressBtn')}
                  </button>
                </div>
              </div>
            ) : (
              <div className="mt-5 grid gap-6 md:grid-cols-[1.05fr_1fr]">
                <div>
                  {selectedProduct.image_url && (
                    <div className="aspect-[4/3] overflow-hidden rounded-xl bg-[var(--accent)]">
                      <img
                        src={selectedProduct.image_url}
                        alt={selectedProduct.item_name}
                        className="h-full w-full object-cover"
                      />
                    </div>
                  )}
                  <p className="mt-4 text-[14px] leading-relaxed text-[var(--foreground)]">
                    {selectedProduct.description || selectedProduct.subtitle}
                  </p>
                  {selectedProduct.specs && selectedProduct.specs.length > 0 && (
                    <ul className="mt-3 space-y-1 text-[13.5px] text-[var(--muted-foreground)]">
                      {selectedProduct.specs.map((sp) => (
                        <li key={sp}>· {sp}</li>
                      ))}
                    </ul>
                  )}
                  {selectedProduct.warranty_policy && (
                    <div className="mt-4 flex items-start gap-2 text-[13px] text-[var(--muted-foreground)]">
                      <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-[var(--success)]" />
                      <span>{selectedProduct.warranty_policy}</span>
                    </div>
                  )}

                  {onAskProductQuestion && (
                    <div className="mt-4 border-t border-[var(--border)] pt-3.5">
                      <div className="flex items-center justify-between gap-2 text-[12px] font-medium text-[var(--muted-foreground)]">
                        <span>{t('storefront.productFaqTitle')}</span>
                        {onOpenPolicies && (
                          <button
                            type="button"
                            onClick={onOpenPolicies}
                            className="cursor-pointer font-medium text-[var(--primary)] hover:opacity-80"
                          >
                            {t('storefront.viewPoliciesLink')}
                          </button>
                        )}
                      </div>
                      <div className="mt-2 divide-y divide-[var(--border)] rounded-xl border border-[var(--border)] bg-[var(--background)]">
                        {[
                          {
                            label: t('storefront.productFaqQ1Label', { itemName: selectedProduct.item_name }),
                            prompt: t('storefront.productFaqQ1Prompt', {
                              itemName: selectedProduct.item_name,
                              sku: selectedProduct.sku,
                            }),
                          },
                          {
                            label: t('storefront.productFaqQ2Label'),
                            prompt: t('storefront.productFaqQ2Prompt', {
                              itemName: selectedProduct.item_name,
                              price: selectedProduct.price_cny,
                            }),
                          },
                          {
                            label: t('storefront.productFaqQ3Label'),
                            prompt: t('storefront.productFaqQ3Prompt', {
                              itemName: selectedProduct.item_name,
                            }),
                          },
                        ].map((faq) => (
                          <button
                            key={faq.label}
                            type="button"
                            onClick={() => {
                              const prod = selectedProduct
                              setSelectedProduct(null)
                              onAskProductQuestion(prod, faq.prompt)
                            }}
                            className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-[12.5px] text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                          >
                            <span className="min-w-0 truncate">{faq.label}</span>
                            <ArrowRight className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
                          </button>
                        ))}
                      </div>
                    </div>
                  )}
                </div>

                <form onSubmit={(e) => void handleCheckout(e)} className="space-y-4 border-t border-[var(--border)] pt-4 md:border-t-0 md:border-l md:pt-0 md:pl-6">
                  <div>
                    <div className="text-[13px] text-[var(--muted-foreground)]">{t('storefront.unitPriceLabel')}</div>
                    <div className="mt-0.5 text-[22px] font-semibold text-[var(--foreground)] tabular-nums">
                      ¥{(selectedProduct.price_cny * quantity).toLocaleString()}
                    </div>
                  </div>

                  <div>
                    <label className="block text-[13px] font-medium text-[var(--foreground)]">
                      {t('storefront.quantityLabel')}
                    </label>
                    <div className="mt-1.5 inline-flex items-center rounded-lg border border-[var(--input)] bg-[var(--card)]">
                      <button
                        type="button"
                        onClick={() => setQuantity((q) => Math.max(1, q - 1))}
                        className="inline-flex h-8 w-8 cursor-pointer items-center justify-center text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                        aria-label="-"
                      >
                        <Minus className="h-3.5 w-3.5" />
                      </button>
                      <span className="w-9 text-center text-[13.5px] font-medium tabular-nums">{quantity}</span>
                      <button
                        type="button"
                        onClick={() => setQuantity((q) => Math.min(5, Math.max(1, selectedProduct.available), q + 1))}
                        className="inline-flex h-8 w-8 cursor-pointer items-center justify-center text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                        aria-label="+"
                      >
                        <Plus className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  </div>

                  <div>
                    <label className="block text-[13px] font-medium text-[var(--foreground)]">
                      {t('storefront.recipientLabel')}
                    </label>
                    <input
                      type="text"
                      value={recipientName}
                      onChange={(e) => setRecipientName(e.target.value)}
                      placeholder={t('storefront.recipientPlaceholder')}
                      className="mt-1.5 h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                    />
                  </div>

                  <div>
                    <label className="block text-[13px] font-medium text-[var(--foreground)]">
                      {t('storefront.addressLabel')}
                    </label>
                    <input
                      type="text"
                      required
                      value={shippingAddress}
                      onChange={(e) => setShippingAddress(e.target.value)}
                      placeholder={t('storefront.fieldAddressPlaceholder')}
                      className="mt-1.5 h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                    />
                  </div>

                  <div>
                    <label className="block text-[13px] font-medium text-[var(--foreground)]">
                      {t('storefront.noteLabel')}
                    </label>
                    <input
                      type="text"
                      value={orderNote}
                      onChange={(e) => setOrderNote(e.target.value)}
                      placeholder={t('storefront.notePlaceholder')}
                      className="mt-1.5 h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                    />
                  </div>

                  <p className="text-[13px] text-[var(--muted-foreground)]">{t('storefront.simPayNotice')}</p>

                  {checkoutError && (
                    <p className="rounded-lg bg-[var(--error-surface)] px-3 py-2 text-[13px] text-[var(--error-foreground)]">
                      {checkoutError}
                    </p>
                  )}

                  {isAuthenticatedCustomer ? (
                    <button
                      type="submit"
                      disabled={submitting || selectedProduct.available <= 0}
                      className="inline-flex h-10 w-full cursor-pointer items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter,opacity] hover:brightness-105 disabled:opacity-50"
                    >
                      {submitting ? t('storefront.checkoutSubmitting') : t('storefront.confirmCheckoutBtn')}
                    </button>
                  ) : (
                    <button
                      type="button"
                      onClick={() => onRequireAuth()}
                      className="inline-flex h-10 w-full cursor-pointer items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
                    >
                      {t('storefront.loginToBuyBtn')}
                    </button>
                  )}

                  <button
                    type="button"
                    onClick={() => {
                      const prod = selectedProduct
                      onOpenWeComKF(`${prod.item_name} (${prod.sku})`)
                    }}
                    className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                  >
                    <MessageCircle className="h-3.5 w-3.5 text-[var(--success)]" />
                    {t('storefront.wecomConsultBtn')}
                  </button>
                </form>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}
