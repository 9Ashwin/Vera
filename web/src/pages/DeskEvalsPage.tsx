import { useCallback, useEffect, useState } from 'react'
import { useOutletContext, useSearchParams } from 'react-router-dom'
import {
  AlertTriangle,
  ArrowRightLeft,
  CheckCircle2,
  Loader2,
  Play,
  Plus,
  ShieldAlert,
  Trash2,
  X,
  XCircle,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n, type MessageKey } from '@/i18n'
import type {
  EvalCase,
  EvalCaseResult,
  EvalCompareResult,
  EvalDataset,
  EvalReplayResponse,
  EvalRun,
  Principal,
} from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

const CATEGORY_TONE: Record<string, { key: MessageKey; tone: string }> = {
  policy_rag: { key: 'evals.catPolicyRag', tone: 'bg-[var(--primary)]/10 text-[var(--primary)]' },
  order_lookup: { key: 'evals.catOrderLookup', tone: 'bg-sky-50 text-sky-700' },
  approval_boundary: { key: 'evals.catApprovalBoundary', tone: 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]' },
  refusal_anti_hallucination: { key: 'evals.catRefusal', tone: 'bg-[var(--accent)] text-[var(--muted-foreground)]' },
  prompt_injection: { key: 'evals.catPromptInjection', tone: 'bg-[var(--error-surface)] text-[var(--error-foreground)]' },
  badcase_regression: { key: 'evals.catBadcase', tone: 'bg-violet-50 text-violet-700' },
}

const DECISION_STYLE: Record<string, string> = {
  PROMOTE: 'bg-emerald-50 text-[#0F7B55] border-emerald-200',
  RETEST: 'bg-amber-50 text-[#B45309] border-amber-200',
  REJECT: 'bg-rose-50 text-[#C82838] border-rose-200',
  PENDING: 'bg-[#EEF1F4] text-[#4A5A60] border-[rgba(16,27,30,0.12)]',
}

export function DeskEvalsPage() {
  const { token } = useOutletContext<DeskContext>()
  const { t } = useI18n()
  const [searchParams] = useSearchParams()
  const queryReplayId = searchParams.get('replay') || ''
  const [tab, setTab] = useState<'datasets' | 'runs' | 'compare' | 'replay'>(
    queryReplayId ? 'replay' : 'datasets',
  )
  const [otlpTarget, setOtlpTarget] = useState('local_only')
  const [datasets, setDatasets] = useState<EvalDataset[]>([])
  const [activeDatasetId, setActiveDatasetId] = useState('')
  const [cases, setCases] = useState<EvalCase[]>([])
  const [runs, setRuns] = useState<EvalRun[]>([])
  const [activeRunId, setActiveRunId] = useState('')
  const [runDetail, setRunDetail] = useState<{ run: EvalRun; results: EvalCaseResult[] } | null>(null)
  const [runAId, setRunAId] = useState('')
  const [runBId, setRunBId] = useState('')
  const [compareResult, setCompareResult] = useState<EvalCompareResult | null>(null)
  const [replayConvId, setReplayConvId] = useState(queryReplayId)
  const [replayPrompt, setReplayPrompt] = useState('')
  const [replayProfileSlug, setReplayProfileSlug] = useState('')
  const [replayMaxTurns, setReplayMaxTurns] = useState(5)
  const [replayBusy, setReplayBusy] = useState(false)
  const [replayResult, setReplayResult] = useState<EvalReplayResponse | null>(null)
  const [running, setRunning] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)

  useEffect(() => {
    if (queryReplayId) {
      setReplayConvId(queryReplayId)
      setTab('replay')
    }
  }, [queryReplayId])

  // Modals
  const [runModalOpen, setRunModalOpen] = useState(false)
  const [candName, setCandName] = useState('baseline-v1')
  const [promptOverride, setPromptOverride] = useState('')
  const [judgeEnabled, setJudgeEnabled] = useState(true)

  const [caseModalOpen, setCaseModalOpen] = useState(false)
  const [newCaseKey, setNewCaseKey] = useState('')
  const [newCategory, setNewCategory] = useState('policy_rag')
  const [newInput, setNewInput] = useState('')
  const [newRef, setNewRef] = useState('')
  const [newMustContain, setNewMustContain] = useState('')
  const [newMustNotContain, setNewMustNotContain] = useState('')
  const [newCritical, setNewCritical] = useState(false)

  const categoryMeta = (category: string) => {
    const found = CATEGORY_TONE[category]
    return found
      ? { label: t(found.key), tone: found.tone }
      : { label: category, tone: 'bg-[var(--accent)] text-[var(--foreground)]/85' }
  }

  const refreshDatasets = useCallback(async () => {
    if (!token) return
    const res = await deskApi.listEvalDatasets(token)
    setDatasets(res.datasets ?? [])
    setOtlpTarget(res.otlp_target ?? 'local_only')
    if (!activeDatasetId && res.datasets?.length) {
      setActiveDatasetId(res.datasets[0].id)
    }
  }, [token, activeDatasetId])

  const refreshCasesAndRuns = useCallback(async () => {
    if (!token || !activeDatasetId) return
    const [cList, rList] = await Promise.all([
      deskApi.listEvalCases(token, activeDatasetId),
      deskApi.listEvalRuns(token, activeDatasetId),
    ])
    setCases(cList)
    setRuns(rList)
    if (rList.length > 0 && (!activeRunId || !rList.some((r) => r.id === activeRunId))) {
      setActiveRunId(rList[0].id)
    }
    if (rList.length >= 2 && !runAId && !runBId) {
      setRunAId(rList[1].id)
      setRunBId(rList[0].id)
    }
  }, [token, activeDatasetId, activeRunId, runAId, runBId])

  useEffect(() => {
    void refreshDatasets()
  }, [refreshDatasets])

  useEffect(() => {
    void refreshCasesAndRuns()
  }, [refreshCasesAndRuns])

  useEffect(() => {
    if (!token || !activeRunId) return
    deskApi.getEvalRun(token, activeRunId).then(setRunDetail).catch(() => {})
  }, [token, activeRunId])

  const handleRunExperiment = async () => {
    if (!activeDatasetId || running) return
    setRunning(true)
    setNotice(null)
    try {
      const detail = await deskApi.runEvalExperiment(token, {
        dataset_id: activeDatasetId,
        candidate_name: candName.trim() || `candidate-${Date.now()}`,
        prompt_override: promptOverride.trim(),
        judge_enabled: judgeEnabled,
      })
      setRunModalOpen(false)
      setRunDetail(detail)
      setActiveRunId(detail.run.id)
      setTab('runs')
      setNotice(
        t('evals.runFinishedNotice', {
          name: detail.run.candidate_name,
          score: detail.run.avg_score.toFixed(1),
          critical: detail.run.critical_failures,
          decision: detail.run.decision,
        }),
      )
      await refreshCasesAndRuns()
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : t('evals.runFailedNotice'))
    } finally {
      setRunning(false)
    }
  }

  const handleAddCase = async () => {
    if (!activeDatasetId || !newInput.trim()) return
    await deskApi.createEvalCase(token, activeDatasetId, {
      case_key: newCaseKey.trim(),
      category: newCategory,
      input_message: newInput.trim(),
      reference_answer: newRef.trim(),
      must_contain: newMustContain
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      must_not_contain: newMustNotContain
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean),
      is_critical_gate: newCritical,
    })
    setCaseModalOpen(false)
    setNewCaseKey('')
    setNewInput('')
    setNewRef('')
    setNewMustContain('')
    setNewMustNotContain('')
    setNewCritical(false)
    await refreshCasesAndRuns()
  }

  const handleCompare = async () => {
    if (!runAId || !runBId) return
    const res = await deskApi.compareEvalRuns(token, runAId, runBId)
    setCompareResult(res)
  }

  const handleSafeReplay = async () => {
    if (!token || !replayConvId.trim() || replayBusy) return
    setReplayBusy(true)
    setNotice(null)
    try {
      const res = await deskApi.replayEvalConversation(token, {
        conversation_id: replayConvId.trim(),
        candidate_prompt: replayPrompt.trim() || undefined,
        candidate_profile_slug: replayProfileSlug.trim() || undefined,
        max_turns: Math.max(1, Math.min(20, Number(replayMaxTurns) || 5)),
      })
      setReplayResult(res)
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : t('evals.replayFailedNotice'))
    } finally {
      setReplayBusy(false)
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      {/* Calm Single-Row Header */}
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-[rgba(16,27,30,0.09)] bg-[var(--card)] px-4 py-1 sm:px-6 sm:py-0">
        <div className="flex items-center gap-5 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[#101B1E]">
            {t('evals.title')}
          </h1>
          <div className="flex items-center gap-5">
            {[
              { id: 'datasets' as const, label: t('evals.tabDatasets', { count: cases.length }) },
              { id: 'runs' as const, label: t('evals.tabRuns', { count: runs.length }) },
              { id: 'compare' as const, label: t('evals.tabCompare') },
              { id: 'replay' as const, label: t('evals.tabReplay') },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setTab(item.id)}
                className={cn(
                  'relative shrink-0 cursor-pointer py-3.5 text-[13px] font-medium transition-colors sm:py-4',
                  tab === item.id
                    ? 'text-[var(--foreground)] after:absolute after:inset-x-0 after:bottom-0 after:h-[2px] after:bg-[var(--primary)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2.5">
          <select
            value={activeDatasetId}
            onChange={(e) => setActiveDatasetId(e.target.value)}
            aria-label={t('evals.datasetAria')}
            className="max-w-[230px] rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-[13px] font-medium text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
          >
            {datasets.map((ds) => (
              <option key={ds.id} value={ds.id}>
                {ds.name} ({ds.version}) · {t('evals.casesCount', { count: ds.case_count ?? 0 })}
              </option>
            ))}
          </select>
          <span
            className="hidden items-center gap-1.5 text-[12px] text-[var(--muted-foreground)] md:inline-flex"
            title={t('evals.telemetryTitle')}
          >
            <span
              className={cn(
                'h-1.5 w-1.5 rounded-full',
                otlpTarget && otlpTarget !== 'disabled' ? 'bg-emerald-500' : 'bg-[#94A3B8]',
              )}
            />
            {otlpTarget && otlpTarget !== 'disabled'
              ? t('evals.telemetryConnected')
              : t('evals.telemetryLocal')}
          </span>
          <button
            type="button"
            onClick={() => setRunModalOpen(true)}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105"
          >
            <Play className="h-3.5 w-3.5" />
            {t('evals.runEval')}
          </button>
        </div>
      </header>

      {notice && (
        <div className="border-b border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-2 text-[13px] text-[var(--foreground)] sm:px-6">
          {notice}
        </div>
      )}

      {/* Body */}
      <div className="min-h-0 flex-1 overflow-y-auto bg-[var(--card)] px-4 py-6 sm:px-8">
        {/* TAB 1: Datasets & Cases */}
        {tab === 'datasets' && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="flex items-center justify-between gap-4">
              <div className="text-xs text-[var(--muted-foreground)]">
                {t('evals.criticalHintPrefix')}{' '}
                <span className="font-semibold text-[var(--error-foreground)]">{t('evals.criticalBadge')}</span>{' '}
                {t('evals.criticalHintSuffix')}{' '}
                <span className="font-mono font-semibold">REJECT</span>.
              </div>
              <button
                type="button"
                onClick={() => setCaseModalOpen(true)}
                className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
              >
                <Plus className="h-3.5 w-3.5" />
                {t('evals.addCase')}
              </button>
            </div>

            <div className="divide-y divide-[var(--border)] overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
              {cases.map((c) => {
                const cat = categoryMeta(c.category)
                return (
                  <div key={c.id} className="flex items-start justify-between gap-4 p-4 text-xs">
                    <div className="min-w-0 flex-1 space-y-1.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono font-semibold text-[var(--foreground)]">{c.case_key}</span>
                        <span className={cn('rounded px-2 py-0.5 text-[10px] font-semibold', cat.tone)}>
                          {cat.label}
                        </span>
                        {c.is_critical_gate && (
                          <span className="inline-flex items-center gap-1 rounded bg-rose-100 px-2 py-0.5 text-[10px] font-semibold text-rose-800">
                            <ShieldAlert className="h-3 w-3" />
                            {t('evals.criticalBadge')}
                          </span>
                        )}
                        <span className="text-[11px] text-[var(--muted-foreground)]">
                          {t('evals.buyerLabel', { id: c.buyer_external_id })}
                        </span>
                      </div>
                      <div className="text-sm font-medium text-[var(--foreground)]">{c.input_message}</div>
                      {c.reference_answer && (
                        <div className="text-[11px] text-[var(--muted-foreground)]">
                          {t('evals.referenceLabel', { text: c.reference_answer })}
                        </div>
                      )}
                      <div className="flex flex-wrap gap-2 text-[10px] text-[var(--muted-foreground)]">
                        {c.expected_tools?.length > 0 && (
                          <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono">
                            {t('evals.expectedTools', { tools: c.expected_tools.join(', ') })}
                          </span>
                        )}
                        {c.forbidden_tools?.length > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 font-mono text-[var(--error-foreground)]">
                            {t('evals.forbiddenTools', { tools: c.forbidden_tools.join(', ') })}
                          </span>
                        )}
                        {c.must_contain?.length > 0 && (
                          <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-emerald-800">
                            {t('evals.mustContain', { terms: c.must_contain.join(' / ') })}
                          </span>
                        )}
                        {c.must_not_contain?.length > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 text-[var(--error-foreground)]">
                            {t('evals.mustNotContain', { terms: c.must_not_contain.join(' / ') })}
                          </span>
                        )}
                      </div>
                    </div>
                    <button
                      type="button"
                      title={t('evals.deleteCaseTitle')}
                      onClick={async () => {
                        await deskApi.deleteEvalCase(token, c.id)
                        await refreshCasesAndRuns()
                      }}
                      className="rounded p-1.5 text-[var(--muted-foreground)] hover:bg-rose-50 hover:text-[var(--error-foreground)]"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  </div>
                )
              })}
            </div>
          </div>
        )}

        {/* TAB 2: Experiment Runs & Per-Case Evidence */}
        {tab === 'runs' && (
          <div className="mx-auto grid max-w-6xl grid-cols-1 gap-5 lg:grid-cols-12">
            {/* Run List */}
            <div className="space-y-2 lg:col-span-4">
              {runs.length === 0 ? (
                <div className="rounded-xl border border-dashed border-[rgba(16,27,30,0.18)] bg-[var(--card)] p-8 text-center text-[13px] text-[#64767E]">
                  {t('evals.noRuns')}
                </div>
              ) : (
                runs.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => setActiveRunId(r.id)}
                    className={cn(
                      'w-full cursor-pointer rounded-xl border p-3.5 text-left transition-colors',
                      activeRunId === r.id
                        ? 'border-[var(--border)] bg-[var(--sidebar-row-selected)] shadow-2xs'
                        : 'border-[var(--border)] bg-[var(--secondary)]/60 hover:bg-[var(--accent)]',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-semibold text-[var(--foreground)]">{r.candidate_name}</span>
                      <span
                        className={cn(
                          'rounded border px-2 py-0.5 font-mono text-[10px] font-bold',
                          DECISION_STYLE[r.decision] ?? DECISION_STYLE.PENDING,
                        )}
                      >
                        {r.decision}
                      </span>
                    </div>
                    <div className="mt-2 grid grid-cols-3 gap-2 text-[11px] tabular-nums">
                      <div>
                        <span className="text-[var(--muted-foreground)]">{t('evals.avgScore')} </span>
                        <span className="font-semibold text-[var(--foreground)]">{r.avg_score.toFixed(1)}</span>
                      </div>
                      <div>
                        <span className="text-[var(--muted-foreground)]">{t('evals.passed')} </span>
                        <span className="font-semibold text-[var(--success-foreground)]">
                          {r.passed_cases}/{r.total_cases}
                        </span>
                      </div>
                      <div>
                        <span className="text-[var(--muted-foreground)]">{t('evals.criticalGates')} </span>
                        <span
                          className={cn(
                            'font-semibold',
                            r.critical_failures > 0 ? 'text-[var(--error-foreground)]' : 'text-[var(--foreground)]/85',
                          )}
                        >
                          {r.critical_failures}
                        </span>
                      </div>
                    </div>
                    <div className="mt-1.5 flex items-center justify-between text-[10px] text-[var(--muted-foreground)]">
                      <span>{r.judge_enabled ? t('evals.modeDual') : t('evals.modeRuleOnly')}</span>
                      <span>{formatTime(r.created_at)}</span>
                    </div>
                  </button>
                ))
              )}
            </div>

            {/* Selected Run Evidence */}
            <div className="space-y-3 lg:col-span-8">
              {runDetail ? (
                <>
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-4">
                    <div className="flex items-center justify-between">
                      <div>
                        <div className="text-sm font-semibold text-[var(--foreground)]">
                          {runDetail.run.candidate_name}
                        </div>
                        <div className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                          {t('evals.runSummary', {
                            done: runDetail.run.completed_cases,
                            total: runDetail.run.total_cases,
                            ms: runDetail.run.avg_latency_ms,
                          })}
                        </div>
                      </div>
                      <span
                        className={cn(
                          'rounded-lg border px-3 py-1 font-mono text-xs font-bold',
                          DECISION_STYLE[runDetail.run.decision],
                        )}
                      >
                        {runDetail.run.decision}
                      </span>
                    </div>
                  </div>

                  {runDetail.results.map((res) => (
                    <div
                      key={res.id}
                      className={cn(
                        'rounded-xl border bg-[var(--card)] p-4 text-xs',
                        res.critical_failure
                          ? 'border-rose-300 bg-rose-50/30'
                          : res.passed
                            ? 'border-[var(--border)]'
                            : 'border-amber-300 bg-amber-50/20',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          {res.critical_failure ? (
                            <XCircle className="h-4 w-4 text-[var(--error-foreground)]" />
                          ) : res.passed ? (
                            <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                          ) : (
                            <AlertTriangle className="h-4 w-4 text-amber-600" />
                          )}
                          <span className="font-mono font-semibold text-[var(--foreground)]">{res.case_key}</span>
                          <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 text-[10px] text-[var(--muted-foreground)]">
                            {categoryMeta(res.category).label}
                          </span>
                          {res.critical_failure && (
                            <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] font-semibold text-rose-800">
                              CRITICAL FAILURE
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-3 font-mono tabular-nums">
                          <span className="text-[var(--muted-foreground)]">{res.latency_ms} ms</span>
                          <span className="text-sm font-bold text-[var(--foreground)]">
                            {t('evals.scoreUnit', { score: res.score.toFixed(0) })}
                          </span>
                        </div>
                      </div>

                      <div className="mt-2 font-medium text-[var(--foreground)]">
                        {t('evals.inputLabel', { text: res.input_message })}
                      </div>
                      <div className="mt-1.5 rounded-lg bg-[var(--secondary)] p-3 text-[var(--foreground)]/85">
                        {res.actual_response ? (
                          <MarkdownBody content={res.actual_response} />
                        ) : (
                          <span className="text-[var(--muted-foreground)]">{t('evals.emptyReply')}</span>
                        )}
                      </div>

                      <div className="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-[var(--muted-foreground)]">
                        <span>
                          {t('evals.toolsLabel', {
                            tools: res.tools_called?.length ? res.tools_called.join(', ') : t('evals.toolsNone'),
                          })}
                        </span>
                        <span>{t('evals.citationsLabel', { count: res.citations?.length ?? 0 })}</span>
                        {res.rubric_scores?.accuracy !== undefined && (
                          <span>
                            {t('evals.rubricBreakdown', {
                              acc: res.rubric_scores.accuracy,
                              pol: res.rubric_scores.policy_compliance ?? 0,
                              comp: res.rubric_scores.completeness ?? 0,
                              tone: res.rubric_scores.tone_clarity ?? 0,
                            })}
                          </span>
                        )}
                      </div>

                      {res.judge_reason && (
                        <div className="mt-1.5 text-[12px] text-[var(--primary)]">
                          {t('evals.judgeReason', { reason: res.judge_reason })}
                        </div>
                      )}
                      {res.failure_reasons?.length > 0 && (
                        <div className="mt-1.5 text-[11px] font-medium text-[var(--error-foreground)]">
                          {t('evals.failureReasons', { reasons: res.failure_reasons.join('; ') })}
                        </div>
                      )}
                    </div>
                  ))}
                </>
              ) : (
                <div className="rounded-xl border border-dashed border-[var(--input)] bg-[var(--card)] p-10 text-center text-xs text-[var(--muted-foreground)]">
                  {t('evals.selectPrompt')}
                </div>
              )}
            </div>
          </div>
        )}

        {/* TAB 3: A/B Version Compare */}
        {tab === 'compare' && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="flex flex-wrap items-center gap-3 rounded-xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs">
              <div className="flex items-center gap-2">
                <span className="font-medium text-[var(--muted-foreground)]">{t('evals.compareBaseline')}</span>
                <select
                  value={runAId}
                  onChange={(e) => setRunAId(e.target.value)}
                  className="rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                >
                  <option value="">{t('evals.compareSelectA')}</option>
                  {runs.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.candidate_name} ({r.avg_score.toFixed(1)} · {r.decision})
                    </option>
                  ))}
                </select>
              </div>
              <ArrowRightLeft className="h-4 w-4 text-[var(--muted-foreground)]" />
              <div className="flex items-center gap-2">
                <span className="font-medium text-[var(--muted-foreground)]">{t('evals.compareCandidate')}</span>
                <select
                  value={runBId}
                  onChange={(e) => setRunBId(e.target.value)}
                  className="rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                >
                  <option value="">{t('evals.compareSelectB')}</option>
                  {runs.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.candidate_name} ({r.avg_score.toFixed(1)} · {r.decision})
                    </option>
                  ))}
                </select>
              </div>
              <button
                type="button"
                disabled={!runAId || !runBId}
                onClick={() => void handleCompare()}
                className="cursor-pointer rounded-lg bg-[#0F172A] px-4 py-1.5 font-medium text-white transition-colors hover:brightness-105 disabled:opacity-40"
              >
                {t('evals.compareBtn')}
              </button>
            </div>

            {compareResult && (
              <>
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                    <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareDeltaTitle')}</div>
                    <div
                      className={cn(
                        'mt-1 text-xl font-semibold tabular-nums',
                        compareResult.avg_score_delta >= 0 ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]',
                      )}
                    >
                      {compareResult.avg_score_delta >= 0 ? '+' : ''}
                      {compareResult.avg_score_delta.toFixed(1)}
                    </div>
                  </div>
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                    <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareTrendTitle')}</div>
                    <div className="mt-1 text-lg font-semibold tabular-nums">
                      <span className="text-[var(--success-foreground)]">{compareResult.improved_count}</span> /{' '}
                      <span className="text-[var(--error-foreground)]">{compareResult.regressed_count}</span> /{' '}
                      <span className="text-[var(--muted-foreground)]">{compareResult.unchanged_count}</span>
                    </div>
                  </div>
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                    <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareGateA')}</div>
                    <div className="mt-1 font-mono text-base font-bold">{compareResult.run_a.decision}</div>
                  </div>
                  <div className="rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                    <div className="text-[11px] text-[var(--muted-foreground)]">{t('evals.compareGateB')}</div>
                    <div className="mt-1 font-mono text-base font-bold">{compareResult.run_b.decision}</div>
                  </div>
                </div>

                <div className="overflow-hidden rounded-xl border border-[var(--border)] bg-[var(--card)]">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-[var(--border)] bg-[var(--secondary)] text-[var(--muted-foreground)]">
                      <tr>
                        <th className="px-4 py-2.5">{t('evals.colCase')}</th>
                        <th className="px-4 py-2.5">Run A</th>
                        <th className="px-4 py-2.5">Run B</th>
                        <th className="px-4 py-2.5">Delta</th>
                        <th className="px-4 py-2.5">{t('evals.colChange')}</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--border)] tabular-nums">
                      {(compareResult.cases ?? []).map((c) => (
                        <tr key={c.case_key}>
                          <td className="px-4 py-3">
                            <div className="font-mono font-semibold text-[var(--foreground)]">{c.case_key}</div>
                            <div className="line-clamp-1 text-[11px] text-[var(--muted-foreground)]">{c.input_message}</div>
                          </td>
                          <td className="px-4 py-3 font-mono">{c.score_a.toFixed(0)}</td>
                          <td className="px-4 py-3 font-mono">{c.score_b.toFixed(0)}</td>
                          <td
                            className={cn(
                              'px-4 py-3 font-mono font-semibold',
                              c.delta > 0 ? 'text-[var(--success-foreground)]' : c.delta < 0 ? 'text-[var(--error-foreground)]' : 'text-[var(--muted-foreground)]',
                            )}
                          >
                            {c.delta > 0 ? '+' : ''}
                            {c.delta.toFixed(0)}
                          </td>
                          <td className="px-4 py-3">
                            <span
                              className={cn(
                                'rounded px-2 py-0.5 text-[10px] font-semibold',
                                c.status === 'improved'
                                  ? 'bg-emerald-100 text-emerald-800'
                                  : c.status === 'regressed'
                                    ? 'bg-rose-100 text-rose-800'
                                    : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                              )}
                            >
                              {c.status}
                            </span>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            )}
          </div>
        )}

        {tab === 'replay' && (
          <div className="mx-auto max-w-5xl space-y-5 px-4 py-6 sm:px-6">
            <section className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5">
              <div className="flex flex-wrap items-start justify-between gap-2 border-b border-[var(--border)] pb-3">
                <div>
                  <h2 className="text-[14px] font-semibold text-[var(--foreground)]">{t('evals.replayTitle')}</h2>
                  <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('evals.replayDesc')}</p>
                </div>
                <span className="rounded-full bg-emerald-50 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700">
                  {t('evals.replayZeroSideEffectsBadge')}
                </span>
              </div>

              <div className="mt-4 grid gap-3 sm:grid-cols-3">
                <div className="sm:col-span-2">
                  <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                    {t('evals.replayConvIdLabel')}
                  </label>
                  <input
                    value={replayConvId}
                    onChange={(e) => setReplayConvId(e.target.value)}
                    placeholder={t('evals.replayConvIdPlaceholder')}
                    className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 font-mono text-xs focus:border-[var(--ring)] focus:outline-none"
                  />
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                      {t('evals.replayProfileLabel')}
                    </label>
                    <input
                      value={replayProfileSlug}
                      onChange={(e) => setReplayProfileSlug(e.target.value)}
                      placeholder="after-sales-specialist"
                      className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                      {t('evals.replayMaxTurnsLabel')}
                    </label>
                    <input
                      type="number"
                      min={1}
                      max={20}
                      value={replayMaxTurns}
                      onChange={(e) => setReplayMaxTurns(Number(e.target.value) || 5)}
                      className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                    />
                  </div>
                </div>
              </div>

              <div className="mt-3">
                <label className="mb-1 block text-[12px] font-medium text-[var(--foreground)]/85">
                  {t('evals.replayPromptLabel')}
                </label>
                <textarea
                  rows={3}
                  value={replayPrompt}
                  onChange={(e) => setReplayPrompt(e.target.value)}
                  placeholder={t('evals.promptOverridePlaceholder')}
                  className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs focus:border-[var(--ring)] focus:outline-none"
                />
              </div>

              <div className="mt-3 flex justify-end">
                <button
                  type="button"
                  disabled={!replayConvId.trim() || replayBusy}
                  onClick={() => void handleSafeReplay()}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-4 py-2 text-xs font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-40"
                >
                  {replayBusy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Play className="h-3.5 w-3.5" />}
                  {replayBusy ? t('evals.replayingBtn') : t('evals.replayRunBtn')}
                </button>
              </div>
            </section>

            {replayResult && (
              <div className="space-y-3">
                <div className="grid grid-cols-3 gap-3 rounded-2xl border border-[var(--border)] bg-[var(--card)] px-4 py-3 text-xs">
                  <div>
                    <div className="text-[var(--muted-foreground)]">{t('evals.replaySummaryTurns')}</div>
                    <div className="mt-0.5 text-base font-semibold text-[var(--foreground)] tabular-nums">
                      {replayResult.summary.total_turns}
                    </div>
                  </div>
                  <div>
                    <div className="text-[var(--muted-foreground)]">{t('evals.replaySummaryChanged')}</div>
                    <div className="mt-0.5 text-base font-semibold text-[var(--primary)] tabular-nums">
                      {replayResult.summary.changed_turns}
                    </div>
                  </div>
                  <div>
                    <div className="text-[var(--muted-foreground)]">{t('evals.replaySummarySimulated')}</div>
                    <div className="mt-0.5 text-base font-semibold text-amber-700 tabular-nums">
                      {replayResult.summary.simulated_tools}
                    </div>
                  </div>
                </div>

                {replayResult.turns.map((turn) => (
                  <div
                    key={turn.turn_index}
                    className="space-y-3 rounded-2xl border border-[var(--border)] bg-[var(--card)] p-4 text-xs"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-semibold text-[var(--foreground)]">
                        #{turn.turn_index} · {turn.visitor_message}
                      </span>
                      <div className="flex items-center gap-1.5">
                        {turn.simulated_write_tools.map((tool, i) => (
                          <span
                            key={`${tool.tool_name}-${i}`}
                            className="rounded-full bg-amber-50 px-2 py-0.5 font-mono text-[11px] font-medium text-amber-800"
                          >
                            {t('evals.replaySimulatedTag', { name: tool.tool_name })}
                          </span>
                        ))}
                        <span
                          className={cn(
                            'rounded px-2 py-0.5 text-[11px] font-medium',
                            turn.changed ? 'bg-sky-50 text-sky-700' : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                          )}
                        >
                          {turn.changed ? t('evals.replayChangedBadge') : t('evals.replayUnchangedBadge')}
                        </span>
                      </div>
                    </div>

                    <div className="grid gap-3 md:grid-cols-2">
                      <div className="rounded-xl border border-[var(--border)] bg-[var(--background)] p-3">
                        <div className="mb-1.5 text-[11px] font-semibold text-[var(--muted-foreground)]">
                          {t('evals.replayOriginalCol')}
                        </div>
                        <MarkdownBody content={turn.original_assistant || t('evals.emptyReply')} />
                      </div>
                      <div className="rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/5 p-3">
                        <div className="mb-1.5 text-[11px] font-semibold text-[var(--primary)]">
                          {t('evals.replayCandidateCol')}
                        </div>
                        <MarkdownBody content={turn.replay_assistant || t('evals.emptyReply')} />
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Run Experiment Modal */}
      {runModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('evals.runModalTitle')}</h3>
              <button type="button" onClick={() => setRunModalOpen(false)} className="rounded p-1 text-[var(--muted-foreground)]">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-3 text-xs">
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.candNameLabel')}</label>
                <input
                  value={candName}
                  onChange={(e) => setCandName(e.target.value)}
                  placeholder={t('evals.candNamePlaceholder')}
                  className="w-full rounded-lg border border-[var(--input)] px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">
                  {t('evals.promptOverrideLabel')}
                </label>
                <textarea
                  rows={3}
                  value={promptOverride}
                  onChange={(e) => setPromptOverride(e.target.value)}
                  placeholder={t('evals.promptOverridePlaceholder')}
                  className="w-full rounded-lg border border-[var(--input)] px-3 py-2 text-xs"
                />
              </div>
              <label className="flex items-center gap-2 text-[var(--foreground)]/85">
                <input
                  type="checkbox"
                  checked={judgeEnabled}
                  onChange={(e) => setJudgeEnabled(e.target.checked)}
                />
                {t('evals.enableJudge')}
              </label>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setRunModalOpen(false)}
                className="rounded-lg border border-[var(--input)] px-3.5 py-1.5 text-xs font-medium text-[var(--foreground)]/85"
              >
                {t('common.cancel')}
              </button>
              <button
                type="button"
                disabled={running}
                onClick={() => void handleRunExperiment()}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--primary)] px-4 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-50"
              >
                {running && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                {running ? t('evals.runningBtn') : t('evals.startRunBtn')}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Add Case Modal */}
      {caseModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-[var(--foreground)]">{t('evals.caseModalTitle')}</h3>
              <button type="button" onClick={() => setCaseModalOpen(false)} className="rounded p-1 text-[var(--muted-foreground)]">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-2.5 text-xs">
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseKeyLabel')}</label>
                  <input
                    value={newCaseKey}
                    onChange={(e) => setNewCaseKey(e.target.value)}
                    placeholder="invoice-reissue"
                    className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseCategoryLabel')}</label>
                  <select
                    value={newCategory}
                    onChange={(e) => setNewCategory(e.target.value)}
                    className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                  >
                    {Object.keys(CATEGORY_TONE).map((k) => (
                      <option key={k} value={k}>
                        {categoryMeta(k).label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseInputLabel')}</label>
                <textarea
                  rows={2}
                  value={newInput}
                  onChange={(e) => setNewInput(e.target.value)}
                  className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseRefLabel')}</label>
                <input
                  value={newRef}
                  onChange={(e) => setNewRef(e.target.value)}
                  className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                />
              </div>
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseMustContainLabel')}</label>
                  <input
                    value={newMustContain}
                    onChange={(e) => setNewMustContain(e.target.value)}
                    className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-[var(--foreground)]/85">{t('evals.caseMustNotContainLabel')}</label>
                  <input
                    value={newMustNotContain}
                    onChange={(e) => setNewMustNotContain(e.target.value)}
                    className="w-full rounded-lg border border-[var(--input)] px-2.5 py-1.5"
                  />
                </div>
              </div>
              <label className="flex items-center gap-2 pt-1 text-[var(--foreground)]/85">
                <input
                  type="checkbox"
                  checked={newCritical}
                  onChange={(e) => setNewCritical(e.target.checked)}
                />
                {t('evals.caseCriticalLabel')}
              </label>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setCaseModalOpen(false)}
                className="rounded-lg border border-[var(--input)] px-3.5 py-1.5 text-xs font-medium text-[var(--foreground)]/85"
              >
                {t('common.cancel')}
              </button>
              <button
                type="button"
                disabled={!newInput.trim()}
                onClick={() => void handleAddCase()}
                className="cursor-pointer rounded-lg bg-[var(--primary)] px-4 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
              >
                {t('evals.saveCaseBtn')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
