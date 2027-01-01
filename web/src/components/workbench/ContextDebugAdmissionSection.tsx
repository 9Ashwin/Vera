import { useState, type FormEvent } from 'react'
import { ChevronDown, Loader2 } from 'lucide-react'
import { useI18n, type MessageKey } from '@/i18n'
import { cn } from '@vera/ui'
import { OPS_TOOLS_ENABLED } from '@/lib/opsTools'
import type { ContextDebugAdmission } from '@/lib/api/contextDebugApi'

interface ContextDebugAdmissionSectionProps {
  admission: ContextDebugAdmission
  budgetInput: string
  budgetError: string
  loading: boolean
  onBudgetInputChange: (value: string) => void
  onApply: () => void
}

const stepActionKeys: Record<string, MessageKey> = {
  drop_oldest_messages: 'workbench.contextDebug.stepDropOldestMessages',
  drop_lowest_citations: 'workbench.contextDebug.stepDropLowestCitations',
  drop_oldest_tool_steps: 'workbench.contextDebug.stepDropOldestToolSteps',
  overflow: 'workbench.contextDebug.stepOverflow',
}

const overflowBarClass = 'bg-[var(--error)]'
const fitsBarClass = 'bg-[var(--primary)]'

export function ContextDebugAdmissionSection({
  admission,
  budgetInput,
  budgetError,
  loading,
  onBudgetInputChange,
  onApply,
}: ContextDebugAdmissionSectionProps) {
  const { t } = useI18n()
  // Diagnostic simulation is collapsed by default for regular users; ops tooling opens it expanded.
  const [expanded, setExpanded] = useState(OPS_TOOLS_ENABLED)
  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    onApply()
  }
  const usagePct =
    admission.budget_tokens > 0
      ? Math.min(100, (admission.tokens_after / admission.budget_tokens) * 100)
      : 0
  const budgetSourceLabel =
    admission.budget_source === 'query'
      ? t('workbench.contextDebug.budgetSourceQuery')
      : t('workbench.contextDebug.budgetSourceDefault')

  const groups = [
    {
      key: 'messages',
      label: t('workbench.contextDebug.keptMessages'),
      droppedLabel: t('workbench.contextDebug.droppedMessages'),
      kept: admission.kept_messages,
      dropped: admission.dropped_messages,
    },
    {
      key: 'citations',
      label: t('workbench.contextDebug.keptCitations'),
      droppedLabel: t('workbench.contextDebug.droppedCitations'),
      kept: admission.kept_citations,
      dropped: admission.dropped_citations,
    },
    {
      key: 'tools',
      label: t('workbench.contextDebug.keptToolSteps'),
      droppedLabel: t('workbench.contextDebug.droppedToolSteps'),
      kept: admission.kept_tool_steps,
      dropped: admission.dropped_tool_steps,
    },
  ]

  return (
    <details
      className="group rounded-xl border border-[var(--border)] bg-[var(--card)]"
      open={expanded}
      onToggle={(event) => setExpanded(event.currentTarget.open)}
    >
      <summary className="flex cursor-pointer list-none flex-wrap items-center justify-between gap-2 p-3 [&::-webkit-details-marker]:hidden">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[11px] font-semibold uppercase tracking-wide text-[var(--muted-foreground)]">
              {t('workbench.contextDebug.admissionTitle')}
            </span>
            <span className="rounded-md bg-[var(--secondary)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--muted-foreground)]">
              {t('workbench.contextDebug.admissionDiagnosticTag')}
            </span>
          </div>
          <div className="mt-0.5 text-[10.5px] text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.admissionSimulationNote')}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <span
            className={cn(
              'rounded-md px-1.5 py-0.5 text-[10px] font-semibold',
              admission.fits
                ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                : 'bg-[var(--error-surface)] text-[var(--error-foreground)]',
            )}
          >
            {admission.fits
              ? t('workbench.contextDebug.admissionFits')
              : t('workbench.contextDebug.admissionOverflow')}
          </span>
          <ChevronDown className="h-3.5 w-3.5 text-[var(--muted-foreground)] transition-transform group-open:rotate-180" />
        </div>
      </summary>

      <div className="border-t border-[var(--border)] p-3">
      <form onSubmit={handleSubmit} className="flex flex-wrap items-end gap-2">
        <label className="flex min-w-0 flex-col gap-1">
          <span className="text-[10.5px] font-medium text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.budgetLabel')}
          </span>
          <input
            type="number"
            min={1000}
            max={128000}
            step={100}
            value={budgetInput}
            onChange={(event) => onBudgetInputChange(event.target.value)}
            className="h-8 w-32 rounded-lg border border-[var(--input)] bg-[var(--card)] px-2.5 text-xs tabular-nums text-[var(--foreground)] outline-none focus:border-[var(--primary)]"
          />
        </label>
        <button
          type="submit"
          disabled={loading}
          className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
        >
          {loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t('workbench.contextDebug.applyBudget')}
        </button>
        <div className="ml-auto flex flex-wrap items-center gap-2 text-[10.5px] text-[var(--muted-foreground)]">
          <span>
            {t('workbench.contextDebug.policy')}:{' '}
            {admission.policy === 'priority_trim'
              ? t('workbench.contextDebug.policyPriorityTrim')
              : admission.policy}
          </span>
          <span>
            {t('workbench.contextDebug.budgetSource')}: {budgetSourceLabel}
          </span>
        </div>
      </form>
      {budgetError && (
        <div className="mt-1.5 text-[10.5px] font-medium text-[var(--error-foreground)]">
          {budgetError}
        </div>
      )}

      <div className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
        <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-2">
          <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.tokensBefore')}
          </div>
          <div className="mt-0.5 text-[13px] font-semibold tabular-nums text-[var(--foreground)]">
            {admission.tokens_before}
          </div>
        </div>
        <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-2">
          <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.tokensAfter')}
          </div>
          <div className="mt-0.5 text-[13px] font-semibold tabular-nums text-[var(--foreground)]">
            {admission.tokens_after}
          </div>
        </div>
        <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-2">
          <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.budgetLabel')}
          </div>
          <div className="mt-0.5 text-[13px] font-semibold tabular-nums text-[var(--foreground)]">
            {admission.budget_tokens}
          </div>
        </div>
        <div className="rounded-lg border border-[var(--border)] bg-[var(--secondary)]/40 p-2">
          <div className="text-[10px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.droppedTokens')}
          </div>
          <div className="mt-0.5 text-[13px] font-semibold tabular-nums text-[var(--foreground)]">
            {admission.dropped_tokens}
          </div>
        </div>
      </div>

      <div className="mt-3">
        <div className="h-2 overflow-hidden rounded-full bg-[var(--secondary)]">
          <div
            className={cn('h-full rounded-full transition-all', admission.fits ? fitsBarClass : overflowBarClass)}
            style={{ width: `${usagePct}%` }}
          />
        </div>
        <div className="mt-1 flex flex-wrap items-center justify-between gap-2 text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
          <span>
            {t('workbench.contextDebug.tokensAfter')}: {admission.tokens_after} /{' '}
            {admission.budget_tokens}
          </span>
          {!admission.fits && (
            <span className="font-medium text-[var(--error-foreground)]">
              {t('workbench.contextDebug.overflowTokens', { count: admission.overflow_tokens })}
            </span>
          )}
        </div>
      </div>

      <div className="mt-3 grid gap-2 sm:grid-cols-3">
        {groups.map((group) => (
          <div key={group.key} className="rounded-lg border border-[var(--border)] p-2">
            <div className="flex items-center justify-between gap-2 text-[10.5px]">
              <span className="text-[var(--muted-foreground)]">{group.label}</span>
              <span className="font-semibold tabular-nums text-[var(--foreground)]">{group.kept}</span>
            </div>
            <div className="mt-1 flex items-center justify-between gap-2 text-[10.5px]">
              <span className="text-[var(--muted-foreground)]">{group.droppedLabel}</span>
              <span
                className={cn(
                  'font-semibold tabular-nums',
                  group.dropped > 0 ? 'text-[var(--error-foreground)]' : 'text-[var(--muted-foreground)]',
                )}
              >
                {group.dropped}
              </span>
            </div>
          </div>
        ))}
      </div>

      <div className="mt-3">
        <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
          {t('workbench.contextDebug.admissionSteps')}
        </div>
        {admission.steps.length === 0 ? (
          <div className="mt-1.5 rounded-lg border border-dashed border-[var(--border)] px-2.5 py-2 text-[11px] text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.admissionNoSteps')}
          </div>
        ) : (
          <ol className="mt-1.5 space-y-1.5">
            {admission.steps.map((step, idx) => {
              const key = stepActionKeys[step.action]
              return (
                <li
                  key={`${step.action}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-[var(--border)] bg-[var(--secondary)]/30 px-2.5 py-1.5"
                >
                  <span
                    className={cn(
                      'font-medium',
                      step.action === 'overflow'
                        ? 'text-[var(--error-foreground)]'
                        : 'text-[var(--foreground)]',
                    )}
                  >
                    {key ? t(key) : step.action}
                  </span>
                  <span className="flex items-center gap-2 text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                    {step.removed > 0 && (
                      <span>{t('workbench.contextDebug.stepRemoved', { count: step.removed })}</span>
                    )}
                    <span>{t('workbench.contextDebug.stepTokensAfter', { count: step.tokens_after })}</span>
                  </span>
                </li>
              )
            })}
          </ol>
        )}
      </div>
      </div>
    </details>
  )
}
