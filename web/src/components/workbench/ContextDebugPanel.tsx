import { useEffect, useState } from 'react'
import { ChevronDown, ChevronRight, Loader2, RefreshCw } from 'lucide-react'
import { useI18n } from '@/i18n'
import { ModalDialog, cn } from '@vera/ui'
import {
  fetchConversationContextDebug,
  type ConversationContextDebug,
} from '@/lib/api/contextDebugApi'
import { ContextDebugAdmissionSection } from '@/components/workbench/ContextDebugAdmissionSection'
import { ContextDebugCompactionSection } from '@/components/workbench/ContextDebugCompactionSection'

interface ContextDebugPanelProps {
  token: string
  conversationId: string
  open: boolean
  onClose: () => void
}

function shortHash(value: string): string {
  if (!value) return '—'
  return value.length > 12 ? value.slice(0, 12) : value
}

function formatTimestamp(iso: string, locale: string): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(locale === 'en' ? 'en-US' : 'zh-CN', { hour12: false })
}

const roleBadgeClass = (role: string) => {
  if (role === 'assistant') return 'bg-[var(--primary)]/10 text-[var(--primary)]'
  if (role === 'visitor') return 'bg-[var(--accent)] text-[var(--foreground)]'
  if (role === 'operator') return 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
  return 'bg-[var(--secondary)] text-[var(--muted-foreground)]'
}

const statusBadgeClass = (status?: string) => {
  if (status === 'done') return 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
  if (status === 'running') return 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]'
  if (status === 'failed') return 'bg-[var(--error-surface)] text-[var(--error-foreground)]'
  return 'bg-[var(--secondary)] text-[var(--muted-foreground)]'
}

export function ContextDebugPanel({ token, conversationId, open, onClose }: ContextDebugPanelProps) {
  const { locale, t } = useI18n()
  const [data, setData] = useState<ConversationContextDebug | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [reloadKey, setReloadKey] = useState(0)
  const [promptOpen, setPromptOpen] = useState(false)
  const [expandedMessages, setExpandedMessages] = useState<Record<number, boolean>>({})
  const [budgetInput, setBudgetInput] = useState('6000')
  const [appliedBudget, setAppliedBudget] = useState<number | null>(null)
  const [budgetError, setBudgetError] = useState('')

  useEffect(() => {
    if (open) return
    setBudgetInput('6000')
    setAppliedBudget(null)
    setBudgetError('')
  }, [open])

  useEffect(() => {
    if (!open || !token || !conversationId) return
    let cancelled = false
    setLoading(true)
    setError('')
    setPromptOpen(false)
    setExpandedMessages({})
    fetchConversationContextDebug(token, conversationId, undefined, appliedBudget ?? undefined)
      .then((res) => {
        if (!cancelled) setData(res)
      })
      .catch((err: unknown) => {
        if (!cancelled) setError(err instanceof Error ? err.message : '')
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, token, conversationId, reloadKey, appliedBudget])

  const refresh = () => setReloadKey((key) => key + 1)

  const updateBudgetInput = (value: string) => {
    setBudgetInput(value)
    if (budgetError) setBudgetError('')
  }

  const applyBudget = () => {
    const trimmed = budgetInput.trim()
    const parsed = Number(trimmed)
    if (trimmed === '' || !Number.isInteger(parsed) || parsed < 1000 || parsed > 128000) {
      setBudgetError(t('workbench.contextDebug.budgetInvalid'))
      return
    }
    setBudgetError('')
    setAppliedBudget(parsed)
    setReloadKey((key) => key + 1)
  }

  const roleLabels: Record<string, string> = {
    visitor: t('workbench.contextDebug.roleVisitor'),
    assistant: t('workbench.contextDebug.roleAssistant'),
    operator: t('workbench.contextDebug.roleOperator'),
    system: t('workbench.contextDebug.roleSystem'),
  }
  const statusLabels: Record<string, string> = {
    done: t('workbench.contextDebug.statusDone'),
    running: t('workbench.contextDebug.statusRunning'),
    failed: t('workbench.contextDebug.statusFailed'),
  }
  const tokenParts = data
    ? [
        { key: 'system', label: t('workbench.contextDebug.system'), value: data.token_estimate.system, bar: 'bg-[var(--primary)]' },
        { key: 'history', label: t('workbench.contextDebug.history'), value: data.token_estimate.history, bar: 'bg-[var(--foreground)]/55' },
        { key: 'tool', label: t('workbench.contextDebug.tool'), value: data.token_estimate.tool, bar: 'bg-[var(--warning-foreground)]' },
        { key: 'citations', label: t('workbench.contextDebug.citations'), value: data.token_estimate.citations, bar: 'bg-[var(--success-foreground)]' },
      ]
    : []
  const totalTokens = data?.token_estimate.total ?? 0

  return (
    <ModalDialog
      open={open}
      onClose={onClose}
      title={t('workbench.contextDebug.title')}
      description={t('workbench.contextDebug.subtitle')}
      closeLabel={t('workbench.contextDebug.close')}
      className="max-w-3xl"
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <button
            type="button"
            disabled={loading}
            onClick={refresh}
            className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
          >
            <RefreshCw className={cn('h-3.5 w-3.5', loading && 'animate-spin')} />
            {t('workbench.contextDebug.refresh')}
          </button>
          <button
            type="button"
            onClick={onClose}
            className="h-8 cursor-pointer rounded-lg bg-[var(--primary)] px-3.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
          >
            {t('workbench.contextDebug.close')}
          </button>
        </div>
      }
    >
      <div className="max-h-[70vh] space-y-4 overflow-y-auto pr-1 text-xs">
        {error ? (
          <div className="rounded-xl border border-[var(--error)]/30 bg-[var(--error-surface)] p-3 text-[var(--error-foreground)]">
            <div className="font-medium">{t('workbench.contextDebug.error')}</div>
            {error && <div className="mt-1 break-words text-[11px] opacity-80">{error}</div>}
            <button
              type="button"
              disabled={loading}
              onClick={refresh}
              className="mt-2 inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--error)]/30 bg-[var(--card)] px-2.5 text-[11px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
            >
              <RefreshCw className={cn('h-3 w-3', loading && 'animate-spin')} />
              {t('workbench.contextDebug.retry')}
            </button>
          </div>
        ) : loading && !data ? (
          <div className="flex items-center justify-center gap-2 py-10 text-[var(--muted-foreground)]">
            <Loader2 className="h-4 w-4 animate-spin" />
            {t('workbench.contextDebug.loading')}
          </div>
        ) : !data ? (
          <div className="rounded-xl border border-dashed border-[var(--border)] py-10 text-center text-[var(--muted-foreground)]">
            {t('workbench.contextDebug.empty')}
          </div>
        ) : (
          <>
            {/* Summary card */}
            <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3">
              <div className="grid gap-2.5 sm:grid-cols-2">
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.modelSlot')}
                  </div>
                  <div className="mt-0.5 break-words font-mono text-[12px] font-medium text-[var(--foreground)]">
                    {data.model_slot || '—'}
                  </div>
                </div>
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.modelName')}
                  </div>
                  <div className="mt-0.5 break-words font-mono text-[12px] font-medium text-[var(--foreground)]">
                    {data.model_name || '—'}
                  </div>
                </div>
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.promptSha')}
                  </div>
                  <div
                    className="mt-0.5 font-mono text-[12px] text-[var(--foreground)]"
                    title={data.prompt_sha256 || undefined}
                  >
                    {shortHash(data.prompt_sha256)}
                  </div>
                </div>
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.recommendationSha')}
                  </div>
                  <div
                    className="mt-0.5 font-mono text-[12px] text-[var(--foreground)]"
                    title={data.recommendation_sha256 || undefined}
                  >
                    {shortHash(data.recommendation_sha256)}
                  </div>
                </div>
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.latestAssistantAt')}
                  </div>
                  <div className="mt-0.5 text-[12px] text-[var(--foreground)]">
                    {formatTimestamp(data.latest_assistant_at, locale)}
                  </div>
                </div>
                <div>
                  <div className="text-[10.5px] font-medium uppercase tracking-wide text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.conversationId')}
                  </div>
                  <div className="mt-0.5 break-all font-mono text-[12px] text-[var(--foreground)]">
                    {data.conversation_id}
                  </div>
                </div>
              </div>
            </section>

            {/* Token estimate */}
            <section className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3">
              <div className="flex items-baseline justify-between gap-2">
                <div className="text-[11px] font-semibold uppercase tracking-wide text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.tokenEstimate')}
                </div>
                <div className="flex items-baseline gap-1">
                  <span className="text-lg font-semibold tabular-nums text-[var(--foreground)]">
                    {totalTokens}
                  </span>
                  <span className="text-[11px] text-[var(--muted-foreground)]">
                    {t('workbench.contextDebug.total')}
                  </span>
                </div>
              </div>
              <div className="mt-2.5 space-y-1.5">
                {tokenParts.map((part) => {
                  const pct = totalTokens > 0 ? Math.min(100, (part.value / totalTokens) * 100) : 0
                  return (
                    <div key={part.key} className="flex items-center gap-2">
                      <span className="w-16 shrink-0 text-[11px] text-[var(--muted-foreground)]">
                        {part.label}
                      </span>
                      <div className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-[var(--secondary)]">
                        <div
                          className={cn('h-full rounded-full', part.bar)}
                          style={{ width: `${pct}%` }}
                        />
                      </div>
                      <span className="w-12 shrink-0 text-right text-[11px] tabular-nums text-[var(--foreground)]">
                        {part.value}
                      </span>
                    </div>
                  )
                })}
              </div>
              <p className="mt-2 text-[10.5px] text-[var(--muted-foreground)]">
                {t('workbench.contextDebug.approximateNote')}
              </p>
            </section>

            {data.admission && (
              <ContextDebugAdmissionSection
                admission={data.admission}
                budgetInput={budgetInput}
                budgetError={budgetError}
                loading={loading}
                onBudgetInputChange={updateBudgetInput}
                onApply={applyBudget}
              />
            )}

            <ContextDebugCompactionSection compaction={data.compaction} />

            {/* System prompt */}
            <section className="rounded-xl border border-[var(--border)] bg-[var(--card)]">
              <button
                type="button"
                onClick={() => setPromptOpen((v) => !v)}
                className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2.5 text-left"
              >
                <span className="inline-flex items-center gap-1.5 text-[11.5px] font-medium text-[var(--foreground)]">
                  {promptOpen ? (
                    <ChevronDown className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  )}
                  {t('workbench.contextDebug.systemPrompt')}
                </span>
                <span className="shrink-0 text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.tokenCount', { count: data.token_estimate.system })}
                </span>
              </button>
              {promptOpen && (
                <pre className="mx-3 mb-3 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-[var(--border)] bg-[var(--secondary)] p-3 font-mono text-[11px] leading-relaxed text-[var(--foreground)]">
                  {data.system_prompt || '—'}
                </pre>
              )}
            </section>

            {/* Recent messages */}
            <section className="space-y-2">
              <div className="flex items-center justify-between">
                <h4 className="text-[11.5px] font-semibold text-[var(--foreground)]">
                  {t('workbench.contextDebug.recentMessages')}
                </h4>
                <span className="text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.tokenCount', { count: data.token_estimate.history })}
                </span>
              </div>
              {data.recent_messages.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[var(--border)] py-5 text-center text-[11px] text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.noMessages')}
                </div>
              ) : (
                <div className="space-y-2">
                  {data.recent_messages.map((m, idx) => {
                    const expanded = Boolean(expandedMessages[idx])
                    const isLong = m.content.length > 260 || m.content.split('\n').length > 4
                    return (
                      <div
                        key={`${m.created_at}-${idx}`}
                        className={cn(
                          'rounded-lg border border-[var(--border)] bg-[var(--card)] p-2.5',
                          m.admitted === false && 'border-dashed opacity-60',
                        )}
                      >
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span
                            className={cn(
                              'rounded-md px-1.5 py-0.5 text-[10px] font-semibold',
                              roleBadgeClass(m.role),
                            )}
                          >
                            {roleLabels[m.role] ?? m.role}
                          </span>
                          <span className="text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                            {t('workbench.contextDebug.tokenCount', { count: m.tokens })}
                          </span>
                          {m.created_at && (
                            <span className="text-[10.5px] text-[var(--muted-foreground)]">
                              {formatTimestamp(m.created_at, locale)}
                            </span>
                          )}
                          {m.truncated && (
                            <span className="rounded-md bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--warning-foreground)]">
                              {t('workbench.contextDebug.truncated')}
                            </span>
                          )}
                          {typeof m.admitted === 'boolean' && (
                            <span
                              className={cn(
                                'rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                                m.admitted
                                  ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                                  : 'bg-[var(--error-surface)] text-[var(--error-foreground)]',
                              )}
                            >
                              {m.admitted
                                ? t('workbench.contextDebug.itemKept')
                                : t('workbench.contextDebug.itemDropped')}
                            </span>
                          )}
                          {isLong && (
                            <button
                              type="button"
                              onClick={() =>
                                setExpandedMessages((prev) => ({ ...prev, [idx]: !expanded }))
                              }
                              className="ml-auto cursor-pointer text-[10.5px] font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)] hover:underline"
                            >
                              {expanded
                                ? t('workbench.contextDebug.collapse')
                                : t('workbench.contextDebug.expand')}
                            </button>
                          )}
                        </div>
                        <pre
                          className={cn(
                            'mt-1.5 whitespace-pre-wrap break-words font-mono text-[11.5px] leading-relaxed text-[var(--foreground)]',
                            isLong && !expanded ? 'max-h-24 overflow-hidden' : 'max-h-64 overflow-auto',
                          )}
                        >
                          {m.content || '—'}
                        </pre>
                      </div>
                    )
                  })}
                </div>
              )}
            </section>

            {/* Citations */}
            <section className="space-y-2">
              <div className="flex items-center justify-between">
                <h4 className="text-[11.5px] font-semibold text-[var(--foreground)]">
                  {t('workbench.contextDebug.citations')}
                </h4>
                <span className="text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.tokenCount', { count: data.token_estimate.citations })}
                </span>
              </div>
              {data.citations.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[var(--border)] py-5 text-center text-[11px] text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.noCitations')}
                </div>
              ) : (
                <div className="space-y-2">
                  {data.citations.map((c, idx) => (
                    <div
                      key={`${c.slug}-${idx}`}
                      className={cn(
                        'rounded-lg border border-[var(--border)] bg-[var(--card)] p-2.5',
                        c.admitted === false && 'border-dashed opacity-60',
                      )}
                    >
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <div className="truncate text-[11.5px] font-medium text-[var(--foreground)]">
                            {c.title || c.slug || '—'}
                          </div>
                          {c.slug && (
                            <div className="mt-0.5 break-all font-mono text-[10.5px] text-[var(--muted-foreground)]">
                              {c.slug}
                            </div>
                          )}
                        </div>
                        <div className="flex shrink-0 items-center gap-1.5">
                          {typeof c.admitted === 'boolean' && (
                            <span
                              className={cn(
                                'rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                                c.admitted
                                  ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                                  : 'bg-[var(--error-surface)] text-[var(--error-foreground)]',
                              )}
                            >
                              {c.admitted
                                ? t('workbench.contextDebug.itemKept')
                                : t('workbench.contextDebug.itemDropped')}
                            </span>
                          )}
                          <span className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                            {t('workbench.contextDebug.score')}:{' '}
                            {typeof c.score === 'number' ? c.score.toFixed(2) : '—'}
                          </span>
                        </div>
                      </div>
                      {c.excerpt && (
                        <p className="mt-1.5 line-clamp-4 whitespace-pre-wrap break-words text-[11px] text-[var(--muted-foreground)]">
                          {c.excerpt}
                        </p>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </section>

            {/* Tool steps */}
            <section className="space-y-2">
              <div className="flex items-center justify-between">
                <h4 className="text-[11.5px] font-semibold text-[var(--foreground)]">
                  {t('workbench.contextDebug.toolSteps')}
                </h4>
                <span className="text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.tokenCount', { count: data.token_estimate.tool })}
                </span>
              </div>
              {data.tool_steps.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[var(--border)] py-5 text-center text-[11px] text-[var(--muted-foreground)]">
                  {t('workbench.contextDebug.noToolSteps')}
                </div>
              ) : (
                <div className="space-y-2">
                  {data.tool_steps.map((step, idx) => (
                    <div
                      key={`${step.call_id ?? step.name}-${idx}`}
                      className={cn(
                        'rounded-lg border border-[var(--border)] bg-[var(--card)] p-2.5',
                        step.admitted === false && 'border-dashed opacity-60',
                      )}
                    >
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-mono text-[11.5px] font-medium text-[var(--foreground)]">
                          {step.name || '—'}
                        </span>
                        {step.status && (
                          <span
                            className={cn(
                              'rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                              statusBadgeClass(step.status),
                            )}
                          >
                            {statusLabels[step.status] ?? step.status}
                          </span>
                        )}
                        {step.internal && (
                          <span className="rounded-md bg-[var(--secondary)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--muted-foreground)]">
                            {t('workbench.contextDebug.internal')}
                          </span>
                        )}
                        {typeof step.admitted === 'boolean' && (
                          <span
                            className={cn(
                              'rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                              step.admitted
                                ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                                : 'bg-[var(--error-surface)] text-[var(--error-foreground)]',
                            )}
                          >
                            {step.admitted
                              ? t('workbench.contextDebug.itemKept')
                              : t('workbench.contextDebug.itemDropped')}
                          </span>
                        )}
                        {typeof step.duration_ms === 'number' && step.duration_ms > 0 && (
                          <span className="ml-auto text-[10.5px] tabular-nums text-[var(--muted-foreground)]">
                            {t('workbench.contextDebug.durationMs', { ms: step.duration_ms })}
                          </span>
                        )}
                      </div>
                      {step.target && (
                        <div className="mt-1 break-words font-mono text-[11px] text-[var(--muted-foreground)]">
                          {step.target}
                        </div>
                      )}
                      {step.summary && (
                        <div className="mt-1 whitespace-pre-wrap break-words text-[11.5px] text-[var(--foreground)]">
                          {step.summary}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </section>
          </>
        )}
      </div>
    </ModalDialog>
  )
}
