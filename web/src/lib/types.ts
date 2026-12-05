import type {
  EvalCompareCase,
  EvalRedTeamScenarioResult,
  SessionABDeltaReport,
  WOWServiceKPIReport,
} from '@/lib/analyticsTypes'
import type { KnowledgeGovernanceMeta, KnowledgeHitGovernance, KnowledgeMiningAudit } from '@/lib/knowledgeGovernance'

export type ConversationStatus =
  | 'ai_handling'
  | 'awaiting_approval'
  | 'human_handling'
  | 'resolved'

export type ApprovalKind = 'confirmation' | 'approval'
export type ApprovalStatus = 'pending' | 'approved' | 'rejected' | 'expired'
export type OperatorRole = 'owner' | 'admin' | 'operator' | 'viewer'

export interface PublicAuthConfig {
  demo_quick_login: boolean
  sandbox_enabled: boolean
  sandbox_requires_code: boolean
  sandbox_ttl_hours: number
  sandbox_max_ai_turns: number
}

export interface MemberRecord {
  id: string
  email: string
  name: string
  avatar_url: string
  status: string
  is_active: boolean
  must_change_password: boolean
  role: OperatorRole
  joined_at: string
  created_at: string
}

export interface CreatedMemberResult {
  member: MemberRecord
  initial_password?: string
  existing_account: boolean
}

export interface InvitationRecord {
  id: string
  workspace_id: string
  role: OperatorRole
  note: string
  max_uses: number
  used_count: number
  created_by_name?: string
  expires_at: string
  revoked_at?: string | null
  created_at: string
  status: 'active' | 'expired' | 'exhausted' | 'revoked'
}

export interface CreatedInvitationResult {
  invitation: InvitationRecord
  token: string
}

export interface InvitationPreview {
  workspace_name: string
  workspace_slug: string
  role: OperatorRole
  note: string
  expires_at: string
}

export interface APIKeyRecord {
  id: string
  name: string
  key_prefix: string
  scopes: string[]
  revoked_at?: string | null
  last_used_at?: string | null
  created_at: string
}

export interface CreatedAPIKey {
  id: string
  name: string
  key_prefix: string
  key: string
  scopes: string[]
  created_at: string
}

export interface AuditLogRecord {
  id: string
  actor_type: string
  actor_id: string
  action: string
  resource_type: string
  resource_id: string
  payload?: Record<string, unknown>
  trace_id?: string
  created_at: string
}

export interface DemoBuyer {
  external_id: string
  display_name: string
  description: string
}

export interface Principal {
  kind: 'operator' | 'visitor' | 'api_key'
  workspace_id: string
  subject_id: string
  external_id?: string
  email?: string
  name?: string
  role?: OperatorRole
  must_change_password?: boolean
}

export interface VisitorTokenResponse {
  token: string
  expires_at: string
  visitor: Principal
}

export interface OperatorLoginResponse {
  access_token: string
  refresh_token: string
  expires_at: string
  operator: Principal
}

export interface Conversation {
  id: string
  workspace_id: string
  visitor_id: string
  status: ConversationStatus
  channel_kind?: string
  skill_group_slug?: string
  snoozed_until?: string | null
  tags?: string[]
  assigned_operator_id?: string | null
  visitor_external_id?: string
  visitor_display_name?: string
  created_at: string
  updated_at: string
}

export interface UploadedAttachment {
  id: string
  filename: string
  mime_type: string
  size_bytes?: number
  url: string
  analysis_text: string
}

export interface ToolStep {
  call_id?: string
  name?: string
  tool?: string
  target?: string
  summary?: string
  internal?: boolean
  status?: 'running' | 'done'
  duration_ms?: number
}

export interface Citation {
  doc_id: string
  chunk_id: string
  title: string
  slug: string
  score: number
  excerpt?: string
}

export interface OrderCard {
  type?: string
  order_id: string
  buyer_external_id?: string
  item_name: string
  amount_cny: number
  status: string
  delivered_at?: string
  within_7day_return_window?: boolean
  carrier?: string
  tracking_no?: string
  shipping_note?: string
  refund_id?: string
  selectable?: boolean
  select_label?: string
  select_prompt?: string
}

export interface CardAction {
  id: string
  label: string
  action_uri?: string
  prompt: string
  variant?: 'primary' | 'secondary'
}

export interface LogisticsCheckpoint {
  title: string
  detail: string
  time?: string
  state: 'done' | 'current' | 'warning'
}

export interface LogisticsTimelineCard {
  type: 'logistics_timeline'
  order_id: string
  item_name?: string
  carrier?: string
  tracking_no?: string
  status?: string
  anomaly?: boolean
  summary?: string
  checkpoints: LogisticsCheckpoint[]
  actions?: CardAction[]
}

export interface AfterSalesOption {
  id: string
  label: string
  description: string
  badge?: string
  action_uri?: string
  prompt: string
}

export interface AfterSalesOptionsCard {
  type: 'after_sales_options'
  order_id: string
  item_name?: string
  amount_cny?: number
  title: string
  subtitle?: string
  options: AfterSalesOption[]
}

export type RichCard = OrderCard | LogisticsTimelineCard | AfterSalesOptionsCard

export interface ProactivePrompt {
  label: string
  prompt: string
  order_id?: string
  kind: 'order' | 'policy' | 'handoff'
}

export interface ProactivePromptsResponse {
  greeting: string
  prompts: ProactivePrompt[]
}

export interface MessageMetadata {
  visibility?: 'public' | 'internal'
  operator_name?: string
  run_id?: string
  model_slot?: string
  model_name?: string
  latency_ms?: number
  reasoning?: string
  tool_steps?: ToolStep[]
  citations?: Citation[]
  card?: OrderCard
  cards?: RichCard[]
  attachments?: UploadedAttachment[]
  fallback_rule?: string
  menu_options?: string[]
  handoff_package_id?: string
  reason?: string
  uncertain?: boolean
  event?: string
}

export interface ChatMessage {
  id: string
  conversation_id: string
  role: 'visitor' | 'assistant' | 'operator' | 'tool' | 'system'
  sender_id: string
  content: string
  metadata: MessageMetadata & Record<string, unknown>
  created_at: string
}

export interface ApprovalRecord {
  id: string
  conversation_id: string
  kind: ApprovalKind
  status: ApprovalStatus
  tool_call_id: string
  tool_name: string
  arguments: Record<string, unknown>
  summary: string
  decided_by_type: string
  decided_by_id: string
  decision_note: string
  expires_at?: string | null
  execution_status?: string
  execution_error?: string
  execution_attempts?: number
  executed_at?: string | null
  created_at: string
}

export interface CSATStatusResponse {
  invited: boolean
  submitted: boolean
  score?: number
  comment?: string
  invited_at?: string
  submitted_at?: string
}

export interface HandoffPackage {
  id: string
  conversation_id: string
  reason: string
  intent: string
  verified_entities: Record<string, unknown>
  actions_taken: string[]
  suggested_next_step: string
  status: 'open' | 'claimed' | 'returned_to_ai' | 'resolved'
  created_at: string
}

export interface ToolExecutionRecord {
  id: string
  conversation_id: string
  tool_call_id: string
  idempotency_key: string
  tool_name: string
  arguments: Record<string, unknown>
  status: 'pending' | 'succeeded' | 'failed' | 'uncertain'
  result: Record<string, unknown>
  error_message: string
  created_at: string
}

export interface KnowledgeDoc extends KnowledgeGovernanceMeta {
  id: string
  title: string
  slug: string
  category?: string
  file_type?: string
  similar_questions?: string[]
  hit_count?: number
  last_hit_at?: string | null
  expires_at?: string | null
  content: string
  source: string
  updated_at: string
}

export interface KnowledgeChunk {
  id: string
  doc_id: string
  chunk_index: number
  title: string
  content: string
  created_at: string
}

export interface KnowledgeRevision {
  id: string
  doc_id: string
  title: string
  category: string
  content: string
  saved_by: string
  created_at: string
}

export interface KnowledgeSearchHit extends KnowledgeHitGovernance {
  chunk_id: string
  doc_id: string
  title: string
  slug: string
  category?: string
  content: string
  score: number
  match_type?: 'hybrid' | 'keyword' | 'semantic'
}

export interface SkillSummary {
  name: string
  description: string
}

export interface AuditLogRow {
  id: string
  actor_type: string
  actor_id: string
  action: string
  resource_type: string
  resource_id: string
  payload: Record<string, unknown>
  trace_id: string
  created_at: string
}

export interface TicketRecord {
  id: string
  workspace_id: string
  conversation_id?: string | null
  visitor_id?: string | null
  unique_key?: string | null
  title: string
  description: string
  category: 'refund' | 'shipping' | 'invoice' | 'complaint' | 'general'
  priority: 'low' | 'normal' | 'urgent' | 'critical'
  status: 'submitted' | 'open' | 'in_progress' | 'on_hold' | 'resolved'
  assignee_id?: string | null
  sla_due_at: string
  urge_count: number
  last_urged_at?: string | null
  created_at: string
  updated_at: string
  resolved_at?: string | null
}

export interface TicketEvent {
  id: string
  ticket_id: string
  actor_type: string
  actor_id: string
  event_type: string
  body: string
  metadata: Record<string, unknown>
  created_at: string
}

export interface TicketStats {
  total_tickets: number
  open_tickets: number
  in_progress_tickets: number
  resolved_tickets: number
  sla_breached_tickets: number
}

export interface WorkspaceOperator {
  id: string
  email: string
  name: string
  role: OperatorRole
}

export interface CRMProfileResponse {
  visitor: {
    id: string
    external_id: string
    display_name: string
    tier: string
    tags: string[]
    conversation_count: number
    created_at: string
  }
  orders: OrderCard[]
  tickets: TicketRecord[]
}

export interface AssistSuggestion {
  suggested_reply: string
  summary: string
  recommended_actions: string[]
  citations: Array<{
    doc_id: string
    title: string
    score: number
    excerpt: string
  }>
  confidence: 'high' | 'medium' | 'low'
  model_name: string
  latency_ms: number
}

export interface FeedbackRow {
  id: string
  conversation_id: string
  message_id: string
  visitor_id: string
  rating: 'up' | 'down'
  reason: string
  status: 'open' | 'reviewed' | 'resolved'
  assistant_content: string
  created_at: string
}

export interface FeedbackStats {
  total_feedback: number
  positive_feedback: number
  negative_feedback: number
  open_badcases: number
}

export interface FallbackRule {
  id: string
  name: string
  match_mode: 'all' | 'part'
  keywords: string[]
  response_text: string
  menu_options: string[]
  escalate_to_human: boolean
  priority: number
  enabled: boolean
  hit_count: number
}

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

export interface MetricsResponse {
  summary: {
    total_runs: number
    resolved_runs: number
    handed_off_runs: number
    awaiting_approval_runs: number
    failed_runs: number
    resolution_rate: number
    handoff_rate: number
    avg_latency_ms: number
    avg_ttft_ms?: number
    p95_ttft_ms?: number
    total_prompt_tokens: number
    total_completion_tokens: number
    total_tool_calls: number
    fallback_hits?: number
    feedback_positive_rate?: number
    total_cost_usd?: number
    today_tokens?: number
    today_cost_usd?: number
    today_runs?: number
    today_cache_hits?: number
    cache_hits?: number
    cache_hit_rate?: number
  }
  csat?: {
    invited: number
    submitted: number
    response_rate: number
    avg_score: number
    positive_rate: number
    distribution: Record<string, number>
    recent: Array<{
      id: string
      conversation_id: string
      score: number | null
      comment: string
      submitted_at?: string | null
    }>
  }
  tickets?: TicketStats
  feedback?: FeedbackStats
  recent_runs: Array<{
    id: string
    conversation_id: string
    model_slot: string
    model_name: string
    prompt_tokens: number
    completion_tokens: number
    latency_ms: number
    tool_calls: number
    outcome: string
    created_at: string
  }>
  wow_kpis?: WOWServiceKPIReport
}

export type AGUIEvent =
  | { type: 'RUN_STARTED'; threadId?: string; runId?: string }
  | { type: 'TEXT_MESSAGE_START'; messageId?: string; role?: string }
  | { type: 'TEXT_MESSAGE_CONTENT'; messageId?: string; delta: string }
  | { type: 'TEXT_MESSAGE_END'; messageId?: string }
  | { type: 'TOOL_CALL_START'; toolCallId?: string; toolCallName: string; value?: Record<string, unknown> }
  | { type: 'TOOL_CALL_END'; toolCallId?: string; value?: Record<string, unknown> }
  | { type: 'CUSTOM'; name: string; delta?: string; value?: Record<string, unknown> }
  | { type: 'RUN_FINISHED'; value?: Record<string, unknown> }
  | { type: 'RUN_ERROR'; message: string }

export interface MCPServerConfig {
  id: string
  name: string
  endpoint: string
  description: string
  enabled: boolean
  auth_header?: string
}

export interface WorkingDaySchedule {
  enabled: boolean
  start: string
  end: string
}

export interface WorkspaceSettings {
  workspace_id: string
  brand_name: string
  primary_color: string
  welcome_message: string
  quick_prompts: string[]
  refund_auto_limit_cny: number
  system_prompt: string
  primary_model: string
  vision_model: string
  embedding_model: string
  llm_base_url: string
  has_api_key: boolean
  widget_enabled: boolean
  widget_position: 'bottom-right' | 'bottom-left'
  bot_avatar_url?: string
  mcp_servers: MCPServerConfig[]
  working_hours_enabled?: boolean
  working_timezone?: string
  working_hours?: Record<string, WorkingDaySchedule>
  off_hours_message?: string
  auto_assign_enabled?: boolean
  memory_mode?: 'off' | 'rules_only' | 'auto'
  memory_extract_delay_seconds?: number
  memory_vector_recall?: boolean
  memory_instructions?: string
  pii_masking_enabled?: boolean
  sensitive_words?: SensitiveWordRule[]
  approval_timeout_minutes?: number
  semantic_cache_enabled?: boolean
  daily_token_quota?: number
  visitor_daily_turn_quota?: number
  kb_generation?: number
  updated_at: string
}

export interface SensitiveWordRule {
  word: string
  action: 'block' | 'mask' | 'review'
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

export interface OperatorProfile {
  id: string
  email: string
  name: string
  role: OperatorRole
  avatar_url: string
  status: 'online' | 'busy' | 'away'
  max_concurrent_chats?: number
  skill_groups?: string[]
  wecom_userid?: string
  feishu_open_id?: string
}

export interface PublicWidgetConfig {
  workspace: string
  brand_name: string
  primary_color: string
  welcome_message: string
  quick_prompts: string[]
  widget_enabled: boolean
  widget_position: 'bottom-right' | 'bottom-left'
  bot_avatar_url?: string
  visitor_app_url: string
}

export interface ChannelRecord {
  id: string
  workspace_id: string
  kind: 'web_widget' | 'wecom' | 'wecom_kf' | 'feishu' | 'lark' | 'wechat_mp' | 'webhook'
  name: string
  status: 'active' | 'paused'
  runtime_status?: { state: string; last_error?: string; connected_at?: string }
  config: Record<string, unknown>
  webhook_secret: string
  last_event_at?: string | null
  created_at: string
  updated_at: string
}

export interface VisitorMemory {
  id: string
  workspace_id: string
  visitor_id: string
  category: 'profile' | 'preference' | 'fact' | 'invoice' | 'risk'
  content: string
  source: 'auto' | 'operator'
  confidence: number
  memory_key?: string
  tier?: 'stable' | 'ephemeral'
  status?: 'active' | 'pending' | 'superseded' | 'archived'
  superseded_by?: string
  generation?: number
  expires_at?: string | null
  created_at: string
  updated_at: string
}

export interface VisitorMemoryBundle {
  memories: VisitorMemory[]
  pending: VisitorMemory[]
  history?: VisitorMemory[]
  visitor_memory_enabled: boolean
  generation: number
  workspace_mode: 'off' | 'rules_only' | 'auto'
}

export interface CannedResponseRecord {
  id: string
  short_code: string
  title: string
  content: string
  category: string
  updated_at: string
}

export interface AutomationRule {
  id: string
  workspace_id: string
  name: string
  trigger_kind: 'ticket_sla_warn' | 'idle_conversation_close' | 'eval_daily_regression' | 'shipping_anomaly_notify'
  schedule_label: string
  interval_minutes: number
  config: Record<string, unknown>
  enabled: boolean
  last_run_at?: string | null
  last_status: string
  last_summary: string
  created_at: string
  updated_at: string
}

export interface WorkspaceMembership {
  id: string
  slug: string
  name: string
  role: OperatorRole
  created_at: string
}

export interface SkillGroup {
  id: string
  slug: string
  name: string
  description: string
  priority_weight: number
  auto_route_keywords: string[]
  default_wecom_userid?: string
  default_feishu_open_id?: string
}

export interface VisitorQueueStatus {
  conversation_id: string
  status: string
  skill_group_slug: string
  skill_group_name: string
  queue_position: number
  online_operators_count: number
  estimated_wait_seconds: number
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

export interface APIToolSpec {
  name: string
  method: 'GET' | 'POST'
  path: string
  description: string
  read_only: boolean
}

export interface APIToolGroup {
  id: string
  name: string
  base_url: string
  auth_kind: 'none' | 'bearer' | 'hmac_sha256'
  auth_header: string
  has_secret: boolean
  description: string
  tools: APIToolSpec[]
  enabled: boolean
  updated_at: string
}

export interface APIToolTestResult {
  ok: boolean
  status_code: number
  latency_ms: number
  request_url: string
  response: string
  error_detail?: string
}

export interface ToolDescriptor {
  name: string
  category: 'read_only' | 'approval_guarded' | 'handoff' | string
  description: string
}

export interface AgentProfile {
  id: string
  slug: string
  name: string
  description: string
  skill_group_slug: string
  system_prompt: string
  allowed_tools: string[]
  kb_categories: string[]
  skill_slugs: string[]
  handoff_triggers: string[]
  max_turns_before_handoff: number
  is_default: boolean
  enabled: boolean
  memory_enabled?: boolean
  updated_at: string
}

export interface WorkspaceSkill {
  id: string
  slug: string
  name: string
  description: string
  content: string
  enabled: boolean
  updated_by: string
  updated_at: string
}

export interface MacroAction {
  type:
    | 'assign_skill_group'
    | 'add_tag'
    | 'send_reply'
    | 'create_ticket'
    | 'resolve_conversation'
    | 'return_to_ai'
  value?: string
  meta?: Record<string, string>
}

export interface DeskMacro {
  id: string
  slug: string
  name: string
  description: string
  actions: MacroAction[]
  updated_at: string
}

export interface MacroExecutionResult {
  macro_id: string
  macro_slug: string
  macro_name: string
  conversation_id: string
  executed_steps: string[]
  created_ticket_id?: string
  tags?: string[]
}

export interface SnoozeResult {
  conversation_id: string
  snoozed_until: string | null
  status: string
}

export interface VisitorInsight {
  emotion_score: number
  satisfaction_estimate: number
  intent: string
  summary: string
  updated_at: string
}

export interface VisitorActivity {
  id: string
  event_type: string
  title: string
  page_url: string
  metadata?: Record<string, unknown>
  created_at: string
}

export interface VisitorInsightsBundle {
  insight: VisitorInsight | null
  activities: VisitorActivity[]
}

// --- Vera 2.0 ADK Runtime, Model Catalog, Channel Outbox & A2A ---

export interface ModelCatalogSpec {
  provider: string
  model_id: string
  display_name: string
  context_window: number
  max_output_tokens: number
  supports_vision: boolean
  supports_tools: boolean
  supports_streaming: boolean
  supports_thinking: boolean
  supports_json_schema: boolean
  cost_tier: 'low' | 'medium' | 'high' | string
  deprecated?: boolean
}

export interface ActiveModelSlot {
  role: 'primary' | 'fast' | 'fallback' | string
  model_id: string
  known: boolean
  spec?: ModelCatalogSpec | null
}

export interface RouterTierStatus {
  model_name: string
  state: 'closed' | 'open' | 'half_open' | string
  consecutive_failures: number
  open_until?: string | null
  last_failure_at?: string | null
  last_success_at?: string | null
  last_error?: string
}

export interface RouterStatusSnapshot {
  active_model: string
  primary: RouterTierStatus
  fast?: RouterTierStatus | null
  fallback?: RouterTierStatus | null
}

export interface ModelCatalogResponse {
  active_provider: string
  slots: ActiveModelSlot[]
  providers: string[]
  models: ModelCatalogSpec[]
  router_status?: RouterStatusSnapshot | null
}

export interface ChannelOutboxItem {
  id: string
  workspace_id: string
  channel_id: string
  conversation_id: string | null
  message_id: string | null
  channel_type: string
  external_user_id: string
  idempotency_key: string
  payload: unknown
  status: 'pending' | 'processing' | 'sent' | 'dead' | string
  attempts: number
  max_attempts: number
  next_attempt_at: string | null
  locked_until: string | null
  last_error: string
  sent_at: string | null
  created_at: string
  updated_at: string
}

export interface ChannelOutboxResponse {
  items: ChannelOutboxItem[]
  counts: Record<string, number>
}

export interface ADKFunctionDeclaration {
  name?: string
  description?: string
  parameters?: Record<string, unknown>
}

export interface ADKToolDeclaration {
  functionDeclarations?: ADKFunctionDeclaration[]
}

export interface ADKAgentInfo {
  name: string
  description: string
  instruction: string
  tools: ADKToolDeclaration[]
  subAgents: string[]
}

export interface ADKAppInfoResponse {
  name: string
  rootAgentName: string
  description: string
  language: string
  agents: Record<string, ADKAgentInfo>
}

export interface A2AAgentInterface {
  url: string
  protocolBinding: string
  protocolVersion?: string
  tenant?: string
}

export interface A2AAgentSkill {
  id: string
  name: string
  description: string
  tags?: string[]
  examples?: string[]
  inputModes?: string[]
  outputModes?: string[]
}

export interface A2AAgentCard {
  name: string
  description: string
  version: string
  defaultInputModes?: string[]
  defaultOutputModes?: string[]
  supportedInterfaces?: A2AAgentInterface[]
  capabilities?: {
    streaming?: boolean
    pushNotifications?: boolean
    extendedAgentCard?: boolean
    extensions?: Array<{ uri?: string; description?: string; required?: boolean }>
  }
  skills?: A2AAgentSkill[]
}

export type EmbedWidgetPosition = 'bottom-right' | 'bottom-left' | 'top-right' | 'top-left'

export interface EmbedChannelRecord {
  id: string
  workspace_id: string
  name: string
  enabled: boolean
  agent_profile_id: string
  default_skill_group_slug: string
  publish_token: string
  allowed_origins: string[]
  welcome_message: string
  primary_color: string
  page_title: string
  widget_position: EmbedWidgetPosition
  rate_limit_per_minute: number
  rate_limit_per_day: number
  allow_file_upload: boolean
  default_locale: '' | 'zh' | 'en'
  webhook_url: string
  has_webhook_secret: boolean
  created_at: string
  updated_at: string
}

export interface EmbedChannelUpsertInput {
  name: string
  enabled?: boolean
  agent_profile_id?: string
  default_skill_group_slug?: string
  allowed_origins: string[]
  welcome_message?: string
  primary_color?: string
  page_title?: string
  widget_position?: EmbedWidgetPosition
  rate_limit_per_minute?: number
  rate_limit_per_day?: number
  allow_file_upload?: boolean
  default_locale?: '' | 'zh' | 'en'
  webhook_url?: string
  webhook_secret?: string
}

export interface EmbedChannelPublicConfig {
  channel_id: string
  workspace_id: string
  name: string
  display_title: string
  agent_profile_id?: string
  agent_profile_name?: string
  default_skill_group_slug: string
  welcome_message: string
  quick_prompts: string[]
  primary_color: string
  widget_position: EmbedWidgetPosition
  allow_file_upload: boolean
  default_locale: '' | 'zh' | 'en'
  bot_avatar_url?: string
}

export interface EmbedSessionCreateResponse {
  conversation_id: string
  sig: string
  visitor_id: string
  skill_group_slug: string
}

