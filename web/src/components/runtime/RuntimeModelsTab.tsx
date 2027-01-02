import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowUpRight, ChevronDown, ChevronRight, Search, Zap } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { ModelCatalogResponse, ModelCatalogSpec, RouterTierStatus } from '@/lib/types'
import {
  Badge,
  Button,
  EmptyState,
  SearchInput,
  SegmentedControl,
  StatusDot,
  type StatusTone,
} from '@vera/ui'
import { cn } from '@/components/ui'
import { formatProviderName, formatTokenCount, PROVIDER_ORDER } from './runtimeFormat'

interface RuntimeModelsTabProps {
  token: string
  catalog: ModelCatalogResponse | null
  catalogError: string | null
}

function getCapabilityTags(
  spec: ModelCatalogSpec,
  t: ReturnType<typeof useI18n>['t'],
): string[] {
  const tags: string[] = []
  if (spec.supports_tools) tags.push(t('runtime.models.capToolsShort'))
  if (spec.supports_vision) tags.push(t('runtime.models.capVisionShort'))
  if (spec.supports_thinking) tags.push(t('runtime.models.capThinkingShort'))
  if (spec.supports_json_schema) tags.push(t('runtime.models.capJsonShort'))
  return tags
}

export function RuntimeModelsTab({ token, catalog, catalogError }: RuntimeModelsTabProps) {
  const { t } = useI18n()
  const [providerFilter, setProviderFilter] = useState<string>('all')
  const [modelQuery, setModelQuery] = useState('')
  const [catalogOpen, setCatalogOpen] = useState(false)
  const [probingRole, setProbingRole] = useState<string | null>(null)
  const [probeResults, setProbeResults] = useState<
    Record<string, { ok: boolean; latency_ms?: number; message: string }>
  >({})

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

  const renderBreakerStatus = (
    tierStatus: RouterTierStatus | null | undefined,
    configured: boolean,
  ): { tone: StatusTone; label: string } => {
    if (!configured) return { tone: 'neutral', label: t('runtime.models.unconfigured') }
    if (!tierStatus) return { tone: 'neutral', label: t('runtime.models.stateIdle') }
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

  const handleProbeSlot = async (role: string, modelId: string) => {
    if (!token || !modelId || probingRole) return
    setProbingRole(role)
    try {
      const res = await deskApi.testModelConnection(token, { primary_model: modelId })
      setProbeResults((prev) => ({
        ...prev,
        [role]: { ok: res.ok, latency_ms: res.latency_ms, message: res.message },
      }))
    } catch (err: unknown) {
      setProbeResults((prev) => ({
        ...prev,
        [role]: {
          ok: false,
          message: err instanceof Error ? err.message : t('runtime.models.probeFailed'),
        },
      }))
    } finally {
      setProbingRole(null)
    }
  }

  return (
    <>
      {catalogError && (
        <div
          role="alert"
          className="rounded-xl border border-[var(--error-border)] bg-[var(--error-surface)] px-4 py-3 text-[13px] text-[var(--error-foreground)]"
        >
          {catalogError}
        </div>
      )}

      {/* Active Routing Tiers — Flush List Rows */}
      <section className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-baseline gap-2.5">
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {t('runtime.models.tiersHeading')}
            </h2>
            {catalog?.active_provider && (
              <span className="text-[12.5px] text-[var(--muted-foreground)]">
                {t('runtime.models.activeProviderLabel', {
                  provider: formatProviderName(catalog.active_provider),
                })}
              </span>
            )}
          </div>
          <Link
            to="/desk/settings?tab=policy"
            className="inline-flex items-center gap-1 text-[12.5px] font-medium text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)]"
          >
            <span>{t('runtime.models.manageInSettings')}</span>
            <ArrowUpRight className="h-3.5 w-3.5" />
          </Link>
        </div>

        <div className="divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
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
                (slot.role === 'fallback' && catalog?.router_status?.primary?.state === 'open'))
            const displayName =
              slot.spec?.display_name || slot.model_id || t('runtime.models.unconfigured')
            const showRawModelId = Boolean(
              slot.spec?.display_name &&
                slot.model_id &&
                slot.spec.display_name.trim().toLowerCase() !== slot.model_id.trim().toLowerCase(),
            )
            const providerLabel = slot.spec?.provider
              ? formatProviderName(slot.spec.provider)
              : configured
                ? formatProviderName(catalog?.active_provider ?? '')
                : ''
            const capTags = slot.spec ? getCapabilityTags(slot.spec, t) : []
            const probe = probeResults[slot.role]
            const failureCount = tierStatus?.consecutive_failures ?? 0
            const errorLine = probe && !probe.ok ? probe.message : tierStatus?.last_error

            return (
              <div key={slot.role} className={cn('px-5 py-3.5', !configured && 'opacity-65')}>
                <div className="flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
                  <div className="min-w-0 flex-1 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge>{renderRoleTitle(slot.role)}</Badge>
                      <span className="truncate text-[14px] font-semibold text-[var(--foreground)]">
                        {displayName}
                      </span>
                      {isActiveRoute && <Badge tone="info">{t('runtime.models.activeRouteLabel')}</Badge>}
                    </div>

                    {configured && (
                      <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[12px] text-[var(--muted-foreground)]">
                        {showRawModelId && <span className="font-mono">{slot.model_id}</span>}
                        {providerLabel && <span>{providerLabel}</span>}
                        <span className="tabular-nums">
                          {slot.spec
                            ? `${formatTokenCount(slot.spec.context_window)} / ${formatTokenCount(slot.spec.max_output_tokens)}`
                            : t('runtime.models.customSpec')}
                        </span>
                        {capTags.length > 0 && (
                          <span className="inline-flex flex-wrap items-center gap-1">
                            {capTags.map((tag) => (
                              <Badge key={tag}>{tag}</Badge>
                            ))}
                          </span>
                        )}
                      </div>
                    )}
                  </div>

                  <div className="flex shrink-0 flex-wrap items-center gap-3">
                    {failureCount > 0 && (
                      <Badge tone="danger">
                        {t('runtime.models.failuresBadge', { count: failureCount })}
                      </Badge>
                    )}
                    {probe && (
                      <StatusDot
                        tone={probe.ok ? 'success' : 'danger'}
                        label={
                          probe.ok && probe.latency_ms !== undefined
                            ? `${probe.latency_ms}ms`
                            : t('runtime.models.probeFailed')
                        }
                        className="tabular-nums"
                      />
                    )}
                    <StatusDot
                      tone={breaker.tone}
                      label={breaker.label}
                      className="text-[12px] font-medium text-[var(--muted-foreground)]"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="xs"
                      disabled={!configured || probingRole !== null}
                      onClick={() => void handleProbeSlot(slot.role, slot.model_id)}
                      title={t('runtime.models.probeSlot')}
                    >
                      <Zap className="h-3.5 w-3.5" />
                      <span>
                        {probingRole === slot.role
                          ? t('runtime.models.probing')
                          : t('runtime.models.probeSlot')}
                      </span>
                    </Button>
                  </div>
                </div>

                {errorLine && (
                  <p className="mt-1.5 truncate font-mono text-[11.5px] text-[var(--error-foreground)]" title={errorLine}>
                    {errorLine}
                  </p>
                )}
              </div>
            )
          })}
        </div>
      </section>

      {/* Collapsible Reference Model Catalog */}
      <section className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
        <button
          type="button"
          onClick={() => setCatalogOpen((prev) => !prev)}
          aria-expanded={catalogOpen}
          className="flex w-full cursor-pointer items-center justify-between gap-3 px-5 py-4 text-left transition-colors hover:bg-[var(--accent)]/40"
        >
          <div className="min-w-0">
            <div className="flex items-center gap-2">
              <h2 className="text-[15px] font-semibold tracking-[-0.015em] text-[var(--foreground)]">
                {t('runtime.models.catalogHeading')}
              </h2>
              <Badge className="tabular-nums">{catalog?.models?.length ?? 0}</Badge>
            </div>
            <p className="mt-0.5 text-[12.5px] text-[var(--muted-foreground)]">
              {t('runtime.models.catalogCollapsedHint')}
            </p>
          </div>
          {catalogOpen ? (
            <ChevronDown className="h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
          ) : (
            <ChevronRight className="h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
          )}
        </button>

        {catalogOpen && (
          <div className="border-t border-[var(--border)]">
            <div className="flex flex-col gap-3 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-between">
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
                className="w-full sm:w-64"
              />
            </div>

            {filteredModels.length === 0 ? (
              <div className="border-t border-[var(--border)]">
                <EmptyState message={t('runtime.models.emptyFiltered')} />
              </div>
            ) : (
              <div className="divide-y divide-[var(--border)] border-t border-[var(--border)]">
                {filteredModels.map((spec) => {
                  const showCatalogId =
                    spec.display_name.trim().toLowerCase() !== spec.model_id.trim().toLowerCase()
                  const caps = getCapabilityTags(spec, t)
                  return (
                    <div
                      key={`${spec.provider}:${spec.model_id}`}
                      className="flex flex-col gap-2 px-5 py-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-[13.5px] font-medium text-[var(--foreground)]">
                            {spec.display_name}
                          </span>
                          {showCatalogId && (
                            <span className="font-mono text-[11.5px] text-[var(--muted-foreground)]">
                              {spec.model_id}
                            </span>
                          )}
                          <span className="text-[12px] text-[var(--muted-foreground)]">
                            {formatProviderName(spec.provider)}
                          </span>
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5 text-[11.5px]">
                        <span className="mr-1 font-mono text-[12px] text-[var(--muted-foreground)] tabular-nums">
                          {formatTokenCount(spec.context_window)} / {formatTokenCount(spec.max_output_tokens)}
                        </span>
                        {caps.map((cap) => (
                          <Badge key={cap}>{cap}</Badge>
                        ))}
                        <Badge>{formatCostTier(spec.cost_tier)}</Badge>
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}
      </section>
    </>
  )
}
