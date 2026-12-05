import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { Activity, ArrowUpRight, ChevronDown, ChevronRight, RefreshCw } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { RuntimeAdkTab } from '@/components/runtime/RuntimeAdkTab'
import { useI18n } from '@/i18n'
import { SettingsGroup, SettingsRow } from '@vera/ui'
import type { A2AAgentCard, ADKAppInfoResponse } from '@/lib/types'

interface SettingsDeveloperPanelProps {
  token: string
}

export function SettingsDeveloperPanel({ token }: SettingsDeveloperPanelProps) {
  const { t } = useI18n()

  const [adkOpen, setAdkOpen] = useState(false)
  const [adkLoadedOnce, setAdkLoadedOnce] = useState(false)
  const [loadingAdk, setLoadingAdk] = useState(false)
  const [adkApps, setAdkApps] = useState<string[]>([])
  const [adkAppInfo, setAdkAppInfo] = useState<ADKAppInfoResponse | null>(null)
  const [agentCard, setAgentCard] = useState<A2AAgentCard | null>(null)
  const [adkError, setAdkError] = useState<string | null>(null)

  const loadAdk = useCallback(async () => {
    if (!token) return
    setLoadingAdk(true)
    setAdkError(null)
    try {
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
      setAdkLoadedOnce(true)
    } finally {
      setLoadingAdk(false)
    }
  }, [token, t])

  useEffect(() => {
    if (adkOpen && !adkLoadedOnce) {
      void loadAdk()
    }
  }, [adkOpen, adkLoadedOnce, loadAdk])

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

  return (
    <div className="space-y-6">
      <section className="py-6">
        <div className="mb-4">
          <h3 className="text-sm font-medium text-[var(--foreground)]">
            {t('settings.developer.runtimeSectionTitle')}
          </h3>
          <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
            {t('settings.developer.runtimeSectionDesc')}
          </p>
        </div>

        <SettingsGroup>
          <SettingsRow
            title={t('settings.runtimeModelsTitle')}
            description={t('settings.runtimeModelsDesc')}
            control={
              <Link
                to="/desk/runtime?tab=models"
                className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition hover:bg-[var(--secondary)]"
              >
                <Activity className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                {t('settings.openModelsRuntime')}
                <ArrowUpRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
              </Link>
            }
          />
          <SettingsRow
            title={t('settings.runtimeOutboxTitle')}
            description={t('settings.runtimeOutboxDesc')}
            control={
              <Link
                to="/desk/runtime?tab=outbox"
                className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition hover:bg-[var(--secondary)]"
              >
                {t('settings.openOutbox')}
                <ArrowUpRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
              </Link>
            }
          />
        </SettingsGroup>
      </section>

      <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <button
            type="button"
            onClick={() => setAdkOpen((prev) => !prev)}
            className="flex min-w-0 flex-1 cursor-pointer items-start gap-2 text-left"
          >
            {adkOpen ? (
              <ChevronDown className="mt-0.5 h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
            ) : (
              <ChevronRight className="mt-0.5 h-4 w-4 shrink-0 text-[var(--muted-foreground)]" />
            )}
            <div className="min-w-0">
              <div className="text-[13px] font-semibold text-[var(--foreground)]">
                {t('settings.developer.adkTitle')}
              </div>
              <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                {t('settings.developer.adkDesc')}
              </p>
            </div>
          </button>

          {adkOpen && (
            <button
              type="button"
              disabled={loadingAdk}
              onClick={() => void loadAdk()}
              className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-2.5 py-1 text-xs font-medium text-[var(--foreground)] transition hover:bg-[var(--card)] disabled:opacity-50"
            >
              <RefreshCw className={`h-3 w-3 ${loadingAdk ? 'animate-spin' : ''}`} />
              {loadingAdk ? t('common.loading') : t('settings.developer.refreshAdk')}
            </button>
          )}
        </div>

        {adkOpen && (
          <div className="mt-4 border-t border-[var(--border)] pt-4">
            <RuntimeAdkTab
              adkError={adkError}
              adkApps={adkApps}
              adkAppInfo={adkAppInfo}
              agentCard={agentCard}
              cardUrl={cardUrl}
              a2aEndpoints={a2aEndpoints}
              declaredTools={declaredTools}
              cliCommand="vera adk web api webui"
            />
          </div>
        )}
      </section>
    </div>
  )
}
