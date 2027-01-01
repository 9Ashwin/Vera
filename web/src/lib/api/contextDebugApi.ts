import { requestJSON } from '@/lib/http'

export interface ContextDebugTokenEstimate {
  total: number
  system: number
  history: number
  tool: number
  citations: number
}

export interface ContextDebugMessage {
  role: string
  content: string
  tokens: number
  created_at: string
  truncated?: boolean
  admitted?: boolean
}

export interface ContextDebugCitation {
  title: string
  slug: string
  score: number
  excerpt: string
  admitted?: boolean
}

export interface ContextDebugToolStep {
  name: string
  target?: string
  summary?: string
  status?: string
  call_id?: string
  duration_ms?: number
  internal?: boolean
  dedup?: boolean
  admitted?: boolean
}

export interface ContextDebugAdmissionStep {
  action: string
  removed: number
  tokens_after: number
}

export interface ContextDebugAdmission {
  policy: string
  budget_tokens: number
  budget_source: string
  tokens_before: number
  tokens_after: number
  fits: boolean
  overflow_tokens: number
  kept_messages: number
  dropped_messages: number
  kept_citations: number
  dropped_citations: number
  kept_tool_steps: number
  dropped_tool_steps: number
  dropped_tokens: number
  steps: ContextDebugAdmissionStep[]
}

export interface ContextDebugCompaction {
  enabled: boolean
  threshold_tokens: number
  event_retention_size: number
  source: string
  session_id: string
  adk_event_count: number
  compaction_count: number
  retained_events: number
  latest_compacted_at: string
  latest_summary: string
}

export interface ConversationContextDebug {
  conversation_id: string
  model_slot: string
  model_name: string
  prompt_sha256: string
  recommendation_sha256: string
  system_prompt: string
  token_estimate: ContextDebugTokenEstimate
  token_estimate_approximate?: boolean
  recent_messages: ContextDebugMessage[]
  citations: ContextDebugCitation[]
  tool_steps: ContextDebugToolStep[]
  latest_assistant_at: string
  compaction?: ContextDebugCompaction
  admission?: ContextDebugAdmission
}

export function fetchConversationContextDebug(
  token: string,
  conversationId: string,
  init?: RequestInit,
  budgetTokens?: number,
): Promise<ConversationContextDebug> {
  const query =
    typeof budgetTokens === 'number' && Number.isFinite(budgetTokens)
      ? `?budget_tokens=${encodeURIComponent(String(budgetTokens))}`
      : ''
  return requestJSON<ConversationContextDebug>(
    `/api/v1/desk/conversations/${encodeURIComponent(conversationId)}/context-debug${query}`,
    {
      ...init,
      headers: {
        ...(init?.headers ?? {}),
        Authorization: `Bearer ${token}`,
      },
    },
  )
}
