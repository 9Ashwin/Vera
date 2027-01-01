import { useCallback, useEffect, useRef, useState } from 'react'
import { CheckCircle2, Circle, Download, RefreshCw } from 'lucide-react'
import { Button, ModalDialog } from '@vera/ui'
import { faultScenariosApi, type FaultScenarioConclusion, type FaultScenarioReport } from '@/lib/api/faultScenariosApi'
import { OPS_TOOLS_ENABLED } from '@/lib/opsTools'
import { useI18n, type MessageKey } from '@/i18n'

const CONCLUSION_KEYS: Record<FaultScenarioConclusion, MessageKey> = {
  idle: 'runtime.faults.conclusionIdle',
  running: 'runtime.faults.conclusionRunning',
  passed: 'runtime.faults.conclusionPassed',
  failed: 'runtime.faults.conclusionFailed',
  expired: 'runtime.faults.conclusionExpired',
}

const AUTO_REFRESH_MS = 4000

interface FaultScenarioReportModalProps {
  open: boolean
  token: string
  scenarioId: string
  scenarioTitle: string
  onClose: () => void
}

function conclusionClass(conclusion: FaultScenarioConclusion): string {
  switch (conclusion) {
    case 'passed':
      return 'bg-emerald-500/15 text-emerald-600'
    case 'failed':
      return 'bg-rose-500/15 text-rose-600'
    case 'running':
      return 'bg-sky-500/15 text-sky-600'
    case 'expired':
      return 'bg-amber-500/15 text-amber-600'
    default:
      return 'bg-[var(--accent)] text-[var(--muted-foreground)]'
  }
}

export function FaultScenarioReportModal({
  open,
  token,
  scenarioId,
  scenarioTitle,
  onClose,
}: FaultScenarioReportModalProps) {
  const { t } = useI18n()
  const [report, setReport] = useState<FaultScenarioReport | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [copyFailed, setCopyFailed] = useState(false)
  const copyTimerRef = useRef<number | null>(null)

  const load = useCallback(async () => {
    if (!open || !token || !scenarioId) return
    setLoading(true)
    try {
      const next = await faultScenariosApi.report(token, scenarioId)
      setReport(next)
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('runtime.faults.reportLoadFailed'))
    } finally {
      setLoading(false)
    }
  }, [open, token, scenarioId, t])

  useEffect(() => {
    setReport(null)
    setError(null)
    setCopied(false)
    setCopyFailed(false)
  }, [open, scenarioId])

  useEffect(() => {
    if (!open) return
    void load()
  }, [open, load])

  useEffect(() => {
    if (!open || report?.conclusion !== 'running') return
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'hidden') return
      void load()
    }, AUTO_REFRESH_MS)
    return () => window.clearInterval(timer)
  }, [open, report?.conclusion, load])

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current)
      }
    }
  }, [])

  const reportJSON = report ? JSON.stringify(report, null, 2) : ''

  const copyJSON = async () => {
    if (!reportJSON) return
    try {
      await navigator.clipboard.writeText(reportJSON)
      setCopyFailed(false)
      setCopied(true)
    } catch {
      setCopied(false)
      setCopyFailed(true)
    }
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current)
    }
    copyTimerRef.current = window.setTimeout(() => {
      setCopied(false)
      setCopyFailed(false)
    }, 2000)
  }

  const exportJSON = () => {
    if (!reportJSON) return
    const blob = new Blob([reportJSON], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = `fault-scenario-report-${scenarioId}.json`
    document.body.appendChild(anchor)
    anchor.click()
    document.body.removeChild(anchor)
    URL.revokeObjectURL(url)
  }

  const formatElapsed = (ms: number) => {
    const totalSeconds = Math.max(0, Math.round(ms / 1000))
    const minutes = Math.floor(totalSeconds / 60)
    const seconds = totalSeconds % 60
    if (minutes > 0) {
      return t('runtime.faults.reportElapsedMinutes', { minutes, seconds })
    }
    return t('runtime.faults.reportElapsedSeconds', { seconds })
  }

  const formatTime = (value?: string) => (value ? new Date(value).toLocaleString() : '-')
  const conclusion: FaultScenarioConclusion = report?.conclusion ?? 'idle'
  const ruleCounts = Object.entries(report?.rule_counts ?? {})

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t('runtime.faults.reportTitle', { title: scenarioTitle })}
      description={t('runtime.faults.reportDesc')}
      closeLabel={t('runtime.faults.reportClose')}
      className="max-w-2xl"
      footer={
        <div className="flex w-full flex-wrap items-center justify-between gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="secondary" size="sm" onClick={() => void load()} disabled={loading || !token}>
              <RefreshCw className={loading ? 'h-3.5 w-3.5 animate-spin' : 'h-3.5 w-3.5'} />
              {t('runtime.faults.reportRefresh')}
            </Button>
            {OPS_TOOLS_ENABLED && (
              <>
                <Button type="button" variant="secondary" size="sm" onClick={() => void copyJSON()} disabled={!report}>
                  {copied
                    ? t('runtime.faults.reportCopied')
                    : copyFailed
                      ? t('runtime.faults.reportCopyFailed')
                      : t('runtime.faults.reportCopyJson')}
                </Button>
                <Button type="button" variant="secondary" size="sm" onClick={exportJSON} disabled={!report}>
                  <Download className="h-3.5 w-3.5" />
                  {t('runtime.faults.reportExportJson')}
                </Button>
              </>
            )}
          </div>
          <Button type="button" variant="ghost" size="sm" onClick={onClose}>
            {t('runtime.faults.reportClose')}
          </Button>
        </div>
      }
    >
      {error && (
        <p className="mb-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-600">
          {t('runtime.faults.reportLoadFailed')}: {error}
        </p>
      )}

      {!report ? (
        <p className="py-6 text-center text-xs text-[var(--muted-foreground)]">
          {loading ? t('runtime.faults.reportLoading') : t('runtime.faults.reportEmpty')}
        </p>
      ) : (
        <div className="max-h-[65vh] space-y-4 overflow-y-auto pr-1 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <span className={`rounded-md px-2 py-0.5 text-[11px] font-medium ${conclusionClass(conclusion)}`}>
              {t(CONCLUSION_KEYS[conclusion] ?? CONCLUSION_KEYS.idle)}
            </span>
            <span className="text-[11px] text-[var(--muted-foreground)]">
              {report.scenario_id}
            </span>
            {report.risk_level && (
              <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                {t('runtime.faults.reportRiskLevel', { risk: report.risk_level })}
              </span>
            )}
            {report.category && (
              <span className="rounded-md bg-[var(--accent)] px-2 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                {t('runtime.faults.reportCategory', { category: report.category })}
              </span>
            )}
          </div>

          <dl className="grid grid-cols-1 gap-2 rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 sm:grid-cols-2">
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportStartedAt')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{formatTime(report.started_at)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportFinishedAt')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{formatTime(report.finished_at)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportExpiresAt')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{formatTime(report.expires_at)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportElapsed')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{formatElapsed(report.elapsed_ms)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportAffectedExecutions')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{report.affected_executions}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-[var(--muted-foreground)]">{t('runtime.faults.reportGeneratedAt')}</dt>
              <dd className="tabular-nums text-[var(--foreground)]">{formatTime(report.generated_at)}</dd>
            </div>
          </dl>

          <section className="space-y-2">
            <h4 className="font-semibold text-[var(--foreground)]">{t('runtime.faults.reportAssertions')}</h4>
            <ul className="space-y-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] p-3">
              {(report.assertions ?? []).map((assertion) => (
                <li key={assertion.key} className="flex flex-wrap items-center gap-2">
                  {assertion.passed ? (
                    <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" aria-hidden="true" />
                  ) : (
                    <Circle className="h-3.5 w-3.5 text-[var(--muted-foreground)]" aria-hidden="true" />
                  )}
                  <span className="font-mono text-[var(--foreground)]">{assertion.fault_type || assertion.key}</span>
                  <span className="text-[var(--muted-foreground)]">
                    {assertion.fault_type || assertion.key
                      ? t('runtime.faults.scenarioExpected', {
                          fault: assertion.fault_type || assertion.key,
                          min: assertion.required,
                        })
                      : assertion.label}
                  </span>
                  <span className="text-[var(--muted-foreground)]">
                    {t('runtime.faults.reportAssertionObserved', { observed: assertion.observed, required: assertion.required })}
                  </span>
                  <span
                    className={
                      assertion.passed
                        ? 'text-emerald-600'
                        : report.conclusion === 'running' || report.conclusion === 'idle'
                          ? 'text-amber-600'
                          : 'text-rose-600'
                    }
                  >
                    {assertion.passed
                      ? t('runtime.faults.reportPassed')
                      : report.conclusion === 'running' || report.conclusion === 'idle'
                        ? t('runtime.faults.checkPending')
                        : t('runtime.faults.reportFailed')}
                  </span>
                </li>
              ))}
            </ul>
          </section>

          <section className="space-y-2">
            <h4 className="font-semibold text-[var(--foreground)]">{t('runtime.faults.reportRuleCounts')}</h4>
            {ruleCounts.length === 0 ? (
              <p className="text-[var(--muted-foreground)]">{t('runtime.faults.reportNoRuleCounts')}</p>
            ) : (
              <ul className="flex flex-wrap gap-2 rounded-lg border border-[var(--border)] bg-[var(--card)] p-3">
                {ruleCounts.map(([faultType, count]) => (
                  <li key={faultType} className="rounded-md bg-[var(--accent)] px-2 py-0.5 font-mono text-[11px]">
                    {faultType}: {count}
                  </li>
                ))}
              </ul>
            )}
          </section>

          <section className="space-y-2">
            <h4 className="font-semibold text-[var(--foreground)]">{t('runtime.faults.reportRecentExecutions')}</h4>
            {(report.recent_executions ?? []).length === 0 ? (
              <p className="text-[var(--muted-foreground)]">{t('runtime.faults.reportNoExecutions')}</p>
            ) : (
              <ul className="space-y-1 rounded-lg border border-[var(--border)] bg-[var(--card)] p-3">
                {(report.recent_executions ?? []).map((ex) => (
                  <li key={ex.id} className="flex flex-wrap gap-2 text-[var(--muted-foreground)]">
                    <span className="tabular-nums">{new Date(ex.created_at).toLocaleTimeString()}</span>
                    <span className="font-mono text-[var(--foreground)]">{ex.fault_type}</span>
                    <span>{ex.target}</span>
                    <span>{ex.reason}</span>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      )}
    </ModalDialog>
  )
}
