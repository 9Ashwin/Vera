import { useCallback, useEffect, useRef, useState } from 'react'
import { visitorApi } from '@/lib/api'
import {
  clearStoredSession,
  loadStoredGuestId,
  loadStoredSession,
  saveStoredGuestId,
  saveStoredSession,
  storefrontApi,
} from '@/lib/storefrontApi'
import type {
  StorefrontAuthResponse,
  StorefrontCatalogItem,
  StorefrontCustomer,
  StorefrontOrder,
} from '@/lib/storefrontTypes'
import { useI18n } from '@/i18n'
import { useEmbedBridge } from '@/hooks/useEmbedBridge'
import { useStorefront } from '@/hooks/useStorefront'
import { useVisitorConversation } from '@/hooks/useVisitorConversation'
import { buildLifecycleStarterPrompts } from '@/lib/visitorPrompts'
import type { ServiceHoursHint } from '@/lib/commerceTypes'
import type { Conversation, DemoBuyer, OrderCard, PublicWidgetConfig } from '@/lib/types'
import { StorefrontAuthModal } from '@/components/storefront/StorefrontAuthModal'
import { StorefrontOrdersView } from '@/components/storefront/StorefrontOrdersView'
import { StorefrontPolicyModal } from '@/components/storefront/StorefrontPolicyModal'
import { type ShowcaseScenarioInput } from '@/components/storefront/ShowcaseTourStrip'
import { StorefrontShopView } from '@/components/storefront/StorefrontShopView'
import { WeComKFModal } from '@/components/storefront/WeComKFModal'
import { VisitorComposer } from '@/components/visitor/VisitorComposer'
import { VisitorMessageFeed } from '@/components/visitor/VisitorMessageFeed'
import { VisitorModals } from '@/components/visitor/VisitorModals'
import { VisitorStageHeader } from '@/components/visitor/VisitorStageHeader'
import { type StorefrontViewMode, VisitorStorefrontShell } from '@/components/visitor/VisitorStorefrontShell'

const VERA_PRIMARY_HEX = '#4355E8'

export function VisitorChatPage({ embedMode = false }: { embedMode?: boolean }) {
  const { locale, setLocale, t } = useI18n()

  const [buyers, setBuyers] = useState<DemoBuyer[]>([])
  const [selectedBuyerExt, setSelectedBuyerExt] = useState('')
  const [widgetCfg, setWidgetCfg] = useState<PublicWidgetConfig | null>(null)
  const [viewMode, setViewMode] = useState<StorefrontViewMode>('shop')
  const [widgetOpen, setWidgetOpen] = useState(false)
  const [authModalOpen, setAuthModalOpen] = useState(false)
  const [policyModalOpen, setPolicyModalOpen] = useState(false)
  const [launchingShowcase, setLaunchingShowcase] = useState(false)
  const [wecomModal, setWecomModal] = useState<{ open: boolean; contextText?: string }>({ open: false })

  const [historyOpen, setHistoryOpen] = useState(false)
  const [orderPickerOpen, setOrderPickerOpen] = useState(false)
  const [orderTab, setOrderTab] = useState('all')
  const [orderList, setOrderList] = useState<OrderCard[]>([])
  const [serverOrderTabs, setServerOrderTabs] = useState<Array<{ id: string; label: string }> | null>(null)
  const [serviceHours, setServiceHours] = useState<ServiceHoursHint | null>(null)

  const sf = useStorefront()

  const [workspaceSlug, setWorkspaceSlug] = useState(() =>
    typeof window !== 'undefined'
      ? new URLSearchParams(window.location.search).get('workspace') || 'default'
      : 'default',
  )

  useEffect(() => {
    if (workspaceSlug === 'global-flagship') {
      setLocale('en')
    }
  }, [workspaceSlug, setLocale])

  const tokenRef = useRef('')
  const sendBridgeRef = useRef<
    (textOverride?: string, cardOverride?: OrderCard, convOverride?: Conversation) => Promise<void>
  >(async () => {})
  const handoffBridgeRef = useRef<() => Promise<void>>(async () => {})

  const { postToHost } = useEmbedBridge(
    '',
    {
      onSendProductCard: (card) => {
        void sendBridgeRef.current(
          t('visitor.productCardPrompt', {
            itemName: card.item_name,
            orderId: card.order_id,
            amount: card.amount_cny,
          }),
          card,
        )
      },
      onRequestHuman: () => {
        void handoffBridgeRef.current()
      },
      onOpenWithQuery: (q) => {
        void sendBridgeRef.current(q)
      },
      onSetLocale: (loc) => {
        setLocale(loc.toLowerCase().startsWith('en') ? 'en' : 'zh')
      },
      onTrackEvent: (evt) => {
        if (tokenRef.current) {
          void visitorApi.trackActivity(tokenRef.current, evt).catch(() => {})
        }
      },
    },
    { enabled: embedMode, bootstrapEvent: 'ready' },
  )

  const sfModeRef = useRef(sf.sessionMode)
  const orderTabRef = useRef(sf.orderViewTab)
  useEffect(() => {
    sfModeRef.current = sf.sessionMode
    orderTabRef.current = sf.orderViewTab
  }, [sf.orderViewTab, sf.sessionMode])

  const conv = useVisitorConversation({
    embedMode,
    postToHost,
    t,
    onSyncOrders: async (tok) => {
      if (sfModeRef.current !== 'guest') {
        await sf.refreshCustomerOrders(tok, orderTabRef.current)
      }
    },
  })

  useEffect(() => {
    tokenRef.current = conv.token
    sendBridgeRef.current = conv.handleSend
    handoffBridgeRef.current = conv.handleDirectHandoff
  }, [conv.handleDirectHandoff, conv.handleSend, conv.token])

  const authenticateAsGuest = useCallback(
    async (slug: string) => {
      sf.setSessionMode('guest')
      sf.setCustomer(undefined)
      sf.setCustomerOrders([])
      setSelectedBuyerExt('')
      const res = await storefrontApi.authGuest(loadStoredGuestId(), slug)
      if (res.visitor.external_id) saveStoredGuestId(res.visitor.external_id)
      await conv.applyVisitorSession(res.token, res.visitor, false)
    },
    [conv, sf],
  )

  const switchBuyer = useCallback(
    async (externalId: string, displayName: string) => {
      setSelectedBuyerExt(externalId)
      sf.setSessionMode('demo')
      sf.setCustomer(undefined)
      sf.setGeneratedCreds(null)
      const issued = await visitorApi.issueToken(externalId, displayName, workspaceSlug)
      if (!embedMode) {
        saveStoredSession(
          {
            mode: 'demo',
            token: issued.token,
            expires_at: issued.expires_at,
            workspace_slug: workspaceSlug,
            visitor: issued.visitor,
          },
          workspaceSlug,
        )
      }
      await conv.applyVisitorSession(issued.token, issued.visitor, !embedMode)
      return { token: issued.token, visitor: issued.visitor }
    },
    [conv, embedMode, sf, workspaceSlug],
  )

  useEffect(() => {
    let active = true
    ;(async () => {
      const [cfg, demoList] = await Promise.all([
        visitorApi.getWidgetConfig(workspaceSlug).catch(() => null),
        visitorApi.listDemoBuyers(workspaceSlug).catch(() => []),
      ])
      if (!active) return
      if (cfg) {
        setWidgetCfg(cfg)
        const maybeKF = (cfg as PublicWidgetConfig & { wecom_kf_url?: string }).wecom_kf_url
        if (maybeKF) sf.setWecomKfUrl(maybeKF)
      }
      setBuyers(demoList)

      if (embedMode) {
        const first = demoList[0]
        await switchBuyer(first?.external_id ?? 'buyer-vip-001', first?.display_name ?? t('visitor.defaultBuyerName'))
        return
      }

      void sf.refreshCatalog()
      const stored = loadStoredSession(workspaceSlug)
      if (stored && stored.mode === 'customer') {
        try {
          sf.setSessionMode('customer')
          sf.setCustomer(stored.customer)
          await conv.applyVisitorSession(stored.token, stored.visitor, true)
          return
        } catch {
          clearStoredSession(workspaceSlug)
        }
      } else if (stored && stored.mode === 'demo' && stored.visitor.external_id) {
        await switchBuyer(stored.visitor.external_id, stored.visitor.name || t('visitor.defaultBuyerName'))
        return
      }
      await authenticateAsGuest(workspaceSlug)
    })()
    return () => {
      active = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [workspaceSlug, embedMode])

  const openOrderPicker = async (tab = 'all') => {
    if (!conv.token) return
    if (!embedMode && sf.sessionMode === 'guest') {
      setAuthModalOpen(true)
      return
    }
    setOrderTab(tab)
    setOrderPickerOpen(true)
    try {
      const res = (await storefrontApi.listOrders(conv.token, tab)) as {
        orders?: OrderCard[]
        tabs?: Array<{ id: string; label: string }>
        service_hours?: ServiceHoursHint
      }
      setOrderList(res.orders ?? [])
      if (res.tabs?.length) setServerOrderTabs(res.tabs)
      if (res.service_hours) setServiceHours(res.service_hours)
    } catch {
      const res = (await visitorApi.listOrders(conv.token, tab)) as {
        orders?: OrderCard[]
        tabs?: Array<{ id: string; label: string }>
        service_hours?: ServiceHoursHint
      }
      setOrderList(res.orders ?? [])
      if (res.tabs?.length) setServerOrderTabs(res.tabs)
      if (res.service_hours) setServiceHours(res.service_hours)
    }
  }

  const launchWidgetMessage = async (prompt: string, card?: OrderCard) => {
    if (!conv.token) return
    setWidgetOpen(true)
    let targetConv = conv.activeConv
    if (!targetConv || targetConv.status === 'resolved') {
      targetConv = (await conv.handleNewConversation()) ?? null
    }
    if (targetConv) {
      void conv.handleSend(prompt, card, targetConv)
    }
  }

  const handleRunShowcaseScenario = useCallback(
    async (scenario: ShowcaseScenarioInput) => {
      if (launchingShowcase) return
      setLaunchingShowcase(true)
      try {
        setWidgetOpen(true)
        let activeTok = conv.token
        if (sf.sessionMode !== 'demo' || selectedBuyerExt !== scenario.buyerExternalId) {
          const matchedBuyer = buyers.find((b) => b.external_id === scenario.buyerExternalId)
          const issued = await switchBuyer(
            scenario.buyerExternalId,
            matchedBuyer?.display_name || scenario.buyerDisplayName,
          )
          activeTok = issued.token
        }
        if (!activeTok) return
        const created = await conv.handleNewConversation(activeTok)
        if (created) {
          await conv.handleSend(scenario.prompt, undefined, created, activeTok)
        }
      } finally {
        setLaunchingShowcase(false)
      }
    },
    [buyers, conv, launchingShowcase, selectedBuyerExt, sf.sessionMode, switchBuyer],
  )

  const handleAskPreSales = (prod?: StorefrontCatalogItem) => {
    if (prod) {
      void launchWidgetMessage(
        t('storefront.preSalesProductPrompt', {
          itemName: prod.item_name,
          sku: prod.sku,
          price: prod.price_cny,
        }),
      )
    } else {
      void launchWidgetMessage(t('storefront.preSalesGeneralPrompt'))
    }
  }

  const handleConsultOrder = (ord: StorefrontOrder) => {
    const prompt =
      ord.status === 'pending_shipment' || ord.status === 'paid'
        ? t('storefront.orderConsultPendingPrompt', { orderId: ord.order_id, itemName: ord.item_name })
        : t('storefront.orderConsultGeneralPrompt', { orderId: ord.order_id, itemName: ord.item_name })
    void launchWidgetMessage(prompt, ord)
  }

  const handleTrackProductView = (prod: StorefrontCatalogItem) => {
    if (!conv.token) return
    void visitorApi
      .trackActivity(conv.token, {
        event_type: 'product_view',
        title: prod.item_name,
        page_url: `${window.location.pathname}?sku=${encodeURIComponent(prod.sku)}`,
        metadata: {
          sku: prod.sku,
          price_cny: prod.price_cny,
          available: prod.available,
          warehouse: prod.warehouse,
        },
      })
      .catch(() => {})
  }

  const handleTrackOrderCreated = (ord: StorefrontOrder) => {
    if (!conv.token) return
    void visitorApi
      .trackActivity(conv.token, {
        event_type: 'order_created',
        title: `${ord.order_id} - ${ord.item_name}`,
        page_url: window.location.pathname,
        metadata: {
          order_id: ord.order_id,
          sku: ord.sku,
          amount_cny: ord.amount_cny,
          status: ord.status,
        },
      })
      .catch(() => {})
  }

  const handleAddressUpdated = (updated: StorefrontCustomer) => {
    sf.setCustomer(updated)
    const stored = loadStoredSession(workspaceSlug)
    if (stored && stored.mode === 'customer') {
      saveStoredSession({ ...stored, customer: updated, workspace_slug: workspaceSlug }, workspaceSlug)
    }
  }

  const handleCustomerAuthenticated = async (
    res: StorefrontAuthResponse,
    generatedCreds?: { handle: string; password: string },
  ) => {
    setSelectedBuyerExt('')
    sf.setSessionMode('customer')
    sf.setCustomer(res.customer)
    sf.setGeneratedCreds(generatedCreds ?? null)
    saveStoredSession(
      {
        mode: 'customer',
        token: res.token,
        expires_at: res.expires_at,
        workspace_slug: workspaceSlug,
        visitor: res.visitor,
        customer: res.customer,
      },
      workspaceSlug,
    )
    await conv.applyVisitorSession(res.token, res.visitor, true)
  }

  const handleLogout = async () => {
    clearStoredSession(workspaceSlug)
    sf.setGeneratedCreds(null)
    await authenticateAsGuest(workspaceSlug)
  }

  const hasCjk = (s?: string) => Boolean(s && /[\u4e00-\u9fff]/.test(s))
  const brandName =
    widgetCfg?.brand_name && (locale !== 'en' || !hasCjk(widgetCfg.brand_name))
      ? widgetCfg.brand_name
      : t('visitor.defaultBrandName')
  const brandAccent = widgetCfg?.primary_color || VERA_PRIMARY_HEX
  const visibleApprovals = conv.approvals.slice(-3)

  const starterPrompts = buildLifecycleStarterPrompts({
    locale,
    proactive: conv.proactive,
    orders: sf.customerOrders,
    widgetPrompts: widgetCfg?.quick_prompts?.filter((q) => (locale === 'en' ? !hasCjk(q) : true)),
    defaults: [t('visitor.quickPrompt1'), t('visitor.quickPrompt2'), t('visitor.quickPrompt3')],
  })

  const selectedBuyer = buyers.find((b) => b.external_id === selectedBuyerExt)
  const storeDisplayLabel =
    workspaceSlug === 'global-flagship' ? t('visitor.storeGlobal') : t('visitor.storeCn')
  const accountDisplayLabel =
    sf.sessionMode === 'guest'
      ? t('storefront.guestDisplayName')
      : sf.customer?.display_name || selectedBuyer?.display_name || conv.visitor?.name || t('visitor.defaultBuyerName')

  const isCompactStage = true

  const conversationStage = (
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-[var(--background)] text-[var(--foreground)]">
      <VisitorStageHeader
        embedMode={embedMode}
        floatingWidget={!embedMode}
        widgetCfg={widgetCfg}
        brandName={brandName}
        activeConv={conv.activeConv}
        liveOperatorName={conv.liveOperatorName}
        statusDotClass={conv.statusDotClass}
        statusText={conv.statusText}
        clearingContext={conv.clearingContext}
        queueStatus={conv.queueStatus}
        leavingMsg={conv.leavingMsg}
        csatSubmitted={conv.csatSubmitted}
        notice={conv.notice}
        onOpenHistory={() => setHistoryOpen(true)}
        onOpenOrderPicker={() => void openOrderPicker('all')}
        onDirectHandoff={conv.handleDirectHandoff}
        onClearContext={conv.handleClearContext}
        onOpenCsat={() => conv.setCsatOpen(true)}
        onLeaveOfflineMessage={conv.handleLeaveOfflineMessage}
        onNewConversation={async () => {
          await conv.handleNewConversation()
        }}
        onDismissNotice={() => conv.setNotice(null)}
        onCloseWidget={() => setWidgetOpen(false)}
      />

      <VisitorMessageFeed
        feedRef={conv.feedRef}
        embedMode={isCompactStage}
        visitor={conv.visitor}
        widgetCfg={widgetCfg}
        proactive={conv.proactive}
        starterPrompts={starterPrompts}
        messages={conv.messages}
        conversationResolved={conv.activeConv?.status === 'resolved'}
        sending={conv.stream.sending}
        decidingApprovalId={conv.decidingApprovalId}
        actedCardActions={conv.actedCardActions}
        streamingText={conv.stream.streamingText}
        streamingReasoning={conv.stream.streamingReasoning}
        liveSteps={conv.stream.liveSteps}
        liveCards={conv.stream.liveCards}
        visibleApprovals={visibleApprovals}
        feedbackMap={conv.feedbackMap}
        onSend={(txt, card) => conv.handleSend(txt, card)}
        onCardAction={(cardKey, act) => conv.markCardActed(cardKey, act.prompt || act.action_uri || 'acted')}
        onDirectHandoff={conv.handleDirectHandoff}
        onThumb={conv.handleThumb}
        onConfirmApproval={conv.handleConfirmApproval}
        onOpenLightbox={conv.setLightboxUrl}
      />

      <VisitorComposer
        embedMode={isCompactStage}
        input={conv.input}
        onChangeInput={conv.setInput}
        pendingImages={conv.pendingImages}
        onAddImages={conv.addPendingImages}
        onRemoveImage={conv.removePendingImage}
        onPreviewImage={conv.setLightboxUrl}
        sending={conv.stream.sending}
        onSend={() => conv.handleSend()}
        onStopGenerating={conv.handleStopGenerating}
        onOpenOrderPicker={() => void openOrderPicker('all')}
        onNotice={conv.setNotice}
        storeDisplayLabel={storeDisplayLabel}
        buyerDisplayLabel={accountDisplayLabel}
        statusDotClass={conv.statusDotClass}
        statusText={conv.statusText}
      />

      <VisitorModals
        token={conv.token}
        embedMode={isCompactStage}
        workspaceSlug={workspaceSlug}
        orderPickerOpen={orderPickerOpen}
        onCloseOrderPicker={() => setOrderPickerOpen(false)}
        orderTab={orderTab}
        serverOrderTabs={serverOrderTabs}
        orderList={orderList}
        serviceHours={serviceHours}
        onSelectOrderTab={openOrderPicker}
        onSendOrder={(txt, card) => conv.handleSend(txt, card)}
        csatOpen={conv.csatOpen}
        onCloseCsat={() => conv.setCsatOpen(false)}
        csatSubmitted={conv.csatSubmitted}
        csatSubmitting={conv.csatSubmitting}
        csatScore={conv.csatScore}
        onChangeCsatScore={conv.setCsatScore}
        csatTags={conv.csatTags}
        onChangeCsatTags={conv.setCsatTags}
        csatComment={conv.csatComment}
        onChangeCsatComment={conv.setCsatComment}
        onSubmitCsat={conv.handleSubmitCSAT}
        historyOpen={historyOpen}
        onCloseHistory={() => setHistoryOpen(false)}
        conversations={conv.conversations}
        activeConvId={conv.activeConv?.id}
        onNewConversation={async () => {
          await conv.handleNewConversation()
          setHistoryOpen(false)
        }}
        onSelectConversation={(convId) => conv.loadConversation(conv.token, convId)}
        buyers={buyers}
        selectedBuyerExt={selectedBuyerExt}
        onSwitchBuyer={async (ext, name) => {
          await switchBuyer(ext, name)
        }}
        downModalMsgId={conv.downModalMsgId}
        onCloseDownModal={() => conv.setDownModalMsgId(null)}
        downTags={conv.downTags}
        onChangeDownTags={conv.setDownTags}
        downReason={conv.downReason}
        onChangeDownReason={conv.setDownReason}
        onSubmitDownFeedback={conv.submitDownFeedback}
        lightboxUrl={conv.lightboxUrl}
        onCloseLightbox={() => conv.setLightboxUrl(null)}
      />
    </div>
  )

  if (embedMode) {
    return (
      <div className="flex h-dvh w-screen overflow-hidden bg-[var(--background)]">
        {conversationStage}
      </div>
    )
  }

  return (
    <>
      <VisitorStorefrontShell
        workspaceSlug={workspaceSlug}
        onChangeWorkspaceSlug={setWorkspaceSlug}
        storeDisplayLabel={storeDisplayLabel}
        brandName={brandName}
        brandAccent={brandAccent}
        viewMode={viewMode}
        onChangeViewMode={setViewMode}
        widgetOpen={widgetOpen}
        onSetWidgetOpen={setWidgetOpen}
        sessionMode={sf.sessionMode}
        customerDisplayName={accountDisplayLabel}
        customerHandle={sf.customer?.handle}
        orderCount={sf.customerOrders.length}
        generatedCreds={sf.generatedCreds}
        onDismissGeneratedCreds={() => sf.setGeneratedCreds(null)}
        onOpenAuth={() => setAuthModalOpen(true)}
        onLogout={handleLogout}
        onOpenPolicies={() => setPolicyModalOpen(true)}
        onOpenWeComKF={() => setWecomModal({ open: true })}
        shopView={
          <StorefrontShopView
            workspaceSlug={workspaceSlug}
            items={sf.catalog}
            loading={sf.loadingCatalog}
            isAuthenticatedCustomer={sf.sessionMode !== 'guest'}
            visitorToken={conv.token}
            customer={sf.customer}
            defaultRecipient={accountDisplayLabel}
            launchingShowcase={launchingShowcase}
            onRequireAuth={() => setAuthModalOpen(true)}
            onAskPreSales={handleAskPreSales}
            onRunShowcaseScenario={handleRunShowcaseScenario}
            onAskProductQuestion={(_prod, prompt) => {
              void launchWidgetMessage(prompt)
            }}
            onTrackProductView={handleTrackProductView}
            onOpenPolicies={() => setPolicyModalOpen(true)}
            onOrderCreated={async (ord) => {
              handleTrackOrderCreated(ord)
              await Promise.all([
                sf.refreshCatalog(),
                sf.refreshCustomerOrders(conv.token, sf.orderViewTab),
                conv.refreshProactive(conv.token),
              ])
            }}
            onGoToOrders={() => {
              setViewMode('orders')
              void sf.refreshCustomerOrders(conv.token, sf.orderViewTab)
            }}
            onConsultCreatedOrder={(ord) => handleConsultOrder(ord)}
            onOpenWeComKF={(ctx) => setWecomModal({ open: true, contextText: ctx })}
          />
        }
        ordersView={
          <StorefrontOrdersView
            isAuthenticatedCustomer={sf.sessionMode !== 'guest'}
            visitorToken={conv.token}
            orders={sf.customerOrders}
            loading={sf.loadingOrders}
            activeTab={sf.orderViewTab}
            onChangeTab={(nextTab) => {
              sf.setOrderViewTab(nextTab)
              void sf.refreshCustomerOrders(conv.token, nextTab)
            }}
            onRefreshOrders={() => sf.refreshCustomerOrders(conv.token, sf.orderViewTab)}
            onOpenAuth={() => setAuthModalOpen(true)}
            onGoToShop={() => setViewMode('shop')}
            onConsultOrder={handleConsultOrder}
            onConsultOrderAction={(ord, prompt) => {
              void launchWidgetMessage(prompt, ord)
            }}
            onOpenWeComKF={(ctx) => setWecomModal({ open: true, contextText: ctx })}
          />
        }
        conversationStage={conversationStage}
      />

      <StorefrontAuthModal
        open={authModalOpen}
        workspaceSlug={workspaceSlug}
        buyers={buyers}
        currentCustomer={sf.customer}
        visitorToken={conv.token}
        onClose={() => setAuthModalOpen(false)}
        onAuthenticated={handleCustomerAuthenticated}
        onAddressUpdated={handleAddressUpdated}
        onLogout={handleLogout}
        onSwitchDemoBuyer={async (ext, name) => {
          await switchBuyer(ext, name)
        }}
      />

      <StorefrontPolicyModal
        open={policyModalOpen}
        onClose={() => setPolicyModalOpen(false)}
        onAskPolicy={(prompt) => {
          void launchWidgetMessage(prompt)
        }}
      />

      <WeComKFModal
        open={wecomModal.open}
        wecomKfUrl={sf.wecomKfUrl}
        contextText={wecomModal.contextText}
        onClose={() => setWecomModal({ open: false })}
      />
    </>
  )
}
