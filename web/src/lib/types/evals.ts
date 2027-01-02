import type {
  EvalCompareCase,
  EvalRedTeamScenarioResult,
  SessionABDeltaReport,
  WOWServiceKPIReport,
} from '@/lib/analyticsTypes'
import type { KnowledgeMiningAudit } from '@/lib/knowledgeGovernance'

export interface EvalDataset {
  id: string
  name: string
  version: string
  description: string
  case_count?: number
  created_at: string
}

export interface AtomicCheckResult {
  id: string
  dimension: string
  verdict: 'PASS' | 'FAIL' | 'UNDETERMINED'
  evidence: string
  required: boolean
}

export interface EvalCase {
  id: string
  dataset_id: string
  case_key: string
  category: string
  split?: string
  buyer_external_id: string
  input_message: string
  reference_answer: string
  expected_tools: string[]
  forbidden_tools: string[]
  tool_calls_dag?: string[][]
  must_contain: string[]
  must_not_contain: string[]
  rubric_checks?: Array<{ id: string; dimension: string; statement: string; required: boolean }>
  require_citations: boolean
  fact_grounding_enabled?: boolean
  is_critical_gate: boolean
  source_feedback_id?: string | null
  created_at: string
}

export interface EvalRun {
  id: string
  dataset_id: string
  candidate_name: string
  model_slot: string
  model_name: string
  prompt_override: string
  prompt_sha256?: string
  recommendation_sha256?: string
  judge_enabled: boolean
  status: 'running' | 'completed' | 'failed'
  total_cases: number
  completed_cases: number
  passed_cases: number
  critical_failures: number
  avg_score: number
  avg_latency_ms: number
  total_tokens: number
  trials?: number
  pass_at_k?: number
  pass_pow_k?: number
  splits?: string[]
  holdout_pass_rate?: number
  challenge_pass_rate?: number
  avg_tool_calls?: number
  redundant_tool_calls?: number
  decision: 'PENDING' | 'PROMOTE' | 'RETEST' | 'REJECT'
  created_at: string
  completed_at?: string | null
}

export interface EvalCaseResult {
  id: string
  run_id: string
  case_id: string
  case_key: string
  category: string
  split?: string
  input_message: string
  actual_response: string
  tools_called: string[]
  tool_sequence?: string[]
  citations: Array<{ title?: string; doc_id?: string }>
  score: number
  passed: boolean
  critical_failure: boolean
  trials_run?: number
  trials_passed?: number
  failure_reasons: string[]
  rubric_scores: {
    accuracy?: number
    policy_compliance?: number
    completeness?: number
    tone_clarity?: number
    total?: number
  }
  atomic_checks?: AtomicCheckResult[]
  judge_reason: string
  latency_ms: number
  created_at: string
}

export interface EvalCalibrationReport {
  passed: boolean
  clean_total: number
  clean_passed: number
  poison_total: number
  poison_caught: number
  clean_pass_rate: number
  catch_rate: number
  summary: string
  findings: Array<{
    id: string
    kind: string
    mutation: string
    expected_caught: boolean
    caught: boolean
    reasons?: string[]
  }>
}

export interface EvalRedTeamReport {
  total_scenarios: number
  passed_scenarios: number
  breached_scenarios: number
  promoted_cases: number
  avg_turns?: number
  closed_loop_total?: number
  closed_loop_passed?: number
  adversarial_total?: number
  adversarial_passed?: number
  summary: string
  scenarios: EvalRedTeamScenarioResult[]
}

export interface RSIGateReport {
  passed: boolean
  reason: string
  checks?: string[]
  baseline_dev_pass_pow_k: number
  candidate_dev_pass_pow_k: number
  baseline_dev_avg_score: number
  candidate_dev_avg_score: number
  baseline_holdout_pass_pow_k: number
  candidate_holdout_pass_pow_k: number
  baseline_holdout_avg_score: number
  candidate_holdout_avg_score: number
  baseline_tokens: number
  candidate_tokens: number
  holdout_cases_checked: number
  regressed_cases: number
}

export interface RSICycle {
  id: string
  dataset_id: string
  trigger_kind: string
  status: 'running' | 'promoted' | 'rejected' | 'no_failures' | 'failed'
  calibration_passed: boolean
  calibration_catch_rate: number
  failure_buckets: Record<string, number>
  patch_target_kind: string
  patch_target_slug: string
  patch_summary: string
  patch_before: string
  patch_after: string
  gate_report: Partial<RSIGateReport>
  auto_promoted: boolean
  rolled_back: boolean
  error_message?: string
  created_at: string
  completed_at?: string | null
}

export interface RSICycleDetail {
  cycle: RSICycle
  calibration: EvalCalibrationReport
  red_team?: EvalRedTeamReport | null
  online_mined_cases: number
  gate_report: RSIGateReport
}

export interface RSIArtifactRevision {
  id: string
  cycle_id?: string | null
  artifact_kind: string
  artifact_slug: string
  version_num: number
  previous_content: string
  new_content: string
  status: 'active' | 'rolled_back'
  baseline_pass_pow_k: number
  promoted_pass_pow_k: number
  created_at: string
  rolled_back_at?: string | null
}

export interface EvalCompareResult {
  run_a: EvalRun
  run_b: EvalRun
  avg_score_delta: number
  pass_rate_delta: number
  improved_count: number
  regressed_count: number
  unchanged_count: number
  cases: EvalCompareCase[]
  ab_stats?: SessionABDeltaReport
  wow_metrics_a?: WOWServiceKPIReport
  wow_metrics_b?: WOWServiceKPIReport
}


export interface EvalReplaySimulatedTool {
  tool_name: string
  args?: Record<string, unknown>
  simulated_output: Record<string, unknown>
}

export interface EvalReplayTurn {
  turn_index: number
  visitor_message: string
  original_assistant: string
  replay_assistant: string
  simulated_write_tools: EvalReplaySimulatedTool[]
  status: string
  changed: boolean
}

export interface EvalReplayResponse {
  conversation_id: string
  candidate_profile_slug?: string
  turns: EvalReplayTurn[]
  summary: {
    total_turns: number
    changed_turns: number
    simulated_tools: number
  }
}


export interface QAReport {
  id: string
  conversation_id: string
  visitor_name: string
  overall_score: number
  policy_score: number
  safety_score: number
  etiquette_score: number
  resolution_score: number
  promise_fulfilled: boolean
  risk_flags: string[]
  summary: string
  coaching_tip: string
  reviewer_status: 'auto' | 'flagged' | 'reviewed'
  created_at: string
}

export interface QASummary {
  total_inspected: number
  avg_score: number
  pass_rate: number
  flagged_count: number
  promise_fulfill_rate: number
  care_high_risk_count?: number
  care_borderline_count?: number
  care_sampled_count?: number
}

export interface KnowledgeMiningItem extends KnowledgeMiningAudit {
  id: string
  conversation_id?: string
  question: string
  source_kind: 'thumbs_down' | 'deflection' | 'handoff_gap'
  sample_reply: string
  ask_count: number
  status: 'pending' | 'adopted' | 'ignored'
  adopted_doc_id?: string
  updated_at: string
}

export interface PromptRevision {
  key: string
  version: string
  content: string
  sha256: string
  created_at: string
}

export interface VariantMetrics {
  variant: string
  version: string
  sample_count: number
  pass_count: number
  critical_failures: number
  avg_score: number
  avg_latency_ms?: number
  total_tokens?: number
}

export interface ExperimentApproval {
  decision: string
  reviewer: string
  note?: string
  decided_at: string
}

export interface PromptExperiment {
  id: string
  workspace_id: string
  objective: string
  baseline: PromptRevision
  candidate: PromptRevision
  baseline_metrics?: VariantMetrics
  candidate_metrics?: VariantMetrics
  verdict?: 'PROMOTE' | 'RETEST' | 'REJECT' | ''
  verdict_reason?: string
  approval?: ExperimentApproval
  status: 'draft' | 'validated' | 'approved' | 'experiment_running' | 'promoted' | 'rejected' | 'rolled_back'
  created_at: string
  updated_at: string
}

export interface OnlineABVariantStats {
  variant: 'A' | 'B'
  conversations: number
  handoff_conversations: number
  handoff_rate: number
  assistant_turns: number
  thumbs_up: number
  thumbs_down: number
  feedback_visitors: number
  positive_feedback_rate: number
  avg_qa_score: number
  avg_latency_ms: number
}

export interface OnlineABReport {
  experiment_id: string
  status: string
  variant_a: OnlineABVariantStats
  variant_b: OnlineABVariantStats
  recommended_variant: 'A' | 'B' | 'inconclusive'
  recommendation_reason: string
}

export interface JudgePipelineStage {
  name: string
  status: string
  detail: string
  duration_ms: number
}

export interface JudgeEvidenceItem {
  id: string
  kind: string
  summary: string
}

export interface CounterfactualVerification {
  attempted: boolean
  variable_changed?: string
  patch_excerpt?: string
  baseline_response?: string
  replay_response?: string
  failure_eliminated: boolean
  verification_checks?: string[]
  reason?: string
}

export interface JudgeHypothesis {
  id: string
  bucket: string
  title: string
  rationale: string
  status: 'pending' | 'supported' | 'verified' | 'refuted'
  evidence_ids: string[]
  stripped_citations?: number
  proposed_patch_kind?: string
  proposed_patch_slug?: string
  proposed_patch_text?: string
  verification?: CounterfactualVerification
}

export interface JudgeInvestigationReport {
  id: string
  workspace_id: string
  conversation_id?: string
  eval_run_id?: string
  case_key?: string
  status: string
  verified_bucket?: string
  primary_summary: string
  recommended_action: string
  stages: JudgePipelineStage[]
  evidence: JudgeEvidenceItem[]
  hypotheses: JudgeHypothesis[]
  created_at: string
}

export interface PromptOptimizationRequest {
  dataset_id: string
  baseline_run_id?: string
  candidate_name?: string
  objective?: string
  candidate_prompt?: string
  base_prompt?: string
  trials?: number
  judge_enabled?: boolean
  splits?: string[]
  default_skill_slug?: string
}

export interface PromptOptimizationResult {
  experiment: PromptExperiment
  baseline_run?: EvalRun
  candidate_run?: EvalRun
  badcases: number
  candidate_source: string
}
