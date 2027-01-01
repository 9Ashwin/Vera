import { useCallback, useEffect, useState } from 'react'
import { CheckCircle2, Circle, RefreshCw } from 'lucide-react'
import { Button, CalloutBanner, EmptyState, Switch } from '@vera/ui'
import { deskApi } from '@/lib/api'
import {
  faultScenariosApi,
  type FaultDrillScenario,
  type FaultDrillScenarioList,
} from '@/lib/api/faultScenariosApi'
import { useI18n, type MessageKey } from '@/i18n'
import type { FaultSettings } from '@/lib/types'
import { FaultScenarioReportModal } from './FaultScenarioReportModal'

const TTL_OPTIONS = [
  { seconds: 300, minutes: 5 },
  { seconds: 900, minutes: 15 },
  { seconds: 1800, minutes: 30 },
  { seconds: 3600, minutes: 60 },
]

function formatRemaining(ms: number): string {
  const totalSeconds = Math.max(0, Math.ceil(ms / 1000))
  const minutes = Math.floor(totalSeconds / 60)
  const seconds = totalSeconds % 60
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`
}

const SCENARIO_COPY: Record<string, { title: MessageKey; description: MessageKey }> = {
  commerce_timeout_fallback: {
    title: 'runtime.faults.scenario_commerce_timeout_fallback_title',
    description: 'runtime.faults.scenario_commerce_timeout_fallback_desc',
  },
  commerce_uncertain_idempotency: {
    title: 'runtime.faults.scenario_commerce_uncertain_idempotency_title',
    description: 'runtime.faults.scenario_commerce_uncertain_idempotency_desc',
  },
  commerce_upstream_5xx: {
    title: 'runtime.faults.scenario_commerce_upstream_5xx_title',
    description: 'runtime.faults.scenario_commerce_upstream_5xx_desc',
  },
  rag_context_truncation: {
    title: 'runtime.faults.scenario_rag_context_truncation_title',
    description: 'runtime.faults.scenario_rag_context_truncation_desc',
  },
}

export function RuntimeFaultsTab({ token }: { token: string }) {
  const { t } = useI18n()
  const [settings, setSettings] = useState<FaultSettings | null>(null)
  const [scenarios, setScenarios] = useState<FaultDrillScenarioList | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [scenarioError, setScenarioError] = useState<string | null>(null)
  const [busyType, setBusyType] = useState('')
  const [busyScenario, setBusyScenario] = useState('')
  const [loading, setLoading] = useState(false)
  const [ttlSeconds, setTtlSeconds] = useState(900)
  const [now, setNow] = useState(() => Date.now())
  const [reportScenario, setReportScenario] = useState<{ id: string; title: string } | null>(null)

  const load = useCallback(async () => {
    if (!token) return
    setLoading(true)
    const [settingsRes, scenariosRes] = await Promise.allSettled([
      deskApi.getFaultSettings(token),
      faultScenariosApi.list(token),
    ])
    if (settingsRes.status === 'fulfilled') {
      setSettings(settingsRes.value)
      setError(null)
    } else {
      setError(settingsRes.reason instanceof Error ? settingsRes.reason.message : t('runtime.faults.loadFailed'))
    }
    if (scenariosRes.status === 'fulfilled') {
      setScenarios(scenariosRes.value)
      setScenarioError(null)
    } else {
      setScenarioError(scenariosRes.reason instanceof Error ? scenariosRes.reason.message : t('runtime.faults.scenarioLoadFailed'))
    }
    setLoading(false)
  }, [token, t])

  useEffect(() => {
    void load()
  }, [load])

  const hasActiveExpiry = (scenarios?.scenarios ?? []).some((s) => s.active && Boolean(s.expires_at))

  useEffect(() => {
    if (!hasActiveExpiry) return
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [hasActiveExpiry])

  const toggleRule = async (faultType: string, enabled: boolean) => {
    setBusyType(faultType)
    try {
      await deskApi.updateFaultRule(token, faultType, { enabled })
      await load()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('runtime.faults.updateFailed'))
    } finally {
      setBusyType('')
    }
  }

  const resetRule = async (faultType: string) => {
    setBusyType(faultType)
    try {
      await deskApi.resetFaultRule(token, faultType)
      await load()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('runtime.faults.updateFailed'))
    } finally {
      setBusyType('')
    }
  }

  const applyScenario = async (id: string) => {
    setBusyScenario(id)
    try {
      await faultScenariosApi.apply(token, id, ttlSeconds)
      setScenarioError(null)
      await load()
    } catch (err: unknown) {
      setScenarioError(err instanceof Error ? err.message : t('runtime.faults.scenarioApplyFailed'))
    } finally {
      setBusyScenario('')
    }
  }

  const resetScenario = async (id: string) => {
    setBusyScenario(id)
    try {
      await faultScenariosApi.reset(token, id)
      setScenarioError(null)
      await load()
    } catch (err: unknown) {
      setScenarioError(err instanceof Error ? err.message : t('runtime.faults.scenarioResetFailed'))
    } finally {
      setBusyScenario('')
    }
  }

  if (error && !settings) {
    return <CalloutBanner tone="danger" title={t('runtime.faults.loadFailed')} description={error} />
  }

  if (!settings) {
    return <EmptyState title={t('runtime.faults.loading')} message={t('runtime.faults.loadingHint')} />
  }

  const envAllowed = scenarios?.environment_allowed ?? settings.environment_allowed

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[15px] font-semibold text-[var(--foreground)]">{t('runtime.faults.heading')}</h2>
          <p className="mt-1 text-[13px] text-[var(--muted-foreground)]">
            {t('runtime.faults.environment', { env: settings.environment || '-' })}
          </p>
        </div>
        <Button type="button" variant="secondary" size="sm" onClick={() => void load()} disabled={loading}>
          <RefreshCw className={loading ? 'h-3.5 w-3.5 animate-spin' : 'h-3.5 w-3.5'} />
          {t('runtime.faults.refresh')}
        </Button>
      </div>

      {!settings.environment_allowed && (
        <CalloutBanner
          tone="warning"
          title={t('runtime.faults.envBlockedTitle')}
          description={t('runtime.faults.envBlockedDesc', {
            env: settings.environment || '-',
            allowed: (settings.allowed_environments ?? []).join(', ') || '-',
          })}
        />
      )}
      {error && <CalloutBanner tone="danger" title={t('runtime.faults.updateFailed')} description={error} />}

      <section className="space-y-3">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h3 className="text-[13px] font-semibold text-[var(--foreground)]">{t('runtime.faults.scenariosHeading')}</h3>
            <p className="mt-1 text-[12px] text-[var(--muted-foreground)]">{t('runtime.faults.scenariosDesc')}</p>
          </div>
          <label className="flex items-center gap-2 text-[12px] text-[var(--muted-foreground)]">
            <span>{t('runtime.faults.ttlLabel')}</span>
            <select
              value={ttlSeconds}
              onChange={(e) => setTtlSeconds(Number(e.target.value))}
              className="h-8 rounded-lg border border-[var(--input)] bg-[var(--card)] px-2 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            >
              {TTL_OPTIONS.map((opt) => (
                <option key={opt.seconds} value={opt.seconds}>
                  {t('runtime.faults.ttlMinutes', { minutes: opt.minutes })}
                </option>
              ))}
            </select>
          </label>
        </div>
        {scenarioError && (
          <CalloutBanner tone="danger" title={t('runtime.faults.scenarioLoadFailed')} description={scenarioError} />
        )}
        {(scenarios?.scenarios ?? []).length === 0 ? (
          <p className="text-[12px] text-[var(--muted-foreground)]">{t('runtime.faults.noScenarios')}</p>
        ) : (
          <div className="space-y-3">
            {(scenarios?.scenarios ?? []).map((scenario: FaultDrillScenario) => {
              const copy = SCENARIO_COPY[scenario.id]
              const passed = scenario.checks.filter((c) => c.passed).length
              const total = scenario.checks.length
              const allPassed = total > 0 && passed === total
              const conclusion = scenario.conclusion ?? (scenario.active ? 'running' : 'idle')
              const badgePending = conclusion === 'running' || conclusion === 'idle'
              const badgePassed = !badgePending && (allPassed || conclusion === 'passed')
              const scenarioTitle = copy ? t(copy.title) : scenario.title
              const expected = scenario.checks.length > 0
                ? scenario.checks.map((c) => t('runtime.faults.scenarioExpected', { fault: c.fault_type, min: c.min_count })).join('; ')
                : scenario.expected
              const busy = busyScenario === scenario.id || loading
              const expiresMs = scenario.expires_at ? new Date(scenario.expires_at).getTime() : 0
              const remainingMs = expiresMs - now
              return (
                <div
                  key={scenario.id}
                  className="space-y-3 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4"
                >
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-[13px] font-semibold text-[var(--foreground)]">
                          {scenarioTitle}
                        </span>
                        <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                          {scenario.stage}
                        </span>
                        {scenario.active && (
                          <span className="rounded-md bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-600">
                            {t('runtime.faults.scenarioActive')}
                          </span>
                        )}
                        <span
                          className={
                            badgePassed
                              ? 'rounded-md bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-600'
                              : badgePending
                                ? 'rounded-md bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-600'
                                : 'rounded-md bg-rose-500/15 px-2 py-0.5 text-[11px] font-medium text-rose-600'
                          }
                        >
                          {badgePassed
                            ? t('runtime.faults.assertionsPassed', { passed, total })
                            : badgePending
                              ? t('runtime.faults.assertionsPending', { passed, total })
                              : t('runtime.faults.assertionsFailed', { passed, total })}
                        </span>
                      </div>
                      <p className="text-[12px] text-[var(--muted-foreground)]">
                        {copy ? t(copy.description) : scenario.description}
                      </p>
                      <p className="text-[12px] text-[var(--muted-foreground)]">{expected}</p>
                      {scenario.started_at && (
                        <p className="text-[11px] text-[var(--muted-foreground)]">
                          {t('runtime.faults.scenarioStartedAt', { time: new Date(scenario.started_at).toLocaleTimeString() })}
                        </p>
                      )}
                      {scenario.active && scenario.expires_at && (
                        <p className="text-[11px] text-[var(--muted-foreground)]">
                          {t('runtime.faults.scenarioExpiresAt', { time: new Date(scenario.expires_at).toLocaleTimeString() })}
                          {' · '}
                          {remainingMs > 0
                            ? t('runtime.faults.scenarioRemaining', { remaining: formatRemaining(remainingMs) })
                            : t('runtime.faults.scenarioExpiredLabel')}
                        </p>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => setReportScenario({ id: scenario.id, title: scenarioTitle })}
                      >
                        {t('runtime.faults.viewReport')}
                      </Button>
                      {scenario.active ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          disabled={busy}
                          onClick={() => void resetScenario(scenario.id)}
                        >
                          {t('runtime.faults.resetScenario')}
                        </Button>
                      ) : (
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          disabled={busy || !envAllowed}
                          onClick={() => void applyScenario(scenario.id)}
                        >
                          {t('runtime.faults.applyScenario')}
                        </Button>
                      )}
                    </div>
                  </div>

                  <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--muted-foreground)]">
                    <span>{t('runtime.faults.scenarioRules')}:</span>
                    {(scenario.rules ?? []).map((rule) => (
                      <span key={rule.fault_type} className="font-mono">
                        {rule.fault_type} · target {rule.target || '*'}
                        {rule.delay_ms > 0 ? ` · ${rule.delay_ms}ms` : ''}
                        {rule.top_k > 0 ? ` · top_k=${rule.top_k}` : ''}
                      </span>
                    ))}
                  </div>

                  <ul className="space-y-1">
                    {(scenario.checks ?? []).map((check) => (
                      <li key={check.id} className="flex flex-wrap items-center gap-2 text-[12px]">
                        {check.passed ? (
                          <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" aria-hidden="true" />
                        ) : (
                          <Circle className="h-3.5 w-3.5 text-[var(--muted-foreground)]" aria-hidden="true" />
                        )}
                        <span className="font-mono text-[var(--foreground)]">{check.fault_type}</span>
                        <span className="text-[var(--muted-foreground)]">
                          {t('runtime.faults.observedCount', { observed: check.observed_count, min: check.min_count })}
                        </span>
                        <span className={check.passed ? 'text-emerald-600' : 'text-[var(--muted-foreground)]'}>
                          {check.passed ? t('runtime.faults.checkPassed') : t('runtime.faults.checkPending')}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              )
            })}
          </div>
        )}
      </section>

      <div className="space-y-3">
        {(settings.rules ?? []).map((rule) => (
          <div
            key={rule.fault_type}
            className="flex flex-wrap items-start justify-between gap-3 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4"
          >
            <div className="min-w-0 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-mono text-[13px] font-semibold text-[var(--foreground)]">{rule.fault_type}</span>
                <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                  {rule.stage}
                </span>
                {rule.target && rule.target !== '*' && (
                  <span className="text-[11px] text-[var(--muted-foreground)]">target: {rule.target}</span>
                )}
              </div>
              <p className="text-[12px] text-[var(--muted-foreground)]">{rule.description}</p>
            </div>
            <div className="flex items-center gap-2">
              {rule.enabled && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={busyType === rule.fault_type}
                  onClick={() => void resetRule(rule.fault_type)}
                >
                  {t('runtime.faults.reset')}
                </Button>
              )}
              <Switch
                checked={rule.enabled}
                disabled={busyType === rule.fault_type || !settings.environment_allowed}
                onCheckedChange={(checked) => void toggleRule(rule.fault_type, checked)}
                ariaLabel={rule.fault_type}
              />
            </div>
          </div>
        ))}
      </div>

      <div>
        <h3 className="mb-2 text-[13px] font-semibold text-[var(--foreground)]">{t('runtime.faults.executionsHeading')}</h3>
        {(settings.executions ?? []).length === 0 ? (
          <p className="text-[12px] text-[var(--muted-foreground)]">{t('runtime.faults.noExecutions')}</p>
        ) : (
          <ul className="space-y-1 rounded-xl border border-[var(--border)] bg-[var(--card)] p-3 text-[12px]">
            {(settings.executions ?? []).map((ex) => (
              <li key={ex.id} className="flex flex-wrap gap-2 text-[var(--muted-foreground)]">
                <span className="tabular-nums">{new Date(ex.created_at).toLocaleTimeString()}</span>
                <span className="font-mono text-[var(--foreground)]">{ex.fault_type}</span>
                <span>{ex.target}</span>
                <span>{ex.reason}</span>
              </li>
            ))}
          </ul>
        )}
      </div>

      <FaultScenarioReportModal
        open={reportScenario !== null}
        token={token}
        scenarioId={reportScenario?.id ?? ''}
        scenarioTitle={reportScenario?.title ?? ''}
        onClose={() => setReportScenario(null)}
      />
    </div>
  )
}
