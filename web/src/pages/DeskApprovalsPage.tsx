import { useCallback, useEffect, useState } from 'react'
import { Check, RotateCcw, X } from 'lucide-react'
import { Badge, Button } from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n } from '@/i18n'
import { formatExecutionStatus, formatToolLabel } from '@/lib/labels'
import type { ApprovalRecord } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

export function DeskApprovalsPage() {
  const { token } = useDeskContext()
  const { locale, t } = useI18n()
  const [approvals, setApprovals] = useState<ApprovalRecord[]>([])
  const [statusFilter, setStatusFilter] = useState<string>('pending')
  const [busyId, setBusyId] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  const refresh = useCallback(async () => {
    if (!token) return
    const rows = await deskApi.listApprovals(token, statusFilter)
    setApprovals(rows)
  }, [token, statusFilter])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleDecide = async (id: string, approve: boolean) => {
    setBusyId(id)
    setNotice(null)
    try {
      const res = await deskApi.decideApproval(
        token,
        id,
        approve,
        approve ? t('approvals.noteApproved') : t('approvals.noteRejected'),
      )
      if (res.uncertain) {
        setNotice(t('approvals.noticeUncertain'))
      } else {
        setNotice(approve ? t('approvals.noticeApproved') : t('approvals.noticeRejected'))
      }
      await refresh()
    } finally {
      setBusyId(null)
    }
  }

  const handleRetryExecution = async (id: string) => {
    setBusyId(id)
    setNotice(null)
    try {
      const res = await deskApi.retryApprovalExecution(token, id)
      if (res.approval?.execution_status === 'succeeded') {
        setNotice(t('approvals.retrySuccess'))
      } else {
        setNotice(res.error_message || t('approvals.retryFailed'))
      }
      await refresh()
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : t('approvals.retryFailed'))
    } finally {
      setBusyId(null)
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--card)] px-4 sm:px-6">
        <div className="flex items-center gap-5 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[var(--foreground)]">
            {t('approvals.title')}
          </h1>
          <div className="flex items-center gap-5">
            {[
              { id: 'pending', label: t('approvals.filterPending') },
              { id: 'approved', label: t('approvals.filterApproved') },
              { id: 'rejected', label: t('approvals.filterRejected') },
              { id: 'expired', label: t('approvals.filterExpired') },
              { id: '', label: t('approvals.filterAll') },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setStatusFilter(item.id)}
                className={cn(
                  'relative shrink-0 cursor-pointer py-4 text-[13px] font-medium transition-colors',
                  statusFilter === item.id
                    ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        <span className="hidden text-[12px] text-[var(--muted-foreground)] md:inline">{t('approvals.policyHint')}</span>
      </header>

      {notice && (
        <div className="border-b border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-2 text-[13px] text-[var(--foreground)] sm:px-6">
          {notice}
        </div>
      )}

      <div className="flex-1 overflow-y-auto bg-[var(--card)] px-4 py-6 sm:px-8">
        <div className="mx-auto max-w-[820px] rounded-2xl border border-[var(--border)] bg-[var(--card)] px-5 py-2 sm:px-6">
          {approvals.length === 0 ? (
            <div className="py-16 text-center text-[13px] text-[var(--muted-foreground)]">{t('approvals.empty')}</div>
          ) : (
            <div className="divide-y divide-[var(--border)]">
              {approvals.map((app) => (
                <div
                  key={app.id}
                  className="flex flex-col justify-between gap-4 py-4 sm:flex-row sm:items-center"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2 text-[12px] text-[var(--muted-foreground)]">
                      <span
                        className={cn(
                          'h-1.5 w-1.5 rounded-full',
                          app.status === 'approved'
                            ? 'bg-[var(--success)]'
                            : app.status === 'rejected' || app.status === 'expired'
                              ? 'bg-[var(--muted-foreground)]'
                              : 'bg-[var(--warning)]',
                        )}
                      />
                      <span className="font-medium text-[var(--muted-foreground)]">
                        {app.kind === 'approval'
                          ? t('approvals.kindApproval')
                          : t('approvals.kindConfirmation')}
                      </span>
                      <span className="text-[var(--muted-foreground)]/60">·</span>
                      <span className="text-[var(--muted-foreground)]">{formatToolLabel(app.tool_name, locale)}</span>
                      <span className="text-[var(--muted-foreground)]/60">·</span>
                      <span className="text-[var(--muted-foreground)] tabular-nums">{formatTime(app.created_at)}</span>
                      {app.status === 'pending' && app.expires_at && (
                        <>
                          <span className="text-[var(--muted-foreground)]/60">·</span>
                          <span className="text-[var(--warning-foreground)] tabular-nums">
                            {t('approvals.expiresAt', { time: formatTime(app.expires_at) })}
                          </span>
                        </>
                      )}
                      {app.execution_status && (
                        <>
                          <span className="text-[var(--muted-foreground)]/60">·</span>
                          <Badge
                            size="sm"
                            tone={
                              app.execution_status === 'succeeded'
                                ? 'success'
                                : app.execution_status === 'failed'
                                  ? 'danger'
                                  : 'warning'
                            }
                          >
                            {t('approvals.execStatus', { status: formatExecutionStatus(app.execution_status, locale) })}
                          </Badge>
                        </>
                      )}
                    </div>
                    <p className="text-[14px] font-medium text-[var(--foreground)]">{app.summary}</p>
                    {app.execution_error && (
                      <p className="text-[12px] text-[var(--error-foreground)]">{app.execution_error}</p>
                    )}
                  </div>

                  {app.status === 'pending' ? (
                    <div className="flex shrink-0 items-center gap-2">
                      <Button
                        variant="secondary"
                        size="sm"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, false)}
                      >
                        <X className="h-3.5 w-3.5" />
                        {t('approvals.reject')}
                      </Button>
                      <Button
                        variant="primary"
                        size="sm"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, true)}
                      >
                        <Check className="h-3.5 w-3.5" />
                        {t('approvals.approve')}
                      </Button>
                    </div>
                  ) : (
                    <div className="flex shrink-0 items-center gap-2">
                      {app.status === 'approved' && app.execution_status === 'failed' && (
                        <Button
                          variant="danger-outline"
                          size="xs"
                          disabled={busyId === app.id}
                          onClick={() => void handleRetryExecution(app.id)}
                        >
                          <RotateCcw className="h-3.5 w-3.5" />
                          {t('approvals.retryExecution')}
                        </Button>
                      )}
                      <span className="text-[13px] text-[var(--muted-foreground)]">
                        {app.status === 'approved'
                          ? t('approvals.statusApproved')
                          : app.status === 'expired'
                            ? t('approvals.statusExpired')
                            : t('approvals.statusRejected')}
                      </span>
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
