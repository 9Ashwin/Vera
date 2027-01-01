import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  FlaskConical,
  Play,
  Plus,
  ShieldAlert,
  Trash2,
  XCircle,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n, type MessageKey } from '@/i18n'
import { formatEvalSplitLabel, formatToolList } from '@/lib/labels'
import type {
  EvalCase,
  EvalCaseResult,
  EvalDataset,
  EvalRun,
} from '@/lib/types'
import { MarkdownBody } from '@/components/MarkdownMessage'
import { cn, formatTime } from '@/components/ui'
import { EvalRsiPanel } from '@/components/evals/EvalRsiPanel'
import { EvalPromptOptimizationPanel } from '@/components/evals/EvalPromptOptimizationPanel'
import { EvalReplayPanel } from '@/components/evals/EvalReplayPanel'
import { EvalComparePanel } from '@/components/evals/EvalComparePanel'
import { AddEvalCaseModal, RunEvalModal } from '@/components/evals/EvalModals'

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
  const { token } = useDeskContext()
  const { locale, t } = useI18n()
  const [searchParams] = useSearchParams()
  const queryReplayId = searchParams.get('replay') || ''
  const [tab, setTab] = useState<'datasets' | 'runs' | 'compare' | 'replay' | 'rsi' | 'optimize'>(
    queryReplayId ? 'replay' : 'datasets',
  )
  const [labsOpen, setLabsOpen] = useState(Boolean(queryReplayId))
  const showLabTabs = labsOpen || tab === 'replay' || tab === 'rsi' || tab === 'optimize'
  const [otlpTarget, setOtlpTarget] = useState('local_only')
  const [datasets, setDatasets] = useState<EvalDataset[]>([])
  const [activeDatasetId, setActiveDatasetId] = useState('')
  const [cases, setCases] = useState<EvalCase[]>([])
  const [runs, setRuns] = useState<EvalRun[]>([])
  const [activeRunId, setActiveRunId] = useState('')
  const [runDetail, setRunDetail] = useState<{ run: EvalRun; results: EvalCaseResult[] } | null>(null)
  const [running, setRunning] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [trialsCount, setTrialsCount] = useState(1)

  useEffect(() => {
    if (queryReplayId) {
      setTab('replay')
    }
  }, [queryReplayId])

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

  const categoryOptions = Object.keys(CATEGORY_TONE).map((k) => ({
    value: k,
    label: categoryMeta(k).label,
  }))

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
  }, [token, activeDatasetId, activeRunId])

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
        trials: trialsCount,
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
      must_contain: newMustContain.split(',').map((s) => s.trim()).filter(Boolean),
      must_not_contain: newMustNotContain.split(',').map((s) => s.trim()).filter(Boolean),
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
            <button
              type="button"
              aria-expanded={showLabTabs}
              onClick={() => setLabsOpen((v) => !v)}
              className={cn(
                'inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md border px-2 py-1 text-[12px] font-medium transition-colors',
                showLabTabs
                  ? 'border-[var(--border)] bg-[var(--secondary)] text-[var(--foreground)]'
                  : 'border-transparent text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
              )}
            >
              <FlaskConical className="h-3.5 w-3.5" />
              <span>{t('evals.labsToggle')}</span>
              {showLabTabs ? (
                <ChevronDown className="h-3 w-3" />
              ) : (
                <ChevronRight className="h-3 w-3" />
              )}
            </button>
            {showLabTabs &&
              [
                { id: 'replay' as const, label: t('evals.tabReplay') },
                { id: 'rsi' as const, label: t('evals.tabRsi') },
                { id: 'optimize' as const, label: t('evals.tabOptimize') },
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
                otlpTarget && otlpTarget !== 'disabled' && otlpTarget !== 'local_only'
                  ? 'bg-emerald-500'
                  : 'bg-[#94A3B8]',
              )}
            />
            {otlpTarget && otlpTarget !== 'disabled' && otlpTarget !== 'local_only'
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
                        {c.split && (
                          <span
                            className={cn(
                              'rounded px-1.5 py-0.5 font-mono text-[10px] font-medium',
                              c.split === 'holdout'
                                ? 'bg-indigo-50 text-indigo-700'
                                : c.split === 'regression'
                                  ? 'bg-amber-50 text-amber-800'
                                  : c.split === 'challenge'
                                    ? 'bg-slate-100 text-slate-700'
                                    : 'bg-emerald-50 text-emerald-700',
                            )}
                          >
                            {formatEvalSplitLabel(c.split, locale)}
                          </span>
                        )}
                        {c.fact_grounding_enabled && (
                          <span className="rounded bg-cyan-50 px-1.5 py-0.5 text-[10px] font-medium text-cyan-800">
                            {t('evals.groundingBadge')}
                          </span>
                        )}
                        {c.tool_calls_dag && c.tool_calls_dag.length > 0 && (
                          <span className="rounded bg-violet-50 px-1.5 py-0.5 font-mono text-[10px] font-medium text-violet-700">
                            {t('evals.dagBadge')}
                          </span>
                        )}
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
                            {t('evals.expectedTools', { tools: formatToolList(c.expected_tools, locale) })}
                          </span>
                        )}
                        {c.forbidden_tools?.length > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 font-mono text-[var(--error-foreground)]">
                            {t('evals.forbiddenTools', { tools: formatToolList(c.forbidden_tools, locale) })}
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
                    <div className="mt-1 truncate font-mono text-[10px] text-[var(--muted-foreground)]">
                      {r.prompt_sha256
                        ? t('evals.promptRevision', { sha: r.prompt_sha256.slice(0, 12) })
                        : t('evals.promptRevisionLegacy')}
                    </div>
                    <div className="mt-1.5 flex items-center justify-between text-[10px] text-[var(--muted-foreground)]">
                      <span>{r.judge_enabled ? t('evals.modeDual') : t('evals.modeRuleOnly')}</span>
                      <span>
                        {t('evals.passMetrics', {
                          passAt: `${((r.pass_at_k ?? 0) * 100).toFixed(0)}%`,
                          passPow: `${((r.pass_pow_k ?? 0) * 100).toFixed(0)}%`,
                        })}
                      </span>
                      <span>{formatTime(r.created_at)}</span>
                    </div>
                  </button>
                ))
              )}
            </div>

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
                        <div className="mt-1 font-mono text-[10px] text-[var(--muted-foreground)]">
                          {runDetail.run.prompt_sha256
                            ? t('evals.promptRevision', { sha: runDetail.run.prompt_sha256.slice(0, 12) })
                            : t('evals.promptRevisionLegacy')}
                          {runDetail.run.recommendation_sha256
                            ? ` · ${t('evals.recommendationRevision', { sha: runDetail.run.recommendation_sha256.slice(0, 12) })}`
                            : ''}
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
                      {res.atomic_checks && res.atomic_checks.length > 0 && (
                        <div className="mt-2 flex flex-wrap gap-1.5">
                          <span className="text-[10px] font-medium text-[var(--muted-foreground)]">
                            {t('evals.atomicChecksLabel')}:
                          </span>
                          {res.atomic_checks.map((chk) => (
                            <span
                              key={chk.id}
                              title={chk.evidence}
                              className={cn(
                                'rounded px-1.5 py-0.5 font-mono text-[10px] font-semibold',
                                chk.verdict === 'PASS'
                                  ? 'bg-emerald-50 text-emerald-700'
                                  : chk.verdict === 'FAIL'
                                    ? 'bg-rose-50 text-rose-700'
                                    : 'bg-amber-50 text-amber-800',
                              )}
                            >
                              {chk.id}: {chk.verdict}
                            </span>
                          ))}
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

        {tab === 'compare' && <EvalComparePanel token={token} runs={runs} />}

        {tab === 'replay' && (
          <EvalReplayPanel token={token} initialConversationId={queryReplayId} onNotice={setNotice} />
        )}

        {tab === 'rsi' && (
          <EvalRsiPanel
            token={token}
            activeDatasetId={activeDatasetId}
            trialsCount={trialsCount}
            onNotice={setNotice}
            onCasesOrRunsChanged={refreshCasesAndRuns}
          />
        )}

        {tab === 'optimize' && (
          <EvalPromptOptimizationPanel
            token={token}
            activeDatasetId={activeDatasetId}
            runs={runs}
            onNotice={setNotice}
            onRunsChanged={refreshCasesAndRuns}
          />
        )}
      </div>

      <RunEvalModal
        open={runModalOpen}
        candName={candName}
        promptOverride={promptOverride}
        trialsCount={trialsCount}
        judgeEnabled={judgeEnabled}
        running={running}
        onClose={() => setRunModalOpen(false)}
        onCandNameChange={setCandName}
        onPromptOverrideChange={setPromptOverride}
        onTrialsCountChange={setTrialsCount}
        onJudgeEnabledChange={setJudgeEnabled}
        onSubmit={() => void handleRunExperiment()}
      />

      <AddEvalCaseModal
        open={caseModalOpen}
        categoryOptions={categoryOptions}
        newCaseKey={newCaseKey}
        newCategory={newCategory}
        newInput={newInput}
        newRef={newRef}
        newMustContain={newMustContain}
        newMustNotContain={newMustNotContain}
        newCritical={newCritical}
        onClose={() => setCaseModalOpen(false)}
        onCaseKeyChange={setNewCaseKey}
        onCategoryChange={setNewCategory}
        onInputChange={setNewInput}
        onRefChange={setNewRef}
        onMustContainChange={setNewMustContain}
        onMustNotContainChange={setNewMustNotContain}
        onCriticalChange={setNewCritical}
        onSubmit={() => void handleAddCase()}
      />
    </div>
  )
}
