import { useState } from 'react'
import { FileText, MessageSquare, RotateCcw, ShieldAlert, Truck, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/components/ui'

export type PolicyTabId = 'returns' | 'shipping' | 'damage' | 'invoice'

interface StorefrontPolicyModalProps {
  open: boolean
  onClose: () => void
  onAskPolicy: (prompt: string) => void
}

export function StorefrontPolicyModal({ open, onClose, onAskPolicy }: StorefrontPolicyModalProps) {
  const { t } = useI18n()
  const [activeTab, setActiveTab] = useState<PolicyTabId>('returns')

  if (!open) return null

  const tabs: Array<{
    id: PolicyTabId
    label: string
    icon: React.ReactNode
    title: string
    summary: string
    points: string[]
    prompt: string
  }> = [
    {
      id: 'returns',
      label: t('storefront.policyTabReturns'),
      icon: <RotateCcw className="h-3.5 w-3.5" />,
      title: t('storefront.policyReturnsTitle'),
      summary: t('storefront.policyReturnsSummary'),
      points: [
        t('storefront.policyReturnsPoint1'),
        t('storefront.policyReturnsPoint2'),
        t('storefront.policyReturnsPoint3'),
        t('storefront.policyReturnsPoint4'),
      ],
      prompt: t('storefront.policyReturnsPrompt'),
    },
    {
      id: 'shipping',
      label: t('storefront.policyTabShipping'),
      icon: <Truck className="h-3.5 w-3.5" />,
      title: t('storefront.policyShippingTitle'),
      summary: t('storefront.policyShippingSummary'),
      points: [
        t('storefront.policyShippingPoint1'),
        t('storefront.policyShippingPoint2'),
        t('storefront.policyShippingPoint3'),
      ],
      prompt: t('storefront.policyShippingPrompt'),
    },
    {
      id: 'damage',
      label: t('storefront.policyTabDamage'),
      icon: <ShieldAlert className="h-3.5 w-3.5" />,
      title: t('storefront.policyDamageTitle'),
      summary: t('storefront.policyDamageSummary'),
      points: [
        t('storefront.policyDamagePoint1'),
        t('storefront.policyDamagePoint2'),
        t('storefront.policyDamagePoint3'),
      ],
      prompt: t('storefront.policyDamagePrompt'),
    },
    {
      id: 'invoice',
      label: t('storefront.policyTabInvoice'),
      icon: <FileText className="h-3.5 w-3.5" />,
      title: t('storefront.policyInvoiceTitle'),
      summary: t('storefront.policyInvoiceSummary'),
      points: [
        t('storefront.policyInvoicePoint1'),
        t('storefront.policyInvoicePoint2'),
        t('storefront.policyInvoicePoint3'),
      ],
      prompt: t('storefront.policyInvoicePrompt'),
    },
  ]

  const current = tabs.find((x) => x.id === activeTab) ?? tabs[0]

  return (
    <div
      className="vera-backdrop fixed inset-0 z-50 flex items-end justify-center p-0 sm:items-center sm:p-4"
      onClick={onClose}
    >
      <div
        className="max-h-[90vh] w-full max-w-xl overflow-y-auto rounded-t-2xl border border-[var(--border)] bg-[var(--card)] p-6 shadow-[0_24px_60px_-16px_rgba(15,23,42,0.22)] sm:rounded-2xl dark:shadow-[0_24px_60px_-16px_rgba(0,0,0,0.55)]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div>
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {t('storefront.policyModalTitle')}
            </h2>
            <p className="mt-1 text-[13.5px] text-[var(--muted-foreground)]">
              {t('storefront.policyModalSubtitle')}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div
          role="tablist"
          aria-label={t('storefront.policyModalTitle')}
          className="mt-4 flex flex-wrap gap-1 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5"
        >
          {tabs.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={activeTab === tab.id}
              onClick={() => setActiveTab(tab.id)}
              className={cn(
                'inline-flex h-8 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-md px-2.5 text-[12.5px] font-medium whitespace-nowrap transition-colors',
                activeTab === tab.id
                  ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                  : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
              )}
            >
              {tab.icon}
              <span>{tab.label}</span>
            </button>
          ))}
        </div>

        <div className="mt-5 rounded-xl border border-[var(--border)] bg-[var(--background)] p-4">
          <h3 className="text-[15.5px] font-semibold text-[var(--foreground)]">{current.title}</h3>
          <p className="mt-1.5 text-[13.5px] leading-relaxed text-[var(--muted-foreground)]">
            {current.summary}
          </p>
          <ul className="mt-3.5 space-y-2 border-t border-[var(--border)] pt-3.5 text-[13.5px] leading-relaxed text-[var(--foreground)]">
            {current.points.map((pt) => (
              <li key={pt} className="flex items-start gap-2">
                <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--primary)]" />
                <span>{pt}</span>
              </li>
            ))}
          </ul>
        </div>

        <div className="mt-5 flex flex-wrap items-center justify-between gap-3">
          <span className="text-[12.5px] text-[var(--muted-foreground)]">
            {t('storefront.policyKbSyncHint')}
          </span>
          <button
            type="button"
            onClick={() => {
              const p = current.prompt
              onClose()
              onAskPolicy(p)
            }}
            className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 text-[13px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
          >
            <MessageSquare className="h-3.5 w-3.5" />
            <span>{t('storefront.policyAskCta')}</span>
          </button>
        </div>
      </div>
    </div>
  )
}
