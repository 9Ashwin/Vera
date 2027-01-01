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
}

export interface ContextDebugCitation {
  title: string
  slug: string
  score: number
  excerpt: string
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
}

export function fetchConversationContextDebug(
  token: string,
  conversationId: string,
  init?: RequestInit,
): Promise<ConversationContextDebug> {
  return requestJSON<ConversationContextDebug>(
    `/api/v1/desk/conversations/${encodeURIComponent(conversationId)}/context-debug`,
    {
      ...init,
      headers: {
        ...(init?.headers ?? {}),
        Authorization: `Bearer ${token}`,
      },
    },
  )
}
