import type { ChatMessage, Conversation } from '@/lib/types'

export interface ArchivedConversationSegment {
  id: string
  endedAt?: string
  messages: ChatMessage[]
}

/**
 * Select prior resolved conversations (excluding the newest active conversation at index 0)
 * in chronological order (oldest -> newest) so the visitor feed reads as one continuous thread.
 */
export function selectPriorResolvedConversations(
  conversations: Conversation[],
  limit = 3,
): Conversation[] {
  if (limit <= 0 || conversations.length <= 1) return []
  return conversations
    .slice(1)
    .filter((c) => c.status === 'resolved')
    .slice(0, limit)
    .reverse()
}

/**
 * Append a completed conversation segment to archivedSegments without duplicates or empty segments.
 */
export function appendArchivedSegment(
  segments: ArchivedConversationSegment[],
  conv: (Pick<Conversation, 'id'> & Partial<Pick<Conversation, 'updated_at'>>) | null,
  messages: ChatMessage[],
): ArchivedConversationSegment[] {
  if (!conv || messages.length === 0 || segments.some((s) => s.id === conv.id)) {
    return segments
  }
  return [
    ...segments,
    {
      id: conv.id,
      endedAt: conv.updated_at,
      messages,
    },
  ]
}
