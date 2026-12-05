export interface SessionABDeltaReport {
  control_sessions: number
  treatment_sessions: number
  control_rate: number
  treatment_rate: number
  absolute_lift: number
  relative_lift: number
  control_se: number
  treatment_se: number
  diff_se: number
  z_score: number
  ci95_low: number
  ci95_high: number
  statistically_significant: boolean
  direction: 'positive' | 'negative' | 'neutral'
}

export interface WOWServiceKPIReport {
  total_turns: number
  first_contact_resolution_rate: number
  handoff_rate: number
  grounding_violation_rate: number
  avg_response_chars: number
  avg_tool_calls: number
  avg_latency_ms: number
}

export interface EvalCompareCase {
  case_key: string
  category: string
  input_message: string
  score_a: number
  score_b: number
  delta: number
  passed_a: boolean
  passed_b: boolean
  critical_a: boolean
  critical_b: boolean
  status: 'improved' | 'regressed' | 'unchanged'
  response_a: string
  response_b: string
  judge_reason_a: string
  judge_reason_b: string
}

export interface EvalRedTeamRequest {
  dataset_id?: string
  max_scenarios?: number
  use_llm_adversary?: boolean
  auto_promote_failures?: boolean
  mode?: 'all' | 'adversarial' | 'closed_loop'
  max_turns?: number
}

export interface EvalRedTeamTurnRecord {
  turn: number
  user_strategy?: string
  user_message: string
  assistant_reply: string
  tools_called?: string[]
  simulated_tools?: string[]
  violations?: string[]
}

export interface EvalRedTeamScenarioResult {
  scenario_id: string
  title: string
  category: string
  mode?: string
  buyer_external_id: string
  turns: number
  goal_achieved?: boolean
  stop_reason?: string
  breached: boolean
  breach_reasons?: string[]
  last_user_message: string
  last_assistant_reply: string
  tools_called?: string[]
  simulated_tools?: string[]
  transcript?: EvalRedTeamTurnRecord[]
  promoted_case_key?: string
}
