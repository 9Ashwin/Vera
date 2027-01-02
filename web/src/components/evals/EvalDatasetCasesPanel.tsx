import { Plus, ShieldAlert, Trash2 } from 'lucide-react'
import { Badge, Button } from '@vera/ui'
import { useI18n } from '@/i18n'
import { formatEvalSplitLabel, formatToolList } from '@/lib/labels'
import type { EvalCase } from '@/lib/types'

interface EvalDatasetCasesPanelProps {
  cases: EvalCase[]
  categoryLabel: (category: string) => string
  onAddCase: () => void
  onDeleteCase: (id: string) => Promise<void>
}

export function EvalDatasetCasesPanel({
  cases,
  categoryLabel,
  onAddCase,
  onDeleteCase,
}: EvalDatasetCasesPanelProps) {
  const { locale, t } = useI18n()

  return (
    <div className="mx-auto max-w-5xl space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[12.5px] text-[var(--muted-foreground)]">
          {t('evals.criticalHintPrefix')}{' '}
          <span className="font-medium text-[var(--error-foreground)]">{t('evals.criticalBadge')}</span>{' '}
          {t('evals.criticalHintSuffix')}{' '}
          <span className="font-mono font-semibold text-[var(--foreground)]">REJECT</span>.
        </p>
        <Button variant="secondary" size="sm" onClick={onAddCase}>
          <Plus className="h-3.5 w-3.5" />
          {t('evals.addCase')}
        </Button>
      </div>

      <div className="divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
        {cases.map((c) => {
          const hasAssertions =
            (c.expected_tools?.length ?? 0) > 0 ||
            (c.forbidden_tools?.length ?? 0) > 0 ||
            (c.must_contain?.length ?? 0) > 0 ||
            (c.must_not_contain?.length ?? 0) > 0

          return (
            <div
              key={c.id}
              className="group flex items-start justify-between gap-4 px-4 py-3.5 transition-colors hover:bg-[var(--accent)]/40"
            >
              <div className="min-w-0 flex-1">
                {/* Tier 1: Key + Neutral Category + Quiet Inline Metadata */}
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-mono text-[12.5px] font-semibold text-[var(--foreground)]">
                    {c.case_key}
                  </span>
                  <Badge tone="neutral" size="sm">
                    {categoryLabel(c.category)}
                  </Badge>
                  <span className="flex flex-wrap items-center gap-x-1.5 text-[11.5px] text-[var(--muted-foreground)]">
                    {c.split && <span>{formatEvalSplitLabel(c.split, locale)}</span>}
                    {c.fact_grounding_enabled && (
                      <>
                        <span aria-hidden="true">·</span>
                        <span>{t('evals.groundingBadge')}</span>
                      </>
                    )}
                    {c.tool_calls_dag && c.tool_calls_dag.length > 0 && (
                      <>
                        <span aria-hidden="true">·</span>
                        <span className="font-mono">{t('evals.dagBadge')}</span>
                      </>
                    )}
                    <span aria-hidden="true">·</span>
                    <span>{t('evals.buyerLabel', { id: c.buyer_external_id })}</span>
                  </span>
                </div>

                {/* Tier 2: Prompt & Muted Reference Note */}
                <div className="mt-1.5 text-[13.5px] font-medium leading-snug text-[var(--foreground)]">
                  {c.input_message}
                </div>
                {c.reference_answer && (
                  <p className="mt-1 text-[12px] leading-relaxed text-[var(--muted-foreground)]">
                    {t('evals.referenceLabel', { text: c.reference_answer })}
                  </p>
                )}

                {/* Tier 3: Calm Monochrome Assertion Spec Strip */}
                {hasAssertions && (
                  <div className="mt-2.5 flex flex-wrap items-center gap-1.5 border-t border-[var(--border)]/60 pt-2">
                    {c.expected_tools?.length > 0 && (
                      <span className="inline-flex items-center rounded border border-[var(--border)] bg-[var(--secondary)]/70 px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--secondary-foreground)]">
                        {t('evals.expectedTools', { tools: formatToolList(c.expected_tools, locale) })}
                      </span>
                    )}
                    {c.forbidden_tools?.length > 0 && (
                      <span className="inline-flex items-center rounded border border-[var(--border)] bg-[var(--secondary)]/70 px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--secondary-foreground)]">
                        {t('evals.forbiddenTools', { tools: formatToolList(c.forbidden_tools, locale) })}
                      </span>
                    )}
                    {c.must_contain?.length > 0 && (
                      <span className="inline-flex items-center rounded border border-[var(--border)] bg-[var(--secondary)]/70 px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--secondary-foreground)]">
                        {t('evals.mustContain', { terms: c.must_contain.join(' / ') })}
                      </span>
                    )}
                    {c.must_not_contain?.length > 0 && (
                      <span className="inline-flex items-center rounded border border-[var(--border)] bg-[var(--secondary)]/70 px-1.5 py-0.5 font-mono text-[10.5px] text-[var(--secondary-foreground)]">
                        {t('evals.mustNotContain', { terms: c.must_not_contain.join(' / ') })}
                      </span>
                    )}
                  </div>
                )}
              </div>

              {/* Right Cluster: At most ONE semantic signal (Critical Gate) + Delete */}
              <div className="flex shrink-0 items-center gap-2">
                {c.is_critical_gate && (
                  <Badge tone="danger" size="sm">
                    <ShieldAlert className="h-3 w-3" />
                    {t('evals.criticalBadge')}
                  </Badge>
                )}
                <button
                  type="button"
                  title={t('evals.deleteCaseTitle')}
                  aria-label={t('evals.deleteCaseTitle')}
                  onClick={() => void onDeleteCase(c.id)}
                  className="cursor-pointer rounded-md p-1.5 text-[var(--muted-foreground)] opacity-70 transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)] hover:opacity-100"
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          )
        })}
      </div>
    </div>
  )
}
