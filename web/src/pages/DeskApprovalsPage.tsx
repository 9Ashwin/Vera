import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { Check, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { ApprovalRecord, Principal } from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

export function DeskApprovalsPage() {
  const { token } = useOutletContext<DeskContext>()
  const { t } = useI18n()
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

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-white">
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-zinc-200/70 bg-white px-6">
        <div className="flex items-center gap-6">
          <h1 className="text-sm font-semibold tracking-tight text-zinc-900">{t('approvals.title')}</h1>
          <div className="flex items-center gap-5">
            {[
              { id: 'pending', label: t('approvals.filterPending') },
              { id: 'approved', label: t('approvals.filterApproved') },
              { id: 'rejected', label: t('approvals.filterRejected') },
              { id: '', label: t('approvals.filterAll') },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setStatusFilter(item.id)}
                className={cn(
                  'relative py-4 text-xs font-medium transition-colors',
                  statusFilter === item.id
                    ? 'text-zinc-950 after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-zinc-900'
                    : 'text-zinc-500 hover:text-zinc-900',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        <span className="text-[11px] text-zinc-400">{t('approvals.policyHint')}</span>
      </header>

      {notice && (
        <div className="border-b border-zinc-200/70 bg-[#FAFAFA] px-6 py-2 text-xs text-zinc-700">
          {notice}
        </div>
      )}

      <div className="flex-1 overflow-y-auto px-8 py-6">
        <div className="mx-auto max-w-[820px]">
          {approvals.length === 0 ? (
            <div className="py-16 text-center text-xs text-zinc-400">{t('approvals.empty')}</div>
          ) : (
            <div className="divide-y divide-zinc-100">
              {approvals.map((app) => (
                <div
                  key={app.id}
                  className="flex flex-col justify-between gap-4 py-4 sm:flex-row sm:items-center"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex items-center gap-2 text-[11px] text-zinc-500">
                      <span
                        className={cn(
                          'h-1.5 w-1.5 rounded-full',
                          app.status === 'approved'
                            ? 'bg-emerald-500'
                            : app.status === 'rejected'
                              ? 'bg-zinc-400'
                              : 'bg-amber-500',
                        )}
                      />
                      <span className="font-medium text-zinc-700">
                        {app.kind === 'approval'
                          ? t('approvals.kindApproval')
                          : t('approvals.kindConfirmation')}
                      </span>
                      <span className="text-zinc-300">·</span>
                      <span className="font-mono text-zinc-400">{app.tool_name}</span>
                      <span className="text-zinc-300">·</span>
                      <span className="tabular-nums text-zinc-400">{formatTime(app.created_at)}</span>
                    </div>
                    <p className="text-sm font-medium text-zinc-900">{app.summary}</p>
                  </div>

                  {app.status === 'pending' ? (
                    <div className="flex shrink-0 items-center gap-2">
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, false)}
                        className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs font-medium text-zinc-600 hover:bg-zinc-100 hover:text-zinc-900 disabled:opacity-40"
                      >
                        <X className="h-3.5 w-3.5" />
                        {t('approvals.reject')}
                      </button>
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, true)}
                        className="inline-flex items-center gap-1 rounded-lg bg-zinc-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                      >
                        <Check className="h-3.5 w-3.5" />
                        {t('approvals.approve')}
                      </button>
                    </div>
                  ) : (
                    <span className="shrink-0 text-xs text-zinc-400">
                      {app.status === 'approved'
                        ? t('approvals.statusApproved')
                        : t('approvals.statusRejected')}
                    </span>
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
