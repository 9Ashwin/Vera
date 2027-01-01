import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  CheckCircle2,
  Circle,
  PauseCircle,
  PlayCircle,
  Plus,
  RefreshCw,
  RotateCcw,
  ScanLine,
  XCircle,
} from 'lucide-react'
import {
  Button,
  CalloutBanner,
  Card,
  EmptyState,
  Field,
  FieldLabel,
  Input,
  PageHeader,
  Textarea,
} from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n } from '@/i18n'
import type { JobAction, JobRecord, JobStatus, JobStepStatus } from '@/lib/types'
import { cn } from '@/components/ui'

const STATUS_STYLES: Record<JobStatus, string> = {
  running: 'bg-sky-500/10 text-sky-700 dark:text-sky-300',
  paused: 'bg-amber-500/10 text-amber-700 dark:text-amber-300',
  completed: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
  canceled: 'bg-slate-500/10 text-slate-600 dark:text-slate-300',
  expired: 'bg-rose-500/10 text-rose-700 dark:text-rose-300',
  failed: 'bg-rose-500/10 text-rose-700 dark:text-rose-300',
}

const STEP_STATUS_STYLES: Record<JobStepStatus, string> = {
  pending: 'bg-slate-500/10 text-slate-600 dark:text-slate-300',
  in_progress: 'bg-sky-500/10 text-sky-700 dark:text-sky-300',
  done: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
  failed: 'bg-rose-500/10 text-rose-700 dark:text-rose-300',
  skipped: 'bg-amber-500/10 text-amber-700 dark:text-amber-300',
}

const LIVE_REFRESH_INTERVAL_MS = 5000

export function DeskJobsPage() {
  const { token } = useDeskContext()
  const { t } = useI18n()
  const [jobs, setJobs] = useState<JobRecord[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [busyId, setBusyId] = useState('')
  const [creating, setCreating] = useState(false)
  const [title, setTitle] = useState('')
  const [kind, setKind] = useState('follow_up')
  const [intervalSeconds, setIntervalSeconds] = useState('30')
  const [payloadText, setPayloadText] = useState('')
  const [stepsText, setStepsText] = useState('')
  const [formError, setFormError] = useState<string | null>(null)
  const [expandedId, setExpandedId] = useState('')
  const [lastUpdatedAt, setLastUpdatedAt] = useState<Date | null>(null)

  const statusLabel = useCallback(
    (status: JobStatus) => {
      const key = ({
        running: 'jobs.statusRunning',
        paused: 'jobs.statusPaused',
        completed: 'jobs.statusCompleted',
        canceled: 'jobs.statusCanceled',
        expired: 'jobs.statusExpired',
        failed: 'jobs.statusFailed',
      } as const)[status] ?? 'jobs.statusFailed'
      return t(key)
    },
    [t],
  )

  const stepStatusLabel = useCallback(
    (status: JobStepStatus) => {
      const key = ({
        pending: 'jobs.stepPending',
        in_progress: 'jobs.stepInProgress',
        done: 'jobs.stepDone',
        failed: 'jobs.stepFailed',
        skipped: 'jobs.stepSkipped',
      } as const)[status] ?? 'jobs.stepPending'
      return t(key)
    },
    [t],
  )

  const loadJobs = useCallback(async () => {
    if (!token) return
    setLoading(true)
    try {
      setJobs(await deskApi.listJobs(token))
      setLastUpdatedAt(new Date())
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('jobs.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, t])

  const refreshJobsSilently = useCallback(async () => {
    if (!token) return
    try {
      setJobs(await deskApi.listJobs(token))
      setLastUpdatedAt(new Date())
    } catch {
      // Keep the last successful snapshot on background refresh failures.
    }
  }, [token])

  useEffect(() => {
    void loadJobs()
  }, [loadJobs])

  const hasRunning = useMemo(() => jobs.some((j) => j.status === 'running'), [jobs])

  useEffect(() => {
    if (!hasRunning) return
    const timer = window.setInterval(() => {
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return
      void refreshJobsSilently()
    }, LIVE_REFRESH_INTERVAL_MS)
    return () => window.clearInterval(timer)
  }, [hasRunning, refreshJobsSilently])

  const runAction = async (id: string, action: JobAction) => {
    if (!token) return
    setBusyId(id)
    try {
      const res = await deskApi.actJob(token, id, action)
      setJobs((prev) => prev.map((j) => (j.id === id ? res.job : j)))
      setLastUpdatedAt(new Date())
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('jobs.actionFailed'))
    } finally {
      setBusyId('')
    }
  }

  const updateStepStatus = async (job: JobRecord, index: number, nextStatus: JobStepStatus) => {
    if (!token || busyId) return
    const currentSteps = job.steps ?? []
    const updatedSteps = currentSteps.map((step, i) =>
      i === index ? { ...step, status: nextStatus } : step,
    )
    setBusyId(job.id)
    try {
      const res = await deskApi.updateJob(token, job.id, { steps: updatedSteps })
      setJobs((prev) => prev.map((j) => (j.id === job.id ? res.job : j)))
      setLastUpdatedAt(new Date())
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('jobs.stepUpdateFailed'))
    } finally {
      setBusyId('')
    }
  }

  const handleCreate = async () => {
    if (!token) return
    const trimmedTitle = title.trim()
    if (!trimmedTitle) {
      setFormError(t('jobs.titleRequired'))
      return
    }
    let payload: Record<string, unknown> | undefined
    if (payloadText.trim()) {
      try {
        const parsed: unknown = JSON.parse(payloadText)
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          setFormError(t('jobs.payloadInvalid'))
          return
        }
        payload = parsed as Record<string, unknown>
      } catch {
        setFormError(t('jobs.payloadInvalid'))
        return
      }
    }
    const interval = Number.parseInt(intervalSeconds, 10)
    const steps = stepsText
      .split('\n')
      .map((line) => line.trim())
      .filter((line) => line.length > 0)
      .map((label) => ({ label }))
    setBusyId('create')
    try {
      const created = await deskApi.createJob(token, {
        title: trimmedTitle,
        kind: kind.trim() || 'follow_up',
        check_interval_seconds: Number.isFinite(interval) && interval > 0 ? interval : 30,
        payload,
        ...(steps.length > 0 ? { steps } : {}),
      })
      setJobs((prev) => [created, ...prev.filter((j) => j.id !== created.id)])
      setCreating(false)
      setTitle('')
      setPayloadText('')
      setStepsText('')
      setLastUpdatedAt(new Date())
      setFormError(null)
      setError(null)
    } catch (err: unknown) {
      setFormError(err instanceof Error ? err.message : t('jobs.createFailed'))
    } finally {
      setBusyId('')
    }
  }

  const counts = useMemo(() => {
    const active = jobs.filter((j) => j.status === 'running').length
    return { total: jobs.length, active }
  }, [jobs])

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      <PageHeader
        title={t('jobs.title')}
        actions={
          <div className="flex items-center gap-2">
            <Button type="button" variant="secondary" size="sm" onClick={() => void loadJobs()} disabled={loading}>
              <RefreshCw className={cn('h-3.5 w-3.5', loading && 'animate-spin')} />
              {t('jobs.refresh')}
            </Button>
            <Button type="button" size="sm" onClick={() => setCreating((v) => !v)}>
              <Plus className="h-3.5 w-3.5" />
              {t('jobs.newJob')}
            </Button>
          </div>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-6 sm:px-8">
        <div className="mx-auto max-w-[1080px] space-y-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-[13px] text-[var(--muted-foreground)]">
              {t('jobs.subtitle', { total: counts.total, active: counts.active })}
            </p>
            {hasRunning && (
              <span className="inline-flex items-center gap-1.5 text-[12px] text-[var(--muted-foreground)]">
                <span className="relative flex h-2 w-2">
                  <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-60" />
                  <span className="relative inline-flex h-2 w-2 rounded-full bg-emerald-500" />
                </span>
                {t('jobs.liveRefreshing')}
                {lastUpdatedAt && (
                  <span>· {t('jobs.liveUpdated', { time: lastUpdatedAt.toLocaleTimeString() })}</span>
                )}
              </span>
            )}
          </div>
          {error && <CalloutBanner tone="danger" title={t('jobs.actionFailed')} description={error} />}

          {creating && (
            <Card>
              <div className="space-y-4 p-5">
                <div className="grid gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="job-title">{t('jobs.jobTitle')}</FieldLabel>
                    <Input
                      id="job-title"
                      value={title}
                      onChange={(e) => setTitle(e.target.value)}
                      placeholder={t('jobs.jobTitlePlaceholder')}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="job-kind">{t('jobs.kind')}</FieldLabel>
                    <Input id="job-kind" value={kind} onChange={(e) => setKind(e.target.value)} />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="job-interval">{t('jobs.interval')}</FieldLabel>
                    <Input
                      id="job-interval"
                      type="number"
                      min={5}
                      value={intervalSeconds}
                      onChange={(e) => setIntervalSeconds(e.target.value)}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="job-payload">{t('jobs.payload')}</FieldLabel>
                    <Textarea
                      id="job-payload"
                      rows={2}
                      value={payloadText}
                      onChange={(e) => setPayloadText(e.target.value)}
                      placeholder='{"order_id":"ORD-10086"}'
                    />
                  </Field>
                  <div className="sm:col-span-2">
                    <Field>
                      <FieldLabel htmlFor="job-steps">{t('jobs.stepsTitle')}</FieldLabel>
                      <Textarea
                        id="job-steps"
                        rows={3}
                        value={stepsText}
                        onChange={(e) => setStepsText(e.target.value)}
                        placeholder={t('jobs.stepsPlaceholder')}
                      />
                    </Field>
                  </div>
                </div>
                {formError && <CalloutBanner tone="danger" title={t('jobs.createFailed')} description={formError} />}
                <div className="flex justify-end gap-2">
                  <Button type="button" variant="secondary" size="sm" onClick={() => setCreating(false)}>
                    {t('jobs.cancel')}
                  </Button>
                  <Button type="button" size="sm" onClick={() => void handleCreate()} disabled={busyId === 'create'}>
                    {busyId === 'create' ? t('jobs.creating') : t('jobs.create')}
                  </Button>
                </div>
              </div>
            </Card>
          )}

          {jobs.length === 0 ? (
            <EmptyState title={t('jobs.empty')} message={t('jobs.emptyHint')} />
          ) : (
            <div className="space-y-3">
              {jobs.map((job) => {
                const busy = busyId === job.id
                const expanded = expandedId === job.id
                const steps = job.steps ?? []
                const doneSteps = steps.filter((step) => step.status === 'done').length
                return (
                  <Card key={job.id}>
                    <div className="space-y-3 p-4">
                      <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="min-w-0 space-y-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-[14px] font-semibold text-[var(--foreground)]">{job.title}</span>
                            <span
                              className={cn(
                                'inline-flex rounded-md px-2 py-0.5 text-[11px] font-medium',
                                STATUS_STYLES[job.status] ?? STATUS_STYLES.failed,
                              )}
                            >
                              {statusLabel(job.status)}
                            </span>
                            <span className="text-[11px] text-[var(--muted-foreground)]">{job.kind}</span>
                          </div>
                          <div className="flex flex-wrap gap-x-4 gap-y-1 text-[12px] text-[var(--muted-foreground)]">
                            <span>{t('jobs.intervalSeconds', { count: job.check_interval_seconds })}</span>
                            <span>{t('jobs.plan', { plan: job.plan_version, replans: job.replan_count })}</span>
                            {job.next_scan_at && (
                              <span>{t('jobs.nextScan')}: {new Date(job.next_scan_at).toLocaleString()}</span>
                            )}
                            {job.result_summary && <span>{job.result_summary}</span>}
                          </div>
                          {job.last_error && (
                            <p className="text-[12px] text-[var(--error-foreground)]">{job.last_error}</p>
                          )}
                        </div>
                        <div className="flex flex-wrap items-center gap-1.5">
                          {job.status === 'running' && (
                            <>
                              <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void runAction(job.id, 'pause')}>
                                <PauseCircle className="h-3.5 w-3.5" />
                                {t('jobs.pause')}
                              </Button>
                              <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void runAction(job.id, 'scan')}>
                                <ScanLine className="h-3.5 w-3.5" />
                                {t('jobs.scan')}
                              </Button>
                            </>
                          )}
                          {job.status === 'paused' && (
                            <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void runAction(job.id, 'resume')}>
                              <PlayCircle className="h-3.5 w-3.5" />
                              {t('jobs.resume')}
                            </Button>
                          )}
                          {job.status !== 'completed' && job.status !== 'canceled' && job.status !== 'expired' && job.status !== 'failed' && (
                            <>
                              <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void runAction(job.id, 'replan')}>
                                <RotateCcw className="h-3.5 w-3.5" />
                                {t('jobs.replan')}
                              </Button>
                              <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void runAction(job.id, 'cancel')}>
                                <XCircle className="h-3.5 w-3.5" />
                                {t('jobs.cancelJob')}
                              </Button>
                            </>
                          )}
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => setExpandedId(expanded ? '' : job.id)}
                          >
                            {expanded ? t('jobs.hideLogs') : t('jobs.logs')}
                          </Button>
                        </div>
                      </div>
                      {steps.length > 0 && (
                        <div className="space-y-2 rounded-lg border border-[var(--border)] bg-[var(--muted)]/20 p-3">
                          <div className="flex items-center justify-between gap-2 text-[12px]">
                            <span className="font-medium text-[var(--foreground)]">{t('jobs.stepsTitle')}</span>
                            <span className="text-[var(--muted-foreground)]">
                              {t('jobs.stepsProgress', { done: doneSteps, total: steps.length })}
                            </span>
                          </div>
                          <ul className="space-y-1.5">
                            {steps.map((step, index) => {
                              const done = step.status === 'done'
                              return (
                                <li key={step.key} className="flex items-start gap-2 text-[12px]">
                                  <button
                                    type="button"
                                    className={cn(
                                      'mt-0.5 shrink-0 rounded-full text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)] disabled:opacity-50',
                                      done && 'text-emerald-600 dark:text-emerald-400',
                                    )}
                                    aria-label={done ? t('jobs.stepReopen') : t('jobs.stepMarkDone')}
                                    title={done ? t('jobs.stepReopen') : t('jobs.stepMarkDone')}
                                    disabled={busy}
                                    onClick={() => void updateStepStatus(job, index, done ? 'pending' : 'done')}
                                  >
                                    {done ? <CheckCircle2 className="h-4 w-4" /> : <Circle className="h-4 w-4" />}
                                  </button>
                                  <div className="min-w-0 flex-1 space-y-0.5">
                                    <div className="flex flex-wrap items-center gap-2">
                                      <span
                                        className={cn(
                                          'text-[var(--foreground)]',
                                          done && 'text-[var(--muted-foreground)] line-through',
                                        )}
                                      >
                                        {step.label}
                                      </span>
                                      <span
                                        className={cn(
                                          'inline-flex rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                                          STEP_STATUS_STYLES[step.status] ?? STEP_STATUS_STYLES.pending,
                                        )}
                                      >
                                        {stepStatusLabel(step.status)}
                                      </span>
                                      {step.status === 'pending' && (
                                        <button
                                          type="button"
                                          className="text-[11px] text-sky-700 hover:underline disabled:opacity-50 dark:text-sky-300"
                                          disabled={busy}
                                          onClick={() => void updateStepStatus(job, index, 'in_progress')}
                                        >
                                          {t('jobs.stepStart')}
                                        </button>
                                      )}
                                      {step.updated_at && (
                                        <span className="text-[10px] text-[var(--muted-foreground)]">
                                          {new Date(step.updated_at).toLocaleTimeString()}
                                        </span>
                                      )}
                                    </div>
                                    {step.detail && (
                                      <p className="break-all text-[11px] text-[var(--muted-foreground)]">{step.detail}</p>
                                    )}
                                  </div>
                                </li>
                              )
                            })}
                          </ul>
                        </div>
                      )}
                      {expanded && (
                        <div className="rounded-lg border border-[var(--border)] bg-[var(--muted)]/30 p-3 text-[12px]">
                          {(job.logs ?? []).length === 0 ? (
                            <p className="text-[var(--muted-foreground)]">{t('jobs.noLogs')}</p>
                          ) : (
                            <ul className="space-y-1">
                              {(job.logs ?? []).map((log) => (
                                <li key={log.id} className="flex gap-2 text-[var(--muted-foreground)]">
                                  <span className="shrink-0 tabular-nums">{new Date(log.at).toLocaleTimeString()}</span>
                                  <span className="font-medium text-[var(--foreground)]">{log.kind}</span>
                                  <span className="break-all">{log.message}</span>
                                </li>
                              ))}
                            </ul>
                          )}
                        </div>
                      )}
                    </div>
                  </Card>
                )
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
