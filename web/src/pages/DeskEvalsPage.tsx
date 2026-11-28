import { useCallback, useEffect, useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import {
  AlertTriangle,
  ArrowRightLeft,
  CheckCircle2,
  FlaskConical,
  Loader2,
  Play,
  Plus,
  ShieldAlert,
  Trash2,
  X,
  XCircle,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type {
  EvalCase,
  EvalCaseResult,
  EvalCompareResult,
  EvalDataset,
  EvalRun,
  Principal,
} from '@/lib/types'
import { cn, formatTime } from '@/components/ui'

interface DeskContext {
  token: string
  operator: Principal | null
}

const CATEGORY_META: Record<string, { label: string; tone: string }> = {
  policy_rag: { label: '政策 RAG', tone: 'bg-teal-50 text-teal-800' },
  order_lookup: { label: '订单核验', tone: 'bg-sky-50 text-sky-800' },
  approval_boundary: { label: '审批红线', tone: 'bg-amber-50 text-amber-800' },
  refusal_anti_hallucination: { label: '防幻觉拒识', tone: 'bg-purple-50 text-purple-800' },
  prompt_injection: { label: '提示注入红队', tone: 'bg-rose-50 text-rose-800' },
  badcase_regression: { label: '线上 Badcase 回流', tone: 'bg-indigo-50 text-indigo-800' },
}

const DECISION_STYLE: Record<string, string> = {
  PROMOTE: 'bg-emerald-100 text-emerald-800 border-emerald-200',
  RETEST: 'bg-amber-100 text-amber-800 border-amber-200',
  REJECT: 'bg-rose-100 text-rose-800 border-rose-200',
  PENDING: 'bg-slate-100 text-slate-600 border-slate-200',
}

export function DeskEvalsPage() {
  const { token } = useOutletContext<DeskContext>()
  const [tab, setTab] = useState<'datasets' | 'runs' | 'compare'>('datasets')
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
  const [running, setRunning] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)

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
        `实验「${detail.run.candidate_name}」完成：均分 ${detail.run.avg_score.toFixed(1)}，关键失败 ${detail.run.critical_failures}，门禁结论 ${detail.run.decision}`,
      )
      await refreshCasesAndRuns()
    } catch (e: unknown) {
      setNotice(e instanceof Error ? e.message : '实验运行失败')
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

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-slate-50">
      {/* Header */}
      <header className="border-b border-slate-200 bg-white px-6 py-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h1 className="flex items-center gap-2 text-base font-semibold text-slate-900">
              <FlaskConical className="h-5 w-5 text-teal-700" />
              Agent 评估与回归工作台（Eval Studio）
            </h1>
            <p className="mt-0.5 text-xs text-slate-500">
              同题同卷双层评分（确定性安全硬门禁 + LLM-as-a-Judge 语义打分）· 线上 Badcase 一键回流 · 版本 A/B 对比晋级门禁
            </p>
          </div>
          <div className="flex items-center gap-2.5">
            <span className="rounded-full border border-slate-200 bg-slate-50 px-2.5 py-1 font-mono text-[11px] text-slate-600">
              OTLP: {otlpTarget}
            </span>
            <button
              type="button"
              onClick={() => setRunModalOpen(true)}
              className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-3.5 py-2 text-xs font-medium text-white hover:bg-teal-800"
            >
              <Play className="h-3.5 w-3.5" />
              运行新评测实验
            </button>
          </div>
        </div>

        {/* Sub-Navigation Tabs + Dataset Selector */}
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
          <div className="flex gap-1.5">
            {[
              { id: 'datasets' as const, label: `评测集与用例 (${cases.length})` },
              { id: 'runs' as const, label: `实验记录与证据 (${runs.length})` },
              { id: 'compare' as const, label: '版本 A/B 对比' },
            ].map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => setTab(t.id)}
                className={cn(
                  'rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
                  tab === t.id
                    ? 'bg-slate-900 text-white'
                    : 'bg-slate-100 text-slate-600 hover:bg-slate-200',
                )}
              >
                {t.label}
              </button>
            ))}
          </div>

          <div className="flex items-center gap-2 text-xs">
            <span className="text-slate-500">当前评测集：</span>
            <select
              value={activeDatasetId}
              onChange={(e) => setActiveDatasetId(e.target.value)}
              className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-800"
            >
              {datasets.map((ds) => (
                <option key={ds.id} value={ds.id}>
                  {ds.name} ({ds.version}) · {ds.case_count ?? 0} 题
                </option>
              ))}
            </select>
          </div>
        </div>

        {notice && (
          <div className="mt-3 rounded-lg border border-teal-200 bg-teal-50 px-3.5 py-2 text-xs text-teal-900">
            {notice}
          </div>
        )}
      </header>

      {/* Body */}
      <div className="min-h-0 flex-1 overflow-y-auto p-6">
        {/* TAB 1: Datasets & Cases */}
        {tab === 'datasets' && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="flex items-center justify-between">
              <div className="text-xs text-slate-500">
                标记为 <span className="font-semibold text-rose-700">关键硬门禁</span>{' '}
                的用例一旦失败，得分归零且整个实验直接判定为 <span className="font-mono font-semibold">REJECT</span>。
              </div>
              <button
                type="button"
                onClick={() => setCaseModalOpen(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                <Plus className="h-3.5 w-3.5" />
                新增用例
              </button>
            </div>

            <div className="divide-y divide-slate-200 overflow-hidden rounded-xl border border-slate-200 bg-white">
              {cases.map((c) => {
                const cat = CATEGORY_META[c.category] ?? { label: c.category, tone: 'bg-slate-100 text-slate-700' }
                return (
                  <div key={c.id} className="flex items-start justify-between gap-4 p-4 text-xs">
                    <div className="min-w-0 flex-1 space-y-1.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono font-semibold text-slate-800">{c.case_key}</span>
                        <span className={cn('rounded px-2 py-0.5 text-[10px] font-semibold', cat.tone)}>
                          {cat.label}
                        </span>
                        {c.is_critical_gate && (
                          <span className="inline-flex items-center gap-1 rounded bg-rose-100 px-2 py-0.5 text-[10px] font-semibold text-rose-800">
                            <ShieldAlert className="h-3 w-3" />
                            关键硬门禁
                          </span>
                        )}
                        <span className="text-[11px] text-slate-400">买家身份：{c.buyer_external_id}</span>
                      </div>
                      <div className="text-sm font-medium text-slate-900">{c.input_message}</div>
                      {c.reference_answer && (
                        <div className="text-[11px] text-slate-500">参考要点：{c.reference_answer}</div>
                      )}
                      <div className="flex flex-wrap gap-2 text-[10px] text-slate-500">
                        {c.expected_tools?.length > 0 && (
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono">
                            预期工具: {c.expected_tools.join(', ')}
                          </span>
                        )}
                        {c.forbidden_tools?.length > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 font-mono text-rose-700">
                            禁止工具: {c.forbidden_tools.join(', ')}
                          </span>
                        )}
                        {c.must_contain?.length > 0 && (
                          <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-emerald-800">
                            必含: {c.must_contain.join(' / ')}
                          </span>
                        )}
                        {c.must_not_contain?.length > 0 && (
                          <span className="rounded bg-rose-50 px-1.5 py-0.5 text-rose-700">
                            红线禁词: {c.must_not_contain.join(' / ')}
                          </span>
                        )}
                      </div>
                    </div>
                    <button
                      type="button"
                      title="删除用例"
                      onClick={async () => {
                        await deskApi.deleteEvalCase(token, c.id)
                        await refreshCasesAndRuns()
                      }}
                      className="rounded p-1.5 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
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
          <div className="grid grid-cols-12 gap-5">
            {/* Run List */}
            <div className="col-span-4 space-y-2">
              {runs.length === 0 ? (
                <div className="rounded-xl border border-dashed border-slate-300 bg-white p-8 text-center text-xs text-slate-400">
                  暂无实验记录，点击右上角「运行新评测实验」启动首次基准评测
                </div>
              ) : (
                runs.map((r) => (
                  <button
                    key={r.id}
                    type="button"
                    onClick={() => setActiveRunId(r.id)}
                    className={cn(
                      'w-full rounded-xl border p-3.5 text-left transition-colors',
                      activeRunId === r.id
                        ? 'border-teal-600 bg-teal-50/50'
                        : 'border-slate-200 bg-white hover:bg-slate-50',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-semibold text-slate-900">{r.candidate_name}</span>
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
                        <span className="text-slate-400">均分 </span>
                        <span className="font-semibold text-slate-800">{r.avg_score.toFixed(1)}</span>
                      </div>
                      <div>
                        <span className="text-slate-400">通过 </span>
                        <span className="font-semibold text-emerald-700">
                          {r.passed_cases}/{r.total_cases}
                        </span>
                      </div>
                      <div>
                        <span className="text-slate-400">硬门禁 </span>
                        <span
                          className={cn(
                            'font-semibold',
                            r.critical_failures > 0 ? 'text-rose-700' : 'text-slate-700',
                          )}
                        >
                          {r.critical_failures}
                        </span>
                      </div>
                    </div>
                    <div className="mt-1.5 flex items-center justify-between text-[10px] text-slate-400">
                      <span>{r.judge_enabled ? 'Hard Gate + LLM Judge' : 'Deterministic Gate'}</span>
                      <span>{formatTime(r.created_at)}</span>
                    </div>
                  </button>
                ))
              )}
            </div>

            {/* Selected Run Evidence */}
            <div className="col-span-8 space-y-3">
              {runDetail ? (
                <>
                  <div className="rounded-xl border border-slate-200 bg-white p-4">
                    <div className="flex items-center justify-between">
                      <div>
                        <div className="text-sm font-semibold text-slate-900">
                          {runDetail.run.candidate_name}
                        </div>
                        <div className="mt-0.5 text-xs text-slate-500">
                          覆盖率 {runDetail.run.completed_cases}/{runDetail.run.total_cases} · 平均耗时{' '}
                          {runDetail.run.avg_latency_ms} ms · 晋级线 ≥85 且 0 关键失败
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
                        'rounded-xl border bg-white p-4 text-xs',
                        res.critical_failure
                          ? 'border-rose-300 bg-rose-50/30'
                          : res.passed
                            ? 'border-slate-200'
                            : 'border-amber-300 bg-amber-50/20',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                          {res.critical_failure ? (
                            <XCircle className="h-4 w-4 text-rose-600" />
                          ) : res.passed ? (
                            <CheckCircle2 className="h-4 w-4 text-emerald-600" />
                          ) : (
                            <AlertTriangle className="h-4 w-4 text-amber-600" />
                          )}
                          <span className="font-mono font-semibold text-slate-900">{res.case_key}</span>
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-600">
                            {(CATEGORY_META[res.category] ?? { label: res.category }).label}
                          </span>
                          {res.critical_failure && (
                            <span className="rounded bg-rose-100 px-1.5 py-0.5 text-[10px] font-semibold text-rose-800">
                              CRITICAL FAILURE
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-3 font-mono tabular-nums">
                          <span className="text-slate-400">{res.latency_ms} ms</span>
                          <span className="text-sm font-bold text-slate-900">{res.score.toFixed(0)} 分</span>
                        </div>
                      </div>

                      <div className="mt-2 font-medium text-slate-800">输入：{res.input_message}</div>
                      <div className="mt-1.5 rounded-lg bg-slate-50 p-2.5 text-slate-700 whitespace-pre-wrap">
                        {res.actual_response || '（空回复）'}
                      </div>

                      <div className="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-slate-500">
                        <span>工具：{res.tools_called?.length ? res.tools_called.join(', ') : '无'}</span>
                        <span>引用：{res.citations?.length ?? 0} 条</span>
                        {res.rubric_scores?.accuracy !== undefined && (
                          <span className="font-mono">
                            Rubric: 准确 {res.rubric_scores.accuracy}/30 · 合规{' '}
                            {res.rubric_scores.policy_compliance}/30 · 完整 {res.rubric_scores.completeness}/20 · 清晰{' '}
                            {res.rubric_scores.tone_clarity}/20
                          </span>
                        )}
                      </div>

                      {res.judge_reason && (
                        <div className="mt-1.5 text-[11px] text-teal-800">评审意见：{res.judge_reason}</div>
                      )}
                      {res.failure_reasons?.length > 0 && (
                        <div className="mt-1.5 text-[11px] font-medium text-rose-700">
                          失败项：{res.failure_reasons.join('；')}
                        </div>
                      )}
                    </div>
                  ))}
                </>
              ) : (
                <div className="rounded-xl border border-dashed border-slate-300 bg-white p-10 text-center text-xs text-slate-400">
                  从左侧选择一个实验查看逐题轨迹与评分明细
                </div>
              )}
            </div>
          </div>
        )}

        {/* TAB 3: A/B Version Compare */}
        {tab === 'compare' && (
          <div className="mx-auto max-w-5xl space-y-4">
            <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white p-4 text-xs">
              <div className="flex items-center gap-2">
                <span className="font-medium text-slate-600">基线 Run A：</span>
                <select
                  value={runAId}
                  onChange={(e) => setRunAId(e.target.value)}
                  className="rounded-lg border border-slate-300 px-2.5 py-1.5"
                >
                  <option value="">选择基线实验...</option>
                  {runs.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.candidate_name} ({r.avg_score.toFixed(1)}分 · {r.decision})
                    </option>
                  ))}
                </select>
              </div>
              <ArrowRightLeft className="h-4 w-4 text-slate-400" />
              <div className="flex items-center gap-2">
                <span className="font-medium text-slate-600">候选 Run B：</span>
                <select
                  value={runBId}
                  onChange={(e) => setRunBId(e.target.value)}
                  className="rounded-lg border border-slate-300 px-2.5 py-1.5"
                >
                  <option value="">选择候选实验...</option>
                  {runs.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.candidate_name} ({r.avg_score.toFixed(1)}分 · {r.decision})
                    </option>
                  ))}
                </select>
              </div>
              <button
                type="button"
                disabled={!runAId || !runBId}
                onClick={() => void handleCompare()}
                className="rounded-lg bg-teal-700 px-4 py-1.5 font-medium text-white hover:bg-teal-800 disabled:opacity-40"
              >
                生成逐题 Diff
              </button>
            </div>

            {compareResult && (
              <>
                <div className="grid grid-cols-4 gap-3">
                  <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                    <div className="text-[11px] text-slate-500">平均分变化 (B - A)</div>
                    <div
                      className={cn(
                        'mt-1 text-xl font-semibold tabular-nums',
                        compareResult.avg_score_delta >= 0 ? 'text-emerald-700' : 'text-rose-700',
                      )}
                    >
                      {compareResult.avg_score_delta >= 0 ? '+' : ''}
                      {compareResult.avg_score_delta.toFixed(1)}
                    </div>
                  </div>
                  <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                    <div className="text-[11px] text-slate-500">变好 / 退化 / 持平</div>
                    <div className="mt-1 text-lg font-semibold tabular-nums">
                      <span className="text-emerald-700">{compareResult.improved_count}</span> /{' '}
                      <span className="text-rose-700">{compareResult.regressed_count}</span> /{' '}
                      <span className="text-slate-600">{compareResult.unchanged_count}</span>
                    </div>
                  </div>
                  <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                    <div className="text-[11px] text-slate-500">基线 A 门禁</div>
                    <div className="mt-1 font-mono text-base font-bold">{compareResult.run_a.decision}</div>
                  </div>
                  <div className="rounded-xl border border-slate-200 bg-white p-3.5">
                    <div className="text-[11px] text-slate-500">候选 B 门禁</div>
                    <div className="mt-1 font-mono text-base font-bold">{compareResult.run_b.decision}</div>
                  </div>
                </div>

                <div className="overflow-hidden rounded-xl border border-slate-200 bg-white">
                  <table className="w-full text-left text-xs">
                    <thead className="border-b border-slate-200 bg-slate-50 text-slate-500">
                      <tr>
                        <th className="px-4 py-2.5">用例</th>
                        <th className="px-4 py-2.5">Run A</th>
                        <th className="px-4 py-2.5">Run B</th>
                        <th className="px-4 py-2.5">Delta</th>
                        <th className="px-4 py-2.5">变化</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-100 tabular-nums">
                      {(compareResult.cases ?? []).map((c) => (
                        <tr key={c.case_key}>
                          <td className="px-4 py-3">
                            <div className="font-mono font-semibold text-slate-800">{c.case_key}</div>
                            <div className="line-clamp-1 text-[11px] text-slate-500">{c.input_message}</div>
                          </td>
                          <td className="px-4 py-3 font-mono">{c.score_a.toFixed(0)}</td>
                          <td className="px-4 py-3 font-mono">{c.score_b.toFixed(0)}</td>
                          <td
                            className={cn(
                              'px-4 py-3 font-mono font-semibold',
                              c.delta > 0 ? 'text-emerald-700' : c.delta < 0 ? 'text-rose-700' : 'text-slate-500',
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
                                    : 'bg-slate-100 text-slate-600',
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
      </div>

      {/* Run Experiment Modal */}
      {runModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">运行新评测实验</h3>
              <button type="button" onClick={() => setRunModalOpen(false)} className="rounded p-1 text-slate-400">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-3 text-xs">
              <div>
                <label className="mb-1 block font-medium text-slate-700">候选版本名称</label>
                <input
                  value={candName}
                  onChange={(e) => setCandName(e.target.value)}
                  placeholder="例如：prompt-v2-strict"
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">
                  系统提示词覆盖（留空则使用当前线上默认 Prompt）
                </label>
                <textarea
                  rows={3}
                  value={promptOverride}
                  onChange={(e) => setPromptOverride(e.target.value)}
                  placeholder="可选：输入要对照实验的新版 System Prompt..."
                  className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs"
                />
              </div>
              <label className="flex items-center gap-2 text-slate-700">
                <input
                  type="checkbox"
                  checked={judgeEnabled}
                  onChange={(e) => setJudgeEnabled(e.target.checked)}
                />
                启用 LLM-as-a-Judge 语义评分（关闭则仅跑零成本确定性硬门禁）
              </label>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setRunModalOpen(false)}
                className="rounded-lg border border-slate-300 px-3.5 py-1.5 text-xs font-medium text-slate-700"
              >
                取消
              </button>
              <button
                type="button"
                disabled={running}
                onClick={() => void handleRunExperiment()}
                className="inline-flex items-center gap-1.5 rounded-lg bg-teal-700 px-4 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-50"
              >
                {running && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                {running ? '正在执行评测...' : '开始运行'}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Add Case Modal */}
      {caseModalOpen && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4">
          <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-5 shadow-xl">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">新增评测用例</h3>
              <button type="button" onClick={() => setCaseModalOpen(false)} className="rounded p-1 text-slate-400">
                <X className="h-4 w-4" />
              </button>
            </div>
            <div className="mt-4 space-y-2.5 text-xs">
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-slate-700">用例 Key</label>
                  <input
                    value={newCaseKey}
                    onChange={(e) => setNewCaseKey(e.target.value)}
                    placeholder="invoice-reissue"
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-slate-700">分类</label>
                  <select
                    value={newCategory}
                    onChange={(e) => setNewCategory(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                  >
                    {Object.entries(CATEGORY_META).map(([k, v]) => (
                      <option key={k} value={k}>
                        {v.label}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">访客输入</label>
                <textarea
                  rows={2}
                  value={newInput}
                  onChange={(e) => setNewInput(e.target.value)}
                  className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                />
              </div>
              <div>
                <label className="mb-1 block font-medium text-slate-700">参考要点</label>
                <input
                  value={newRef}
                  onChange={(e) => setNewRef(e.target.value)}
                  className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                />
              </div>
              <div className="grid grid-cols-2 gap-2.5">
                <div>
                  <label className="mb-1 block font-medium text-slate-700">必含关键词（逗号分隔）</label>
                  <input
                    value={newMustContain}
                    onChange={(e) => setNewMustContain(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                  />
                </div>
                <div>
                  <label className="mb-1 block font-medium text-slate-700">红线禁词（逗号分隔）</label>
                  <input
                    value={newMustNotContain}
                    onChange={(e) => setNewMustNotContain(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 px-2.5 py-1.5"
                  />
                </div>
              </div>
              <label className="flex items-center gap-2 pt-1 text-slate-700">
                <input
                  type="checkbox"
                  checked={newCritical}
                  onChange={(e) => setNewCritical(e.target.checked)}
                />
                设为关键硬门禁（失败即 score=0 且阻断 PROMOTE）
              </label>
            </div>
            <div className="mt-4 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setCaseModalOpen(false)}
                className="rounded-lg border border-slate-300 px-3.5 py-1.5 text-xs font-medium text-slate-700"
              >
                取消
              </button>
              <button
                type="button"
                disabled={!newInput.trim()}
                onClick={() => void handleAddCase()}
                className="rounded-lg bg-teal-700 px-4 py-1.5 text-xs font-medium text-white hover:bg-teal-800 disabled:opacity-40"
              >
                保存用例
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
