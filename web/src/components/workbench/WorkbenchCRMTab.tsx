import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Activity, ClipboardList, Eye, EyeOff, MapPin, Package, Phone, ShieldAlert } from 'lucide-react'
import { useI18n } from '@/i18n'
import {
  formatCouponRestoreLabel,
  type RichCRMProfileResponse,
  type RichOrderCard,
} from '@/lib/commerceTypes'
import { revealConversationCRMPII } from '@/lib/crmApi'
import type { VisitorInsightsBundle, VisitorMemory } from '@/lib/types'
import { cn, formatTime } from '@vera/ui'
import { OrderCard } from '@/components/OrderCard'
import { WorkbenchMemorySection } from '@/components/workbench/WorkbenchMemorySection'
import { ticketStatusLabel } from '@/components/workbench/workbenchLabels'

interface WorkbenchCRMTabProps {
  token: string
  activeId: string
  crm: RichCRMProfileResponse | null
  insights: VisitorInsightsBundle | null
  memories: VisitorMemory[]
  pendingMemories: VisitorMemory[]
  visitorMemoryEnabled: boolean
  onToggleVisitorMemoryEnabled: (checked: boolean) => Promise<void>
  onRefreshDetail: (convId: string) => Promise<void>
}

export function WorkbenchCRMTab({
  token,
  activeId,
  crm,
  insights,
  memories,
  pendingMemories,
  visitorMemoryEnabled,
  onToggleVisitorMemoryEnabled,
  onRefreshDetail,
}: WorkbenchCRMTabProps) {
  const { locale, t } = useI18n()
  const [showAllTickets, setShowAllTickets] = useState(false)
  const [showAllOrders, setShowAllOrders] = useState(false)
  const [revealedPhone, setRevealedPhone] = useState<string | null>(null)
  const [revealedAddrs, setRevealedAddrs] = useState<Record<string, string>>({})
  const [revealingKey, setRevealingKey] = useState<string | null>(null)
  const [revealError, setRevealError] = useState<string | null>(null)
  const timersRef = useRef<Record<string, number>>({})

  const clearAllRevealTimers = () => {
    for (const timer of Object.values(timersRef.current)) {
      window.clearTimeout(timer)
    }
    timersRef.current = {}
  }

  // Immediately clear any revealed plaintext PII and active remask timers when conversation changes or drawer unmounts.
  useEffect(() => {
    clearAllRevealTimers()
    setShowAllTickets(false)
    setShowAllOrders(false)
    setRevealedPhone(null)
    setRevealedAddrs({})
    setRevealError(null)
    return () => {
      clearAllRevealTimers()
    }
  }, [activeId])

  if (!crm) {
    return (
      <p className="py-10 text-center text-xs text-[var(--muted-foreground)]">
        {t('wb.crmSelectPrompt')}
      </p>
    )
  }

  const canReveal = Boolean(token && activeId && crm.pii_masking?.can_reveal !== false)
  const visibleOrders = showAllOrders ? (crm.orders ?? []) : (crm.orders ?? []).slice(0, 2)
  const visibleTickets = showAllTickets ? (crm.tickets ?? []) : (crm.tickets ?? []).slice(0, 2)

  const scheduleRemask = (key: string, seconds: number, onExpire: () => void) => {
    if (timersRef.current[key]) {
      window.clearTimeout(timersRef.current[key])
    }
    const ms = Math.max(5, seconds || 60) * 1000
    timersRef.current[key] = window.setTimeout(() => {
      delete timersRef.current[key]
      onExpire()
    }, ms)
  }

  const handleTogglePhone = async () => {
    if (revealedPhone !== null) {
      if (timersRef.current.phone) {
        window.clearTimeout(timersRef.current.phone)
        delete timersRef.current.phone
      }
      setRevealedPhone(null)
      return
    }
    if (!canReveal) return
    setRevealingKey('phone')
    setRevealError(null)
    try {
      const resp = await revealConversationCRMPII(token, activeId, {
        field: 'phone',
        reason: 'operator_crm_inspection',
      })
      setRevealedPhone(resp.value)
      scheduleRemask('phone', resp.expires_in_seconds, () => setRevealedPhone(null))
    } catch (err: unknown) {
      setRevealError(err instanceof Error ? err.message : t('wb.piiRevealFailed'))
    } finally {
      setRevealingKey(null)
    }
  }

  const handleToggleOrderAddr = async (ord: RichOrderCard) => {
    const key = `addr:${ord.order_id}`
    if (revealedAddrs[ord.order_id]) {
      if (timersRef.current[key]) {
        window.clearTimeout(timersRef.current[key])
        delete timersRef.current[key]
      }
      setRevealedAddrs((prev) => {
        const next = { ...prev }
        delete next[ord.order_id]
        return next
      })
      return
    }
    if (!canReveal) return
    setRevealingKey(key)
    setRevealError(null)
    try {
      const resp = await revealConversationCRMPII(token, activeId, {
        field: 'shipping_address',
        order_id: ord.order_id,
        reason: 'operator_crm_inspection',
      })
      setRevealedAddrs((prev) => ({ ...prev, [ord.order_id]: resp.value }))
      scheduleRemask(key, resp.expires_in_seconds, () => {
        setRevealedAddrs((prev) => {
          const next = { ...prev }
          delete next[ord.order_id]
          return next
        })
      })
    } catch (err: unknown) {
      setRevealError(err instanceof Error ? err.message : t('wb.piiRevealFailed'))
    } finally {
      setRevealingKey(null)
    }
  }

  return (
    <div className="divide-y divide-[var(--border)]">
      {/* Customer Summary — flat hairline section */}
      <div className="pb-4">
        <div className="flex items-center justify-between gap-2">
          <span className="text-sm font-semibold text-[var(--foreground)]">
            {crm.visitor.display_name || crm.visitor.external_id}
          </span>
          <span className="inline-flex items-center gap-1 text-[11px] font-medium text-[var(--warning-foreground)]">
            <span className="h-1.5 w-1.5 rounded-full bg-[var(--warning)]" />
            {crm.visitor.tier.includes('VIP')
              ? t('wb.crmTierVip')
              : crm.visitor.tier === '普通会员'
                ? t('wb.crmTierStandard')
                : crm.visitor.tier}
          </span>
        </div>
        <div className="mt-1 text-[11.5px] text-[var(--muted-foreground)]">
          {crm.visitor.external_id} ·{' '}
          {t('wb.crmHistoryCount', { count: crm.visitor.conversation_count })}
        </div>

        {crm.visitor.phone_masked && (
          <div className="mt-2 flex items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-[11.5px]">
            <span className="flex min-w-0 items-center gap-1.5 text-[var(--foreground)]">
              <Phone className="h-3 w-3 shrink-0 text-[var(--muted-foreground)]" />
              <span className="truncate font-mono">
                {revealedPhone ?? crm.visitor.phone_masked}
              </span>
            </span>
            {canReveal && (
              <button
                type="button"
                disabled={revealingKey === 'phone'}
                onClick={() => void handleTogglePhone()}
                className="inline-flex shrink-0 cursor-pointer items-center gap-1 text-[11px] font-medium text-[var(--primary)] hover:underline disabled:opacity-50"
              >
                {revealedPhone !== null ? (
                  <>
                    <EyeOff className="h-3 w-3" />
                    {t('wb.piiHide')}
                  </>
                ) : (
                  <>
                    <Eye className="h-3 w-3" />
                    {t('wb.piiReveal')}
                  </>
                )}
              </button>
            )}
          </div>
        )}

        {revealError && (
          <div className="mt-1.5 flex items-center gap-1 text-[11px] text-[var(--error-foreground)]">
            <ShieldAlert className="h-3 w-3 shrink-0" />
            <span>{revealError}</span>
          </div>
        )}

        {crm.visitor.tags.length > 0 && (
          <div className="mt-2 flex flex-wrap gap-x-2.5 gap-y-1 text-[11.5px] text-[var(--muted-foreground)]">
            {crm.visitor.tags.map((tag) => (
              <span key={tag}>
                {tag === '线上访客'
                  ? t('wb.crmTagOnline')
                  : tag === '高价值订单'
                    ? t('wb.crmTagHighValue')
                    : tag}
              </span>
            ))}
          </div>
        )}
      </div>

      {/* Real-Time Emotion & Intent Insights + Storefront Activity Trail */}
      {(insights?.insight || (insights?.activities?.length ?? 0) > 0) && (
        <div className="space-y-3 py-4">
          {insights?.insight && (
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
                  <Activity className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  {t('wb.insightsTitle')}
                </h4>
                <span
                  className={cn(
                    'inline-flex items-center gap-1 text-[11px] font-medium tabular-nums',
                    insights.insight.emotion_score <= 2
                      ? 'text-[var(--error-foreground)]'
                      : insights.insight.emotion_score >= 4
                        ? 'text-[var(--success-foreground)]'
                        : 'text-[var(--muted-foreground)]',
                  )}
                >
                  <span
                    className={cn(
                      'h-1.5 w-1.5 rounded-full',
                      insights.insight.emotion_score <= 2
                        ? 'bg-[var(--error)]'
                        : insights.insight.emotion_score >= 4
                          ? 'bg-[var(--success)]'
                          : 'bg-[var(--muted-foreground)]',
                    )}
                  />
                  {t('wb.insightEmotion')} {insights.insight.emotion_score}/5
                </span>
              </div>
              <div className="flex items-center gap-2 text-[11.5px]">
                <span className="text-[var(--muted-foreground)]">{t('wb.insightIntent')}</span>
                <span className="font-medium text-[var(--foreground)]">
                  {insights.insight.intent === 'complaint'
                    ? t('wb.intentComplaint')
                    : insights.insight.intent === 'refund'
                      ? t('wb.intentRefund')
                      : insights.insight.intent === 'shipping'
                        ? t('wb.intentShipping')
                        : insights.insight.intent === 'invoice'
                          ? t('wb.intentInvoice')
                          : insights.insight.intent === 'purchase'
                            ? t('wb.intentPurchase')
                            : t('wb.intentInquiry')}
                </span>
              </div>
              <p className="border-l-2 border-[var(--border)] pl-2.5 text-[12px] leading-relaxed text-[var(--muted-foreground)]">
                {insights.insight.summary}
              </p>
            </div>
          )}

          <div className="space-y-1.5">
            <h4 className="text-[11.5px] font-medium text-[var(--muted-foreground)]">
              {t('wb.activitiesTitle')} ({insights?.activities?.length ?? 0})
            </h4>
            {(insights?.activities?.length ?? 0) === 0 ? (
              <p className="text-[11.5px] text-[var(--muted-foreground)]">
                {t('wb.activitiesEmpty')}
              </p>
            ) : (
              <div className="divide-y divide-[var(--border)]">
                {(insights?.activities ?? []).slice(0, 6).map((act) => (
                  <div key={act.id} className="py-1.5 text-[11.5px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium text-[var(--foreground)]">
                        {act.title}
                      </span>
                      <span className="shrink-0 text-[10.5px] text-[var(--muted-foreground)] tabular-nums">
                        {formatTime(act.created_at)}
                      </span>
                    </div>
                    {act.page_url && (
                      <div className="truncate text-[10.5px] text-[var(--muted-foreground)]">
                        {act.page_url}
                      </div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}

      {/* Cross-session Visitor Long-Term Memory */}
      <WorkbenchMemorySection
        token={token}
        activeId={activeId}
        memories={memories}
        pendingMemories={pendingMemories}
        visitorMemoryEnabled={visitorMemoryEnabled}
        onToggleVisitorMemoryEnabled={onToggleVisitorMemoryEnabled}
        onRefreshDetail={onRefreshDetail}
      />

      {/* Customer Orders + Audited Address Reveal + Channel Breakdown */}
      <div className="py-4">
        <div className="mb-2.5 flex items-center justify-between">
          <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
            <Package className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
            {t('wb.recentOrders')} ({crm.orders?.length ?? 0})
          </h4>
          {(crm.orders?.length ?? 0) > 2 && (
            <button
              type="button"
              onClick={() => setShowAllOrders((v) => !v)}
              className="cursor-pointer text-[11.5px] font-medium text-[var(--primary)] hover:underline"
            >
              {showAllOrders ? t('wb.collapse') : t('wb.crmExpandAll')}
            </button>
          )}
        </div>
        <div className="space-y-2.5">
          {visibleOrders.length ? (
            visibleOrders.map((ord) => {
              const richOrd = ord as RichOrderCard
              const revealedAddr = revealedAddrs[richOrd.order_id]
              const rf = richOrd.refund_breakdown
              return (
                <div key={richOrd.order_id} className="space-y-1.5">
                  <OrderCard order={richOrd} compact />
                  {(richOrd.shipping_address || rf) && (
                    <div className="space-y-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-[11px] text-[var(--muted-foreground)]">
                      {richOrd.shipping_address && (
                        <div className="flex items-start justify-between gap-2">
                          <span className="flex min-w-0 items-start gap-1">
                            <MapPin className="mt-0.5 h-3 w-3 shrink-0" />
                            <span className="break-all text-[var(--foreground)]/85">
                              {revealedAddr ?? richOrd.shipping_address}
                            </span>
                          </span>
                          {canReveal && (
                            <button
                              type="button"
                              disabled={revealingKey === `addr:${richOrd.order_id}`}
                              onClick={() => void handleToggleOrderAddr(richOrd)}
                              className="inline-flex shrink-0 cursor-pointer items-center gap-0.5 font-medium text-[var(--primary)] hover:underline disabled:opacity-50"
                            >
                              {revealedAddr ? <EyeOff className="h-3 w-3" /> : <Eye className="h-3 w-3" />}
                              {revealedAddr ? t('wb.piiHide') : t('wb.piiReveal')}
                            </button>
                          )}
                        </div>
                      )}
                      {rf && (
                        <div className="border-t border-[var(--border)] pt-1 text-[10.5px] tabular-nums">
                          {t('wb.refundLedgerSummary', {
                            cash: rf.cash_refund_cny.toFixed(2),
                            balance: rf.balance_refund_cny.toFixed(2),
                            coupon: formatCouponRestoreLabel(rf.coupon_restore_status, locale),
                          })}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              )
            })
          ) : (
            <p className="text-[11.5px] text-[var(--muted-foreground)]">
              {t('wb.crmNoOrders')}
            </p>
          )}
        </div>
      </div>

      {/* Linked Tickets */}
      <div className="pt-4">
        <div className="mb-2 flex items-center justify-between">
          <h4 className="flex items-center gap-1.5 text-xs font-medium text-[var(--foreground)]">
            <ClipboardList className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
            {t('wb.linkedTickets')} ({crm.tickets?.length ?? 0})
          </h4>
          <Link to="/desk/tickets" className="text-[11.5px] font-medium text-[var(--primary)] hover:underline">
            {t('wb.ticketCenter')}
          </Link>
        </div>
        <div className="divide-y divide-[var(--border)]">
          {visibleTickets.length ? (
            <>
              {visibleTickets.map((tk) => (
                <Link
                  key={tk.id}
                  to="/desk/tickets"
                  className="flex items-center justify-between gap-2 py-2 text-xs transition-colors hover:text-[var(--primary)]"
                >
                  <span className="truncate text-[var(--foreground)]">{tk.title}</span>
                  <span className="shrink-0 text-[11px] text-[var(--muted-foreground)]">
                    {ticketStatusLabel(tk.status, locale)}
                  </span>
                </Link>
              ))}
              {(crm.tickets?.length ?? 0) > 2 && (
                <button
                  type="button"
                  onClick={() => setShowAllTickets((v) => !v)}
                  className="w-full cursor-pointer pt-2 text-center text-[11.5px] font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)]"
                >
                  {showAllTickets
                    ? t('wb.crmCollapseTickets')
                    : t('wb.crmMoreTickets', { count: (crm.tickets?.length ?? 0) - 2 })}
                </button>
              )}
            </>
          ) : (
            <p className="text-[11.5px] text-[var(--muted-foreground)]">
              {t('wb.crmNoTickets')}
            </p>
          )}
        </div>
      </div>
    </div>
  )
}
