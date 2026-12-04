import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router-dom'
import { RefreshCw, RotateCcw, Search, Send, Terminal } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type {
  A2AAgentCard,
  ADKAppInfoResponse,
  ChannelOutboxItem,
  ModelCatalogResponse,
  ModelCatalogSpec,
  Principal,
  RouterTierStatus,
} from '@/lib/types'
import {
  Button,
  CopyButton,
  EmptyState,
  FloatingToast,
  PageHeader,
  SearchInput,
  SegmentedControl,
  StatusDot,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  UnderlineTabs,
  formatTime,
  type StatusTone,
} from '@vera/ui'
import { cn } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

type RuntimeTab = 'models' | 'outbox' | 'adk'
type OutboxFilter = '' | 'pending' | 'processing' | 'sent' | 'dead'

const PROVIDER_DISPLAY: Record<string, string> = {
  openai: 'OpenAI',
  anthropic: 'Anthropic',
  gemini: 'Gemini',
  deepseek: 'DeepSeek',
  qwen: 'Qwen',
  glm: 'GLM',
}

const PROVIDER_ORDER = ['openai', 'anthropic', 'gemini', 'deepseek', 'qwen', 'glm']

function formatProviderName(provider: string): string {
  const key = provider.trim().toLowerCase()
  return PROVIDER_DISPLAY[key] ?? (provider || '-')
}

function formatTokenCount(count?: number): string {
  if (!count || count <= 0) return '-'
  if (count >= 1_000_000) {
    const val = count / 1_000_000
    return `${val % 1 === 0 ? val.toFixed(0) : val.toFixed(2).replace(/0$/, '')}M`
  }
  if (count >= 1_000) {
    return `${Math.round(count / 1_000)}K`
  }
  return String(count)
}

function parseRuntimeTab(raw: string | null): RuntimeTab {
  if (raw === 'outbox' || raw === 'adk') return raw
  return 'models'
}

export function DeskRuntimePage() {
  const { token } = useOutletContext<DeskContext>()
  const { t } = useI18n()
  const [searchParams, setSearchParams] = useSearchParams()
  const activeTab = parseRuntimeTab(searchParams.get('tab'))

  const [refreshing, setRefreshing] = useState(false)
  const [toast, setToast] = useState<{ message: string; tone: 'default' | 'error' } | null>(null)

  // Models & routing state
  const [catalog, setCatalog] = useState<ModelCatalogResponse | null>(null)
  const [catalogError, setCatalogError] = useState<string | null>(null)
  const [providerFilter, setProviderFilter] = useState<string>('all')
  const [modelQuery, setModelQuery] = useState('')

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
    setRefreshing(true)
    try {
      if (activeTab === 'models') {
        await loadModels()
      } else if (activeTab === 'outbox') {
        await loadOutbox()
      } else {
        await loadAdk()
      }
    } finally {
      setRefreshing(false)
    }
  }, [activeTab, loadModels, loadOutbox, loadAdk])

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

  const providerTabs = useMemo(() => {
    const known = new Set(catalog?.providers ?? PROVIDER_ORDER)
    const ordered = [
      ...PROVIDER_ORDER.filter((p) => known.has(p)),
      ...[...known].filter((p) => !PROVIDER_ORDER.includes(p)).sort(),
    ]
    return [
      { id: 'all', label: t('common.all') },
      ...ordered.map((p) => ({ id: p, label: formatProviderName(p) })),
    ]
  }, [catalog?.providers, t])

  const filteredModels = useMemo(() => {
    const list = catalog?.models ?? []
    const q = modelQuery.trim().toLowerCase()
    return list.filter((spec) => {
      if (providerFilter !== 'all' && spec.provider !== providerFilter) return false
      if (!q) return true
      return (
        spec.model_id.toLowerCase().includes(q) ||
        spec.display_name.toLowerCase().includes(q) ||
        spec.provider.toLowerCase().includes(q)
      )
    })
  }, [catalog?.models, providerFilter, modelQuery])

  const renderBreakerStatus = (
    tierStatus: RouterTierStatus | null | undefined,
    configured: boolean,
  ): { tone: StatusTone; label: string } => {
    if (!configured) {
      return { tone: 'neutral', label: t('runtime.models.unconfigured') }
    }
    if (!tierStatus) {
      return { tone: 'neutral', label: t('runtime.models.stateIdle') }
    }
    switch (tierStatus.state) {
      case 'closed':
        return { tone: 'success', label: t('runtime.models.stateClosed') }
      case 'half_open':
        return { tone: 'warning', label: t('runtime.models.stateHalfOpen') }
      case 'open':
        return { tone: 'danger', label: t('runtime.models.stateOpen') }
      default:
        return { tone: 'neutral', label: tierStatus.state }
    }
  }

  const renderRoleTitle = (role: string) => {
    switch (role) {
      case 'primary':
        return t('runtime.models.rolePrimary')
      case 'fast':
        return t('runtime.models.roleFast')
      case 'fallback':
        return t('runtime.models.roleFallback')
      default:
        return role
    }
  }

  const formatCapabilities = (spec: ModelCatalogSpec) => {
    const caps: string[] = []
    if (spec.supports_tools) caps.push(t('runtime.models.capTools'))
    if (spec.supports_streaming) caps.push(t('runtime.models.capStreaming'))
    if (spec.supports_vision) caps.push(t('runtime.models.capVision'))
    if (spec.supports_thinking) caps.push(t('runtime.models.capThinking'))
    if (spec.supports_json_schema) caps.push(t('runtime.models.capJson'))
    return caps.join(', ') || '-'
  }

  const formatCostTier = (tier: string) => {
    switch (tier) {
      case 'low':
        return t('runtime.models.costLow')
      case 'medium':
        return t('runtime.models.costMedium')
      case 'high':
        return t('runtime.models.costHigh')
      default:
        return tier || '-'
    }
  }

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
              {
                id: 'outbox',
                label: t('runtime.tabOutbox'),
                badge:
                  (outboxCounts.dead ?? 0) > 0 ? (
                    <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-rose-50 px-1.5 text-[11px] font-semibold text-[var(--error-foreground)] ring-1 ring-rose-200/80 tabular-nums">
                      {outboxCounts.dead}
                    </span>
                  ) : undefined,
              },
              { id: 'adk', label: t('runtime.tabAdk') },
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
            <>
              {catalogError && (
                <div
                  role="alert"
                  className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-[13px] text-[var(--error-foreground)]"
                >
                  {catalogError}
                </div>
              )}

              <section className="space-y-4">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                    {t('runtime.models.tiersHeading')}
                  </h2>
                  {catalog?.active_provider && (
                    <span className="text-[13px] text-[var(--muted-foreground)]">
                      {t('runtime.models.activeProviderLabel', {
                        provider: formatProviderName(catalog.active_provider),
                      })}
                    </span>
                  )}
                </div>

                <div className="grid grid-cols-1 divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] lg:grid-cols-3 lg:divide-x lg:divide-y-0">
                  {(catalog?.slots ?? []).map((slot) => {
                    const tierStatus: RouterTierStatus | null | undefined =
                      slot.role === 'primary'
                        ? catalog?.router_status?.primary
                        : slot.role === 'fast'
                          ? catalog?.router_status?.fast
                          : slot.role === 'fallback'
                            ? catalog?.router_status?.fallback
                            : null
                    const configured = Boolean(slot.model_id)
                    const breaker = renderBreakerStatus(tierStatus, configured)
                    const isActiveRoute =
                      configured &&
                      Boolean(catalog?.router_status?.active_model) &&
                      catalog?.router_status?.active_model === slot.model_id &&
                      (slot.role === 'primary' ||
                        (slot.role === 'fallback' &&
                          catalog?.router_status?.primary?.state === 'open'))

                    return (
                      <div
                        key={slot.role}
                        className="flex flex-col justify-between bg-[var(--card)] p-5"
                      >
                        <div>
                          <div className="flex items-center justify-between gap-2">
                            <span className="text-[13px] font-medium text-[var(--muted-foreground)]">
                              {renderRoleTitle(slot.role)}
                            </span>
                            <StatusDot
                              tone={breaker.tone}
                              label={breaker.label}
                              className="text-[12.5px] font-medium text-[var(--muted-foreground)]"
                            />
                          </div>

                          <div className="mt-3">
                            <div className="truncate text-[15px] font-semibold text-[var(--foreground)]">
                              {slot.spec?.display_name ||
                                slot.model_id ||
                                t('runtime.models.unconfigured')}
                            </div>
                            <div className="mt-0.5 flex items-center gap-2 text-[13px] text-[var(--muted-foreground)]">
                              <span className="truncate">
                                {slot.model_id || t('common.none')}
                              </span>
                              {isActiveRoute && (
                                <span className="shrink-0 font-medium text-[var(--primary)]">
                                  · {t('runtime.models.activeRouteLabel')}
                                </span>
                              )}
                            </div>
                          </div>
                        </div>

                        <dl className="mt-4 divide-y divide-[var(--border)] border-t border-[var(--border)] text-[13px]">
                          <div className="flex items-center justify-between py-2">
                            <dt className="text-[var(--muted-foreground)]">{t('runtime.models.fieldProvider')}</dt>
                            <dd className="font-medium text-[var(--foreground)]">
                              {slot.spec?.provider
                                ? formatProviderName(slot.spec.provider)
                                : configured
                                  ? formatProviderName(catalog?.active_provider ?? '')
                                  : '-'}
                            </dd>
                          </div>
                          <div className="flex items-center justify-between py-2">
                            <dt className="text-[var(--muted-foreground)]">{t('runtime.models.fieldContext')}</dt>
                            <dd className="font-medium text-[var(--foreground)] tabular-nums">
                              {slot.spec
                                ? `${formatTokenCount(slot.spec.context_window)} / ${formatTokenCount(slot.spec.max_output_tokens)}`
                                : configured
                                  ? t('runtime.models.customSpec')
                                  : '-'}
                            </dd>
                          </div>
                          <div className="flex items-center justify-between py-2">
                            <dt className="text-[var(--muted-foreground)]">{t('runtime.models.fieldFailures')}</dt>
                            <dd
                              className={cn(
                                'font-medium tabular-nums',
                                (tierStatus?.consecutive_failures ?? 0) > 0
                                  ? 'text-[var(--error-foreground)]'
                                  : 'text-[var(--foreground)]',
                              )}
                            >
                              {tierStatus?.consecutive_failures ?? 0}
                            </dd>
                          </div>
                          {tierStatus?.last_error && (
                            <div className="py-2">
                              <dt className="text-[var(--muted-foreground)]">{t('runtime.models.fieldLastError')}</dt>
                              <dd className="mt-0.5 truncate text-[var(--error-foreground)]" title={tierStatus.last_error}>
                                {tierStatus.last_error}
                              </dd>
                            </div>
                          )}
                        </dl>
                      </div>
                    )
                  })}
                </div>
              </section>

              <section className="space-y-4">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                    {t('runtime.models.catalogHeading')}
                  </h2>
                  <span className="text-[13px] text-[var(--muted-foreground)] tabular-nums">
                    {t('runtime.models.catalogCount', { count: filteredModels.length })}
                  </span>
                </div>

                <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
                  <div className="overflow-x-auto pb-0.5">
                    <SegmentedControl
                      items={providerTabs}
                      value={providerFilter}
                      onChange={setProviderFilter}
                    />
                  </div>
                  <SearchInput
                    value={modelQuery}
                    onChange={setModelQuery}
                    placeholder={t('runtime.models.searchPlaceholder')}
                    icon={<Search className="h-4 w-4" />}
                    className="w-full sm:w-72"
                  />
                </div>

                {filteredModels.length === 0 ? (
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)]">
                    <EmptyState message={t('runtime.models.emptyFiltered')} />
                  </div>
                ) : (
                  <Table>
                    <TableHead>
                      <tr>
                        <TableHeaderCell>{t('runtime.models.colModel')}</TableHeaderCell>
                        <TableHeaderCell>{t('runtime.models.colProvider')}</TableHeaderCell>
                        <TableHeaderCell className="text-right">
                          {t('runtime.models.colContext')}
                        </TableHeaderCell>
                        <TableHeaderCell className="text-right">
                          {t('runtime.models.colMaxOutput')}
                        </TableHeaderCell>
                        <TableHeaderCell>{t('runtime.models.colCapabilities')}</TableHeaderCell>
                        <TableHeaderCell>{t('runtime.models.colCostTier')}</TableHeaderCell>
                      </tr>
                    </TableHead>
                    <TableBody>
                      {filteredModels.map((spec) => (
                        <TableRow key={`${spec.provider}:${spec.model_id}`}>
                          <TableCell>
                            <div className="font-medium text-[var(--foreground)]">{spec.display_name}</div>
                            <div className="text-[12px] text-[var(--muted-foreground)]">{spec.model_id}</div>
                          </TableCell>
                          <TableCell className="text-[var(--muted-foreground)]">
                            {formatProviderName(spec.provider)}
                          </TableCell>
                          <TableCell className="text-right font-medium text-[var(--foreground)] tabular-nums">
                            {formatTokenCount(spec.context_window)}
                          </TableCell>
                          <TableCell className="text-right text-[var(--muted-foreground)] tabular-nums">
                            {formatTokenCount(spec.max_output_tokens)}
                          </TableCell>
                          <TableCell className="text-[var(--muted-foreground)]">
                            {formatCapabilities(spec)}
                          </TableCell>
                          <TableCell className="text-[var(--muted-foreground)]">
                            {formatCostTier(spec.cost_tier)}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
              </section>
            </>
          )}

          {/* TAB 2: Channel Outbox & Delivery */}
          {activeTab === 'outbox' && (
            <>
              {outboxError && (
                <div
                  role="alert"
                  className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-[13px] text-[var(--error-foreground)]"
                >
                  {outboxError}
                </div>
              )}

              <section className="space-y-4">
                <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                  {t('runtime.outbox.heading')}
                </h2>

                {/* Hairline Status Summary Strip */}
                <div className="grid grid-cols-2 divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)] sm:grid-cols-4 sm:divide-x sm:divide-y-0">
                  {[
                    {
                      key: 'pending',
                      label: t('runtime.outbox.statPending'),
                      count: outboxCounts.pending ?? 0,
                      dot: 'bg-amber-500',
                    },
                    {
                      key: 'processing',
                      label: t('runtime.outbox.statProcessing'),
                      count: outboxCounts.processing ?? 0,
                      dot: 'bg-[var(--primary)]',
                    },
                    {
                      key: 'sent',
                      label: t('runtime.outbox.statSent'),
                      count: outboxCounts.sent ?? 0,
                      dot: 'bg-emerald-500',
                    },
                    {
                      key: 'dead',
                      label: t('runtime.outbox.statDead'),
                      count: outboxCounts.dead ?? 0,
                      dot: 'bg-rose-500',
                    },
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
                    value={outboxStatusFilter}
                    onChange={setOutboxStatusFilter}
                    items={[
                      { id: '', label: t('common.all') },
                      { id: 'pending', label: t('runtime.outbox.statPending') },
                      { id: 'processing', label: t('runtime.outbox.statProcessing') },
                      { id: 'sent', label: t('runtime.outbox.statSent') },
                      { id: 'dead', label: t('runtime.outbox.statDead') },
                    ]}
                  />
                </div>

                {outboxItems.length === 0 ? (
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
                        <TableHeaderCell className="text-right">
                          {t('runtime.outbox.colAttempts')}
                        </TableHeaderCell>
                        <TableHeaderCell>{t('runtime.outbox.colTimestamp')}</TableHeaderCell>
                        <TableHeaderCell>{t('runtime.outbox.colLastError')}</TableHeaderCell>
                        <TableHeaderCell className="text-right">
                          {t('runtime.outbox.colAction')}
                        </TableHeaderCell>
                      </tr>
                    </TableHead>
                    <TableBody>
                      {outboxItems.map((row) => {
                        const statusMeta = renderOutboxStatus(row.status)
                        const ts = row.sent_at || row.next_attempt_at || row.created_at
                        return (
                          <TableRow key={row.id}>
                            <TableCell className="font-medium text-[var(--foreground)]">
                              {row.channel_type}
                            </TableCell>
                            <TableCell>
                              <div className="max-w-[180px] truncate text-[var(--foreground)]">
                                {row.external_user_id}
                              </div>
                              <div
                                className="max-w-[180px] truncate text-[12px] text-[var(--muted-foreground)]"
                                title={row.idempotency_key}
                              >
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
                                  onClick={() => void handleRetryOutbox(row)}
                                >
                                  <RotateCcw className="h-3.5 w-3.5" />
                                  {retryingId === row.id
                                    ? t('common.retrying')
                                    : t('common.retry')}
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
          )}

          {/* TAB 3: ADK Runtime & A2A Discovery */}
          {activeTab === 'adk' && (
            <>
              {adkError && (
                <div
                  role="alert"
                  className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-[13px] text-[var(--error-foreground)]"
                >
                  {adkError}
                </div>
              )}

              <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
                {/* ADK Registry Sheet */}
                <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-5">
                  <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                    {t('runtime.adk.registryHeading')}
                  </h2>

                  <dl className="mt-4 divide-y divide-[var(--border)] text-[13px]">
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldRegisteredApps')}</dt>
                      <dd className="font-medium text-[var(--foreground)]">
                        {adkApps.length > 0 ? adkApps.join(', ') : '-'}
                      </dd>
                    </div>
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldAppName')}</dt>
                      <dd className="font-medium text-[var(--foreground)]">{adkAppInfo?.name || '-'}</dd>
                    </div>
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldRootAgent')}</dt>
                      <dd className="font-medium text-[var(--primary)]">
                        {adkAppInfo?.rootAgentName || '-'}
                      </dd>
                    </div>
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldLanguage')}</dt>
                      <dd className="font-medium text-[var(--foreground)]">
                        {adkAppInfo?.language || '-'}
                      </dd>
                    </div>
                    <div className="py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldDescription')}</dt>
                      <dd className="mt-1 leading-relaxed text-[var(--foreground)]">
                        {adkAppInfo?.description || '-'}
                      </dd>
                    </div>
                  </dl>
                </section>

                {/* A2A Discovery Card Sheet */}
                <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-5">
                  <div className="flex items-center justify-between gap-3">
                    <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                      {t('runtime.adk.a2aHeading')}
                    </h2>
                    <CopyButton
                      value={cardUrl}
                      copyLabel={t('runtime.adk.copyCardUrl')}
                      copiedLabel={t('common.copied')}
                      variant="secondary"
                      size="xs"
                    />
                  </div>

                  <dl className="mt-4 divide-y divide-[var(--border)] text-[13px]">
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldCardName')}</dt>
                      <dd className="font-medium text-[var(--foreground)]">{agentCard?.name || '-'}</dd>
                    </div>
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldVersion')}</dt>
                      <dd className="font-medium text-[var(--foreground)] tabular-nums">
                        {agentCard?.version || '-'}
                      </dd>
                    </div>
                    <div className="flex items-center justify-between gap-4 py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldStreaming')}</dt>
                      <dd className="font-medium text-[var(--foreground)]">
                        {agentCard?.capabilities?.streaming ? t('common.yes') : t('common.no')}
                      </dd>
                    </div>
                    <div className="py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldInterfaces')}</dt>
                      <dd className="mt-2 space-y-2">
                        {a2aEndpoints.length === 0 ? (
                          <span className="text-[var(--muted-foreground)]">-</span>
                        ) : (
                          a2aEndpoints.map((ep) => (
                            <div
                              key={`${ep.url}:${ep.version ?? ''}`}
                              className="flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3 py-2"
                            >
                              <div className="min-w-0">
                                <div className="truncate font-mono text-[12px] text-[var(--foreground)]">
                                  {ep.url}
                                </div>
                                <div className="text-[12px] text-[var(--muted-foreground)]">
                                  {ep.binding}
                                  {ep.version ? ` · v${ep.version}` : ''}
                                </div>
                              </div>
                              <CopyButton
                                value={ep.url}
                                copyLabel={t('common.copy')}
                                copiedLabel={t('common.copied')}
                                variant="ghost"
                                size="xs"
                              />
                            </div>
                          ))
                        )}
                      </dd>
                    </div>
                    <div className="py-2.5">
                      <dt className="text-[var(--muted-foreground)]">{t('runtime.adk.fieldSkills')}</dt>
                      <dd className="mt-2">
                        {(agentCard?.skills?.length ?? 0) === 0 ? (
                          <span className="text-[var(--muted-foreground)]">{t('runtime.adk.noSkills')}</span>
                        ) : (
                          <div className="divide-y divide-[var(--border)]">
                            {(agentCard?.skills ?? []).map((sk) => (
                              <div key={sk.id || sk.name} className="py-2 first:pt-0 last:pb-0">
                                <div className="font-medium text-[var(--foreground)]">{sk.name}</div>
                                {sk.description && (
                                  <div className="mt-0.5 text-[13px] text-[var(--muted-foreground)]">
                                    {sk.description}
                                  </div>
                                )}
                              </div>
                            ))}
                          </div>
                        )}
                      </dd>
                    </div>
                  </dl>
                </section>
              </div>

              {/* Declared ADK Tools Table */}
              <section className="space-y-4">
                <div className="flex flex-wrap items-baseline justify-between gap-2">
                  <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                    {t('runtime.adk.toolsHeading')}
                  </h2>
                  <span className="text-[13px] text-[var(--muted-foreground)] tabular-nums">
                    {t('runtime.adk.toolsCount', { count: declaredTools.length })}
                  </span>
                </div>

                {declaredTools.length === 0 ? (
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)]">
                    <EmptyState message={t('runtime.adk.noTools')} />
                  </div>
                ) : (
                  <Table>
                    <TableHead>
                      <tr>
                        <TableHeaderCell>{t('runtime.adk.colAgent')}</TableHeaderCell>
                        <TableHeaderCell>{t('runtime.adk.colToolName')}</TableHeaderCell>
                        <TableHeaderCell>{t('runtime.adk.colToolDesc')}</TableHeaderCell>
                        <TableHeaderCell className="text-right">
                          {t('runtime.adk.colParams')}
                        </TableHeaderCell>
                      </tr>
                    </TableHead>
                    <TableBody>
                      {declaredTools.map((row) => (
                        <TableRow key={`${row.agentName}:${row.toolName}`}>
                          <TableCell className="text-[var(--muted-foreground)]">{row.agentName}</TableCell>
                          <TableCell className="font-mono text-[12.5px] font-medium text-[var(--primary)]">
                            {row.toolName}
                          </TableCell>
                          <TableCell className="max-w-[520px] leading-relaxed text-[var(--muted-foreground)]">
                            {row.description}
                          </TableCell>
                          <TableCell className="text-right text-[var(--foreground)] tabular-nums">
                            {row.paramCount}
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
              </section>

              {/* Local ADK CLI Reference Strip */}
              <section className="flex flex-col justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] p-5 sm:flex-row sm:items-center">
                <div className="min-w-0">
                  <h2 className="text-[15px] font-semibold text-[var(--foreground)]">
                    {t('runtime.adk.cliHeading')}
                  </h2>
                  <p className="mt-1 text-[13px] text-[var(--muted-foreground)]">{t('runtime.adk.cliDesc')}</p>
                </div>
                <div className="flex shrink-0 items-center gap-2 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3.5 py-2 text-[var(--foreground)]">
                  <Terminal className="h-4 w-4 text-[var(--primary)]" />
                  <code className="font-mono text-[13px]">{cliCommand}</code>
                  <CopyButton
                    value={cliCommand}
                    copyLabel={t('common.copy')}
                    copiedLabel={t('common.copied')}
                    variant="ghost"
                    size="xs"
                    className="ml-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                  />
                </div>
              </section>
            </>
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
