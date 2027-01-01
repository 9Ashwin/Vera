import { useCallback, useEffect, useMemo, useState } from 'react'
import {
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
import type { JobAction, JobRecord, JobStatus } from '@/lib/types'
import { cn } from '@/components/ui'

const STATUS_STYLES: Record<JobStatus, string> = {
  running: 'bg-sky-500/10 text-sky-700 dark:text-sky-300',
  paused: 'bg-amber-500/10 text-amber-700 dark:text-amber-300',
  completed: 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
  canceled: 'bg-slate-500/10 text-slate-600 dark:text-slate-300',
  expired: 'bg-rose-500/10 text-rose-700 dark:text-rose-300',
  failed: 'bg-rose-500/10 text-rose-700 dark:text-rose-300',
}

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
  const [formError, setFormError] = useState<string | null>(null)
  const [expandedId, setExpandedId] = useState('')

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

  const loadJobs = useCallback(async () => {
    if (!token) return
    setLoading(true)
    try {
      setJobs(await deskApi.listJobs(token))
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('jobs.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, t])

  useEffect(() => {
    void loadJobs()
  }, [loadJobs])

  const runAction = async (id: string, action: JobAction) => {
    if (!token) return
    setBusyId(id)
    try {
      const res = await deskApi.actJob(token, id, action)
      setJobs((prev) => prev.map((j) => (j.id === id ? res.job : j)))
      setError(null)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('jobs.actionFailed'))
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
    setBusyId('create')
    try {
      const created = await deskApi.createJob(token, {
        title: trimmedTitle,
        kind: kind.trim() || 'follow_up',
        check_interval_seconds: Number.isFinite(interval) && interval > 0 ? interval : 30,
        payload,
      })
      setJobs((prev) => [created, ...prev.filter((j) => j.id !== created.id)])
      setCreating(false)
      setTitle('')
      setPayloadText('')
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
