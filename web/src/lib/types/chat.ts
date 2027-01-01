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

export interface RecommendationPick {
  sku: string
  name: string
  price_cny: number
  available: number
  warehouse?: string
  subtitle?: string
  specs?: string[]
  warranty_policy?: string
  image_url?: string
  reason: string
  tradeoff: string
}

export interface RecommendationQuickAction {
  kind:
    | 'relax_budget'
    | 'remove_keyword'
    | 'remove_use_cases'
    | 'reduce_min_available'
    | 'remove_brand'
    | string
  label: string
  message: string
  suggested_max_total_cny?: number
  suggested_max_price_cny?: number
  suggested_target_total_cny?: number
  suggested_min_available?: number
  excluded_brands?: string[]
}

export interface PurchaseSpecSummary {
  keyword?: string
  budget_mode?: string
  min_price_cny?: number
  max_price_cny?: number
  min_total_cny?: number
  max_total_cny?: number
  target_total_cny?: number
  min_available?: number
  use_cases?: string[]
  preferred_brands?: string[]
  excluded_brands?: string[]
}

export interface RecommendationMetadata {
  status: 'recommended' | 'no_match' | 'invalid' | 'unavailable' | string
  picks: RecommendationPick[]
  purchase_spec?: PurchaseSpecSummary
  quick_actions?: RecommendationQuickAction[]
}

export interface MessageMetadata {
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
  recommendation?: RecommendationMetadata
  purchase_spec?: PurchaseSpecSummary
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


export type { AGUIEvent } from '@ag-ui/core'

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


export interface VisitorQueueStatus {
  conversation_id: string
  status: string
  skill_group_slug: string
  skill_group_name: string
  queue_position: number
  online_operators_count: number
  estimated_wait_seconds: number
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
