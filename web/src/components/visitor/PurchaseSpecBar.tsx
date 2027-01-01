import { useEffect, useMemo, useState } from 'react'
import { Pencil, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { PurchaseSpecSummary } from '@/lib/types'

function formatAmount(value: number): string {
  return String(Math.round(value * 100) / 100)
}

function roundUpRelaxAmount(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 500
  const step = value >= 1000 ? 100 : 50
  return Math.ceil(value / step - 1e-9) * step
}

function hasBudgetFields(spec: PurchaseSpecSummary): boolean {
  return (
    spec.min_price_cny != null ||
    spec.max_price_cny != null ||
    spec.min_total_cny != null ||
    spec.max_total_cny != null ||
    spec.target_total_cny != null
  )
}

interface Chip {
  id: string
  label: string
  removeMessage?: string
  editMessage?: string
  editLabel?: string
}

interface PurchaseSpecBarProps {
  spec: PurchaseSpecSummary | null | undefined
  disabled?: boolean
  onSend: (message: string) => void
}

export function PurchaseSpecBar({ spec, disabled = false, onSend }: PurchaseSpecBarProps) {
  const { t } = useI18n()
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!disabled) return
    setBusy(false)
  }, [disabled])

  const chips = useMemo<Chip[]>(() => {
    if (!spec) return []
    const out: Chip[] = []
    if (spec.keyword && spec.keyword.trim() !== '') {
      out.push({
        id: 'keyword',
        label: spec.keyword.trim(),
        removeMessage: t('visitor.purchaseSpec.removeKeywordMessage'),
      })
    }
    if (hasBudgetFields(spec)) {
      let label = ''
      if (spec.min_total_cny != null && spec.max_total_cny != null) {
        label = `¥${formatAmount(spec.min_total_cny)}–${formatAmount(spec.max_total_cny)}`
      } else if (spec.target_total_cny != null) {
        label = t('visitor.purchaseSpec.aroundBudget', {
          amount: formatAmount(spec.target_total_cny),
        })
      } else if (spec.max_total_cny != null) {
        label = t('visitor.purchaseSpec.underBudget', {
          amount: formatAmount(spec.max_total_cny),
        })
      } else if (spec.min_price_cny != null && spec.max_price_cny != null) {
        label = `¥${formatAmount(spec.min_price_cny)}–${formatAmount(spec.max_price_cny)}`
      } else if (spec.max_price_cny != null) {
        label = t('visitor.purchaseSpec.underBudget', {
          amount: formatAmount(spec.max_price_cny),
        })
      } else if (spec.min_price_cny != null) {
        label = t('visitor.purchaseSpec.fromBudget', {
          amount: formatAmount(spec.min_price_cny),
        })
      }
      if (label !== '') {
        let base = 500
        let around = false
        if (spec.max_total_cny != null) {
          base = spec.max_total_cny
        } else if (spec.target_total_cny != null) {
          base = spec.target_total_cny
          around = true
        } else if (spec.max_price_cny != null) {
          base = spec.max_price_cny
        } else if (spec.min_total_cny != null) {
          base = spec.min_total_cny
        }
        const suggested = formatAmount(roundUpRelaxAmount(base * 1.5))
        out.push({
          id: 'budget',
          label,
          removeMessage: t('visitor.purchaseSpec.removeBudgetMessage'),
          editMessage: around
            ? t('visitor.purchaseSpec.editAroundBudgetMessage', { amount: suggested })
            : t('visitor.purchaseSpec.editBudgetMessage', { amount: suggested }),
          editLabel: t('visitor.purchaseSpec.editBudgetLabel'),
        })
      }
    }
    if (spec.use_cases && spec.use_cases.length > 0) {
      out.push({
        id: 'use_cases',
        label: spec.use_cases.join(' · '),
        removeMessage: t('visitor.purchaseSpec.removeUseCasesMessage'),
      })
    }
    if (spec.min_available != null && spec.min_available > 1) {
      out.push({
        id: 'min_available',
        label: t('visitor.purchaseSpec.minAvailable', { count: spec.min_available }),
        removeMessage: t('visitor.purchaseSpec.reduceMinAvailableMessage'),
      })
    }
    if (spec.excluded_brands && spec.excluded_brands.length > 0) {
      out.push({
        id: 'excluded_brands',
        label: t('visitor.purchaseSpec.excludedBrands', {
          brands: spec.excluded_brands.join(', '),
        }),
        removeMessage: t('visitor.purchaseSpec.removeExcludedBrandsMessage'),
      })
    }
    if (spec.preferred_brands && spec.preferred_brands.length > 0) {
      out.push({
        id: 'preferred_brands',
        label: t('visitor.purchaseSpec.preferredBrands', {
          brands: spec.preferred_brands.join(', '),
        }),
        removeMessage: t('visitor.purchaseSpec.removePreferredBrandsMessage'),
      })
    }
    return out
  }, [spec, t])

  if (chips.length === 0) return null
  const locked = disabled || busy
  const trigger = (message: string) => {
    if (locked || !message) return
    setBusy(true)
    onSend(message)
  }

  return (
    <div
      className="shrink-0 border-b border-[var(--border)] bg-[var(--card)]/85 px-3 py-2 backdrop-blur"
      data-testid="purchase-spec-bar"
    >
      <div className="mx-auto flex w-full max-w-[46rem] items-start gap-2">
        <span className="mt-1 shrink-0 text-[11.5px] font-medium text-[var(--muted-foreground)]">
          {t('visitor.purchaseSpec.title')}
        </span>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
          {chips.map((chip) => (
            <span
              key={chip.id}
              className="inline-flex max-w-full items-center gap-0.5 rounded-full border border-[var(--border)] bg-[var(--background)] py-1 pl-2.5 pr-1 text-[12px] font-medium text-[var(--foreground)]"
            >
              <span className="truncate">{chip.label}</span>
              {chip.editMessage && (
                <button
                  type="button"
                  disabled={locked}
                  onClick={() => trigger(chip.editMessage ?? '')}
                  title={chip.editLabel}
                  aria-label={chip.editLabel}
                  className="inline-flex h-4.5 w-4.5 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Pencil className="h-3 w-3" />
                </button>
              )}
              {chip.removeMessage && (
                <button
                  type="button"
                  disabled={locked}
                  onClick={() => trigger(chip.removeMessage ?? '')}
                  title={t('visitor.purchaseSpec.removeConstraintAria', { label: chip.label })}
                  aria-label={t('visitor.purchaseSpec.removeConstraintAria', { label: chip.label })}
                  className="inline-flex h-4.5 w-4.5 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
