import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { Check, RotateCcw, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatExecutionStatus, formatToolLabel } from '@/lib/labels'
import type { ApprovalRecord, Principal } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskApprovalsPage() {
  const { token } = useOutletContext<DeskContext>()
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
                            ? 'bg-emerald-500'
                            : app.status === 'rejected' || app.status === 'expired'
                              ? 'bg-slate-400'
                              : 'bg-amber-500',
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
                          <span className="text-amber-700 tabular-nums">
                            {t('approvals.expiresAt', { time: formatTime(app.expires_at) })}
                          </span>
                        </>
                      )}
                      {app.execution_status && (
                        <>
                          <span className="text-[var(--muted-foreground)]/60">·</span>
                          <span
                            className={cn(
                              'rounded px-1.5 py-0.5 text-[11px] font-medium',
                              app.execution_status === 'succeeded'
                                ? 'bg-emerald-50 text-emerald-700'
                                : app.execution_status === 'failed'
                                  ? 'bg-rose-50 text-rose-700'
                                  : 'bg-amber-50 text-amber-700',
                            )}
                          >
                            {t('approvals.execStatus', { status: formatExecutionStatus(app.execution_status, locale) })}
                          </span>
                        </>
                      )}
                    </div>
                    <p className="text-[14px] font-medium text-[var(--foreground)]">{app.summary}</p>
                    {app.execution_error && (
                      <p className="text-[12px] text-rose-700">{app.execution_error}</p>
                    )}
                  </div>

                  {app.status === 'pending' ? (
                    <div className="flex shrink-0 items-center gap-2">
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, false)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-[13px] font-medium text-[var(--muted-foreground)] shadow-2xs transition-colors hover:bg-[var(--secondary)] hover:text-[var(--foreground)] disabled:opacity-40"
                      >
                        <X className="h-3.5 w-3.5" />
                        {t('approvals.reject')}
                      </button>
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, true)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-40"
                      >
                        <Check className="h-3.5 w-3.5" />
                        {t('approvals.approve')}
                      </button>
                    </div>
                  ) : (
                    <div className="flex shrink-0 items-center gap-2">
                      {app.status === 'approved' && app.execution_status === 'failed' && (
                        <button
                          type="button"
                          disabled={busyId === app.id}
                          onClick={() => void handleRetryExecution(app.id)}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-rose-200 bg-rose-50 px-3 py-1.5 text-[12px] font-medium text-rose-700 transition-colors hover:bg-rose-100 disabled:opacity-40"
                        >
                          <RotateCcw className="h-3.5 w-3.5" />
                          {t('approvals.retryExecution')}
                        </button>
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
