import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { RefreshCw, ShieldAlert } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n } from '@/i18n'
import { RuntimeAdkTab } from '@/components/runtime/RuntimeAdkTab'
import { RuntimeModelsTab } from '@/components/runtime/RuntimeModelsTab'
import { RuntimeOutboxTab, type OutboxFilter } from '@/components/runtime/RuntimeOutboxTab'
import { RuntimeFaultsTab } from '@/components/runtime/RuntimeFaultsTab'
import { RuntimePoliciesTab } from '@/components/runtime/RuntimePoliciesTab'
import type {
  A2AAgentCard,
  ADKAppInfoResponse,
  ChannelOutboxItem,
  ModelCatalogResponse,
} from '@/lib/types'
import {
  Button,
  EmptyState,
  FloatingToast,
  PageHeader,
  UnderlineTabs,
} from '@vera/ui'
import { cn } from '@/components/ui'

type RuntimeTab = 'models' | 'policies' | 'outbox' | 'adk' | 'faults'

function parseRuntimeTab(raw: string | null): RuntimeTab {
  if (raw === 'policies' || raw === 'outbox' || raw === 'adk' || raw === 'faults') return raw
  return 'models'
}

export function DeskRuntimePage() {
  const { token, operator } = useDeskContext()
  const { t } = useI18n()
  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab = parseRuntimeTab(searchParams.get('tab'))
  const isAdmin = !operator || operator.role === 'owner' || operator.role === 'admin'

  const [refreshing, setRefreshing] = useState(false)
  const [toast, setToast] = useState<{ message: string; tone: 'default' | 'error' } | null>(null)

  // Models & routing state
  const [catalog, setCatalog] = useState<ModelCatalogResponse | null>(null)
  const [catalogError, setCatalogError] = useState<string | null>(null)

  // Channel outbox state
  const [outboxItems, setOutboxItems] = useState<ChannelOutboxItem[]>([])
  const [outboxCounts, setOutboxCounts] = useState<Record<string, number>>({})
  const [outboxStatusFilter, setOutboxStatusFilter] = useState<OutboxFilter>('')
  const [outboxError, setOutboxError] = useState<string | null>(null)
  const [retryingId, setRetryingId] = useState<string | null>(null)

  // ADK & A2A state
  const [adkApps, setAdkApps] = useState<string[]>([])
  const [adkAppInfo, setAdkAppInfo] = useState<ADKAppInfoResponse | null>(null)
  const [agentCard, setAgentCard] = useState<A2AAgentCard | null>(null)
  const [adkError, setAdkError] = useState<string | null>(null)

  const setTab = (next: RuntimeTab) => {
    setSearchParams({ tab: next }, { replace: true })
  }

  const loadModels = useCallback(async () => {
    if (!token) return
    try {
      const data = await deskApi.getModelCatalog(token)
      setCatalog(data)
      setCatalogError(null)
    } catch (err: unknown) {
      setCatalogError(err instanceof Error ? err.message : t('runtime.loadFailed'))
    }
  }, [token, t])

  const loadOutbox = useCallback(async () => {
    if (!token) return
    try {
      const res = await deskApi.listChannelOutbox(token, outboxStatusFilter, 50)
      setOutboxItems(res.items ?? [])
      setOutboxCounts(res.counts ?? {})
      setOutboxError(null)
    } catch (err: unknown) {
      setOutboxError(err instanceof Error ? err.message : t('runtime.loadFailed'))
    }
  }, [token, outboxStatusFilter, t])

  const loadAdk = useCallback(async () => {
    if (!token) return
    setAdkError(null)
    const [appsRes, cardRes] = await Promise.allSettled([
      deskApi.listADKApps(token),
      deskApi.getAgentCard(),
    ])

    let activeAppName = 'vera'
    if (appsRes.status === 'fulfilled') {
      const apps = appsRes.value ?? []
      setAdkApps(apps)
      if (apps.length > 0) activeAppName = apps[0]
    } else {
      setAdkApps([])
    }

    if (cardRes.status === 'fulfilled') {
      setAgentCard(cardRes.value)
    } else {
      setAgentCard(null)
    }

    try {
      const info = await deskApi.getADKAppInfo(token, activeAppName)
      setAdkAppInfo(info)
    } catch (err: unknown) {
      setAdkAppInfo(null)
      if (appsRes.status === 'rejected' && cardRes.status === 'rejected') {
        setAdkError(err instanceof Error ? err.message : t('runtime.adk.unavailable'))
      }
    }
  }, [token, t])

  const refreshActiveTab = useCallback(async () => {
    if (!isAdmin) return
    setRefreshing(true)
    try {
      if (activeTab === 'models') {
        await loadModels()
      } else if (activeTab === 'outbox') {
        await loadOutbox()
      } else if (activeTab === 'adk') {
        await loadAdk()
      }
    } finally {
      setRefreshing(false)
    }
  }, [isAdmin, activeTab, loadModels, loadOutbox, loadAdk])

  useEffect(() => {
    void refreshActiveTab()
  }, [refreshActiveTab])

  const handleRetryOutbox = async (item: ChannelOutboxItem) => {
    if (!token || retryingId) return
    setRetryingId(item.id)
    try {
      await deskApi.retryChannelOutbox(token, item.id)
      setToast({ message: t('runtime.outbox.retrySuccess'), tone: 'default' })
      await loadOutbox()
    } catch (err: unknown) {
      setToast({
        message: err instanceof Error ? err.message : t('runtime.outbox.retryFailed'),
        tone: 'error',
      })
    } finally {
      setRetryingId(null)
    }
  }

  const declaredTools = useMemo(() => {
    if (!adkAppInfo?.agents) return []
    const rows: Array<{
      agentName: string
      toolName: string
      description: string
      paramCount: number
    }> = []
    for (const [agentKey, agentInfo] of Object.entries(adkAppInfo.agents)) {
      for (const toolEntry of agentInfo.tools ?? []) {
        for (const decl of toolEntry.functionDeclarations ?? []) {
          const props = (decl.parameters as { properties?: Record<string, unknown> } | undefined)
            ?.properties
          rows.push({
            agentName: agentInfo.name || agentKey,
            toolName: decl.name || '-',
            description: decl.description || '-',
            paramCount: props ? Object.keys(props).length : 0,
          })
        }
      }
    }
    return rows
  }, [adkAppInfo])

  const cardUrl = useMemo(() => {
    if (typeof window === 'undefined') return '/.well-known/agent-card.json'
    return `${window.location.origin}/.well-known/agent-card.json`
  }, [])

  const a2aEndpoints = useMemo(() => {
    if (!agentCard) return []
    const list: Array<{ url: string; binding: string; version?: string }> = []
    for (const iface of agentCard.supportedInterfaces ?? []) {
      if (iface.url) {
        list.push({
          url: iface.url,
          binding: iface.protocolBinding || 'JSONRPC',
          version: iface.protocolVersion,
        })
      }
    }
    return list
  }, [agentCard])

  const cliCommand = 'vera adk web api webui'

  if (!isAdmin) {
    return (
      <div className="flex h-full min-h-0 flex-col items-center justify-center bg-[var(--background)] px-6">
        <div className="max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-6 text-center">
          <EmptyState
            icon={<ShieldAlert className="h-8 w-8 text-[var(--muted-foreground)]" />}
            title={t('runtime.adminOnlyTitle')}
            message={t('runtime.adminOnlyDesc')}
            action={
              <Link
                to="/desk"
                className="inline-flex h-9 items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
              >
                {t('runtime.backToWorkbench')}
              </Link>
            }
          />
        </div>
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      <PageHeader
        title={t('runtime.title')}
        tabs={
          <UnderlineTabs<RuntimeTab>
            value={activeTab}
            onChange={setTab}
            items={[
              { id: 'models', label: t('runtime.tabModels') },
              { id: 'policies', label: t('runtime.tabPolicies') },
              {
                id: 'outbox',
                label: t('runtime.tabOutbox'),
                badge:
                  (outboxCounts.dead ?? 0) > 0 ? (
                    <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-[var(--error-surface)] px-1.5 text-[11px] font-semibold text-[var(--error-foreground)] tabular-nums">
                      {outboxCounts.dead}
                    </span>
                  ) : undefined,
              },
              { id: 'adk', label: t('runtime.tabAdk') },
              { id: 'faults', label: t('runtime.tabFaults') },
            ]}
          />
        }
        actions={
          <Button
            type="button"
            variant="secondary"
            size="sm"
            onClick={() => void refreshActiveTab()}
            disabled={refreshing}
          >
            <RefreshCw className={cn('h-3.5 w-3.5', refreshing && 'animate-spin')} />
            {refreshing ? t('common.refreshing') : t('common.refresh')}
          </Button>
        }
      />

      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-6 sm:px-8">
        <div className="mx-auto max-w-[1160px] space-y-8">
          {/* TAB 1: Model Catalog & Routing */}
          {activeTab === 'models' && (
            <RuntimeModelsTab token={token} catalog={catalog} catalogError={catalogError} />
          )}

          {/* TAB 2: Declarative Transactional Policies */}
          {activeTab === 'policies' && <RuntimePoliciesTab token={token} />}

          {/* TAB 2: Channel Outbox & Delivery */}
          {activeTab === 'outbox' && (
            <RuntimeOutboxTab
              items={outboxItems}
              counts={outboxCounts}
              statusFilter={outboxStatusFilter}
              onChangeStatusFilter={setOutboxStatusFilter}
              error={outboxError}
              retryingId={retryingId}
              onRetry={(row) => void handleRetryOutbox(row)}
            />
          )}

          {/* TAB 4: Fault drills */}
          {activeTab === 'faults' && <RuntimeFaultsTab token={token} />}

          {/* TAB 3: ADK Runtime & A2A Discovery */}
          {activeTab === 'adk' && (
            <RuntimeAdkTab
              adkError={adkError}
              adkApps={adkApps}
              adkAppInfo={adkAppInfo}
              agentCard={agentCard}
              cardUrl={cardUrl}
              a2aEndpoints={a2aEndpoints}
              declaredTools={declaredTools}
              cliCommand={cliCommand}
            />
          )}
        </div>
      </div>

      <FloatingToast
        message={toast?.message ?? null}
        tone={toast?.tone ?? 'default'}
        onClose={() => setToast(null)}
      />
    </div>
  )
}
