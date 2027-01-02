import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { ChevronDown, ChevronRight, FlaskConical, Play } from 'lucide-react'
import { Button, StatusDot } from '@vera/ui'
import { deskApi } from '@/lib/api'
import { useDeskContext } from '@/lib/deskContext'
import { useI18n, type MessageKey } from '@/i18n'
import type { EvalCase, EvalCaseResult, EvalDataset, EvalRun } from '@/lib/types'
import { cn } from '@/components/ui'
import { EvalDatasetCasesPanel } from '@/components/evals/EvalDatasetCasesPanel'
import { EvalRunsPanel } from '@/components/evals/EvalRunsPanel'
import { EvalRsiPanel } from '@/components/evals/EvalRsiPanel'
import { EvalPromptOptimizationPanel } from '@/components/evals/EvalPromptOptimizationPanel'
import { EvalJudgePanel } from '@/components/evals/EvalJudgePanel'
import { EvalReplayPanel } from '@/components/evals/EvalReplayPanel'
import { EvalComparePanel } from '@/components/evals/EvalComparePanel'
import { AddEvalCaseModal, RunEvalModal } from '@/components/evals/EvalModals'

const CATEGORY_KEYS: Record<string, MessageKey> = {
  policy_rag: 'evals.catPolicyRag',
  order_lookup: 'evals.catOrderLookup',
  approval_boundary: 'evals.catApprovalBoundary',
  refusal_anti_hallucination: 'evals.catRefusal',
  prompt_injection: 'evals.catPromptInjection',
  badcase_regression: 'evals.catBadcase',
}

export function DeskEvalsPage() {
  const { token } = useDeskContext()
  const { t } = useI18n()
  const [searchParams] = useSearchParams()
  const queryReplayId = searchParams.get('replay') || ''
  const [tab, setTab] = useState<'datasets' | 'runs' | 'compare' | 'replay' | 'judge' | 'rsi' | 'optimize'>(
    queryReplayId ? 'replay' : 'datasets',
  )
  const [labsOpen, setLabsOpen] = useState(Boolean(queryReplayId))
  const showLabTabs = labsOpen || tab === 'replay' || tab === 'judge' || tab === 'rsi' || tab === 'optimize'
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

  const categoryLabel = (category: string) => {
    const key = CATEGORY_KEYS[category]
    return key ? t(key) : category
  }

  const categoryOptions = Object.keys(CATEGORY_KEYS).map((k) => ({
    value: k,
    label: categoryLabel(k),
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

  const telemetryActive = Boolean(
    otlpTarget && otlpTarget !== 'disabled' && otlpTarget !== 'local_only',
  )

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--background)]">
      {/* Calm Single-Row Header */}
      <header className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--card)] px-4 py-1 sm:px-6 sm:py-0">
        <div className="flex items-center gap-5 overflow-x-auto">
          <h1 className="shrink-0 text-[15px] font-semibold tracking-tight text-[var(--foreground)]">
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
              {showLabTabs ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
            </button>
            {showLabTabs &&
              [
                { id: 'replay' as const, label: t('evals.tabReplay') },
                { id: 'judge' as const, label: t('evals.tabJudge') },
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
          <span className="hidden md:inline-flex" title={t('evals.telemetryTitle')}>
            <StatusDot
              tone={telemetryActive ? 'success' : 'neutral'}
              label={telemetryActive ? t('evals.telemetryConnected') : t('evals.telemetryLocal')}
            />
          </span>
          <Button variant="primary" size="sm" onClick={() => setRunModalOpen(true)}>
            <Play className="h-3.5 w-3.5" />
            {t('evals.runEval')}
          </Button>
        </div>
      </header>

      {notice && (
        <div className="border-b border-[var(--info-border)] bg-[var(--info-surface)] px-4 py-2 text-[13px] text-[var(--foreground)] sm:px-6">
          {notice}
        </div>
      )}

      {/* Body */}
      <div className="min-h-0 flex-1 overflow-y-auto bg-[var(--background)] px-4 py-6 sm:px-8">
        {tab === 'datasets' && (
          <EvalDatasetCasesPanel
            cases={cases}
            categoryLabel={categoryLabel}
            onAddCase={() => setCaseModalOpen(true)}
            onDeleteCase={async (id) => {
              await deskApi.deleteEvalCase(token, id)
              await refreshCasesAndRuns()
            }}
          />
        )}

        {tab === 'runs' && (
          <EvalRunsPanel
            runs={runs}
            activeRunId={activeRunId}
            runDetail={runDetail}
            categoryLabel={categoryLabel}
            onSelectRun={setActiveRunId}
          />
        )}

        {tab === 'compare' && <EvalComparePanel token={token} runs={runs} />}

        {tab === 'replay' && (
          <EvalReplayPanel token={token} initialConversationId={queryReplayId} onNotice={setNotice} />
        )}

        {tab === 'judge' && (
          <EvalJudgePanel token={token} runs={runs} onNotice={setNotice} />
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
