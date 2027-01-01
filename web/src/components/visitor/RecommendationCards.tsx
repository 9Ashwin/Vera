import { useState } from 'react'
import { MessageCircle, ShieldCheck } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { RecommendationPick, RecommendationQuickAction } from '@/lib/types'
import { cn } from '@/components/ui'

function formatPrice(value: number): string {
  return value.toLocaleString(undefined, { maximumFractionDigits: 2 })
}

interface RecommendationCardsProps {
  picks: RecommendationPick[]
  disabled?: boolean
  compact?: boolean
  onAsk: (prompt: string) => void
}

export function RecommendationCards({
  picks,
  disabled = false,
  compact = false,
  onAsk,
}: RecommendationCardsProps) {
  const { t } = useI18n()
  const [localLocked, setLocalLocked] = useState(false)
  if (picks.length === 0) return null
  const locked = disabled || localLocked

  return (
    <div
      className={cn('mt-3 grid gap-2.5', compact ? 'grid-cols-1' : 'sm:grid-cols-2')}
      data-testid="recommendation-cards"
    >
      {picks.map((pick) => {
        const inStock = pick.available > 0
        const prompt = t('visitor.recommendationAskPrompt', {
          name: pick.name,
          sku: pick.sku,
        })
        return (
          <article
            key={pick.sku}
            className="flex min-w-0 flex-col overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--card)] shadow-2xs"
          >
            <div className="flex gap-3 p-3">
              <div className="h-20 w-20 shrink-0 overflow-hidden rounded-xl bg-[var(--accent)]">
                {pick.image_url ? (
                  <img
                    src={pick.image_url}
                    alt={pick.name}
                    className="h-full w-full object-cover"
                    loading="lazy"
                  />
                ) : (
                  <div className="flex h-full w-full items-center justify-center px-1 text-center text-[10.5px] font-medium text-[var(--muted-foreground)]">
                    {pick.sku}
                  </div>
                )}
              </div>
              <div className="min-w-0 flex-1">
                <div className="flex items-start justify-between gap-2">
                  <h4 className="min-w-0 text-[14px] font-semibold leading-snug tracking-[-0.01em] text-[var(--foreground)]">
                    {pick.name}
                  </h4>
                  <span className="shrink-0 text-[14px] font-semibold text-[var(--foreground)] tabular-nums">
                    ¥{formatPrice(pick.price_cny)}
                  </span>
                </div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                  {pick.sku}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11.5px] text-[var(--muted-foreground)]">
                  {pick.warehouse && <span>{pick.warehouse}</span>}
                  <span
                    className={cn(
                      'font-medium',
                      inStock
                        ? 'text-[var(--success-foreground)]'
                        : 'text-[var(--error-foreground)]',
                    )}
                  >
                    {inStock
                      ? t('visitor.recommendationStock', { count: pick.available })
                      : t('visitor.recommendationOutOfStock')}
                  </span>
                </div>
                {pick.subtitle && (
                  <p className="mt-1 line-clamp-2 text-[12px] leading-relaxed text-[var(--muted-foreground)]">
                    {pick.subtitle}
                  </p>
                )}
              </div>
            </div>

            <div className="space-y-1.5 border-t border-[var(--border)] px-3 py-2.5 text-[12.5px] leading-relaxed">
              <div>
                <span className="font-medium text-[var(--foreground)]">
                  {t('visitor.recommendationReasonLabel')}
                </span>{' '}
                <span className="text-[var(--muted-foreground)]">{pick.reason}</span>
              </div>
              <div>
                <span className="font-medium text-[var(--foreground)]">
                  {t('visitor.recommendationTradeoffLabel')}
                </span>{' '}
                <span className="text-[var(--muted-foreground)]">{pick.tradeoff}</span>
              </div>
              {pick.specs && pick.specs.length > 0 && (
                <div className="flex flex-wrap gap-1 pt-0.5">
                  {pick.specs.slice(0, 4).map((spec) => (
                    <span
                      key={spec}
                      className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[11px] text-[var(--muted-foreground)]"
                    >
                      {spec}
                    </span>
                  ))}
                </div>
              )}
              {pick.warranty_policy && (
                <div className="flex items-start gap-1.5 text-[11.5px] text-[var(--muted-foreground)]">
                  <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--success)]" />
                  <span>{pick.warranty_policy}</span>
                </div>
              )}
            </div>

            <div className="mt-auto flex items-center justify-end px-3 pb-3">
              <button
                type="button"
                disabled={locked}
                onClick={() => {
                  if (locked) return
                  setLocalLocked(true)
                  onAsk(prompt)
                }}
                className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-3 text-[12.5px] font-medium text-[var(--primary-foreground)] shadow-xs transition-[filter,transform] hover:brightness-105 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-50"
              >
                <MessageCircle className="h-3.5 w-3.5" />
                <span>{t('visitor.recommendationAskCta')}</span>
              </button>
            </div>
          </article>
        )
      })}
    </div>
  )
}

interface QuickActionChipsProps {
  actions: RecommendationQuickAction[]
  disabled?: boolean
  onAction: (message: string) => void
}

export function QuickActionChips({ actions, disabled = false, onAction }: QuickActionChipsProps) {
  const { t } = useI18n()
  const [localLocked, setLocalLocked] = useState(false)
  if (actions.length === 0) return null
  const locked = disabled || localLocked

  return (
    <div className="mt-2.5 flex flex-wrap items-center gap-1.5" data-testid="quick-action-chips">
      <span className="text-[11.5px] font-medium text-[var(--muted-foreground)]">
        {t('visitor.quickActionsTitle')}
      </span>
      {actions.map((action, idx) => (
        <button
          key={`${action.kind}-${idx}`}
          type="button"
          disabled={locked || !action.message}
          onClick={() => {
            if (locked || !action.message) return
            setLocalLocked(true)
            onAction(action.message)
          }}
          className="cursor-pointer rounded-full border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[12px] font-medium text-[var(--foreground)] transition-colors hover:border-[var(--primary)]/40 hover:text-[var(--primary)] disabled:cursor-not-allowed disabled:opacity-50"
        >
          {action.label}
        </button>
      ))}
    </div>
  )
}
