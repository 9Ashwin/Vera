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
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-slate-200/80 bg-white px-4 sm:px-6">
        <div className="flex items-center gap-5 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[#0F172A]">
            {t('approvals.title')}
          </h1>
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
                  'relative shrink-0 cursor-pointer py-4 text-[13px] font-medium transition-colors',
                  statusFilter === item.id
                    ? 'text-[#0F172A] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[#2563EB]'
                    : 'text-[#64748B] hover:text-[#0F172A]',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>
        <span className="hidden text-[12px] text-[#64748B] md:inline">{t('approvals.policyHint')}</span>
      </header>

      {notice && (
        <div className="border-b border-[#BFDBFE] bg-[#EFF6FF] px-4 py-2 text-[13px] text-[#0F172A] sm:px-6">
          {notice}
        </div>
      )}

      <div className="flex-1 overflow-y-auto bg-white px-4 py-6 sm:px-8">
        <div className="mx-auto max-w-[820px] rounded-2xl border border-slate-200/80 bg-white px-5 py-2 sm:px-6">
          {approvals.length === 0 ? (
            <div className="py-16 text-center text-[13px] text-[#64748B]">{t('approvals.empty')}</div>
          ) : (
            <div className="divide-y divide-slate-200/80">
              {approvals.map((app) => (
                <div
                  key={app.id}
                  className="flex flex-col justify-between gap-4 py-4 sm:flex-row sm:items-center"
                >
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2 text-[12px] text-[#64748B]">
                      <span
                        className={cn(
                          'h-1.5 w-1.5 rounded-full',
                          app.status === 'approved'
                            ? 'bg-emerald-500'
                            : app.status === 'rejected'
                              ? 'bg-slate-400'
                              : 'bg-amber-500',
                        )}
                      />
                      <span className="font-medium text-[#475569]">
                        {app.kind === 'approval'
                          ? t('approvals.kindApproval')
                          : t('approvals.kindConfirmation')}
                      </span>
                      <span className="text-slate-300">·</span>
                      <span className="font-mono text-[#64748B]">{app.tool_name}</span>
                      <span className="text-slate-300">·</span>
                      <span className="text-[#64748B] tabular-nums">{formatTime(app.created_at)}</span>
                    </div>
                    <p className="text-[14px] font-medium text-[#0F172A]">{app.summary}</p>
                  </div>

                  {app.status === 'pending' ? (
                    <div className="flex shrink-0 items-center gap-2">
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, false)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-[13px] font-medium text-[#475569] shadow-2xs transition-colors hover:bg-[#F8FAFC] hover:text-[#0F172A] disabled:opacity-40"
                      >
                        <X className="h-3.5 w-3.5" />
                        {t('approvals.reject')}
                      </button>
                      <button
                        type="button"
                        disabled={busyId === app.id}
                        onClick={() => void handleDecide(app.id, true)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:bg-[#1E293B] disabled:opacity-40"
                      >
                        <Check className="h-3.5 w-3.5" />
                        {t('approvals.approve')}
                      </button>
                    </div>
                  ) : (
                    <span className="shrink-0 text-[13px] text-[#64748B]">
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
