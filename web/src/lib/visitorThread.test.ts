import { describe, expect, it } from 'vitest'
import type { ChatMessage, Conversation, ConversationStatus } from './types'
import {
  appendArchivedSegment,
  selectPriorResolvedConversations,
  type ArchivedConversationSegment,
} from './visitorThread'

function makeConv(id: string, status: ConversationStatus, updatedAt = '2026-12-06T10:00:00Z'): Conversation {
  return {
    id,
    workspace_id: 'ws-1',
    visitor_id: 'vis-1',
    status,
    created_at: updatedAt,
    updated_at: updatedAt,
  }
}

function makeMsg(id: string, convId: string, content = 'hello'): ChatMessage {
  return {
    id,
    conversation_id: convId,
    role: 'visitor',
    sender_id: 'vis-1',
    content,
    metadata: {},
    created_at: '2026-12-06T10:00:00Z',
  }
}

describe('visitorThread continuous conversation helpers', () => {
  it('returns empty when conversations list is empty or has only the active conversation', () => {
    expect(selectPriorResolvedConversations([])).toEqual([])
    expect(selectPriorResolvedConversations([makeConv('c-active', 'resolved')])).toEqual([])
    expect(selectPriorResolvedConversations([makeConv('c1', 'resolved'), makeConv('c0', 'resolved')], 0)).toEqual([])
  })

  it('filters out non-resolved prior conversations, caps at limit, and reverses to chronological order', () => {
    // Newest-first input from API: index 0 is active conversation
    const convs: Conversation[] = [
      makeConv('c-current', 'ai_handling', '2026-12-06T12:00:00Z'),
      makeConv('c-prior-4', 'resolved', '2026-12-06T11:30:00Z'),
      makeConv('c-stale-open', 'human_handling', '2026-12-06T11:00:00Z'),
      makeConv('c-prior-3', 'resolved', '2026-12-06T10:30:00Z'),
      makeConv('c-prior-2', 'resolved', '2026-12-06T10:00:00Z'),
      makeConv('c-prior-1', 'resolved', '2026-12-06T09:30:00Z'),
    ]

    const selected = selectPriorResolvedConversations(convs, 3)
    expect(selected.map((c) => c.id)).toEqual(['c-prior-2', 'c-prior-3', 'c-prior-4'])
  })

  it('appends non-empty segments and ignores null, empty messages, or duplicate conversation IDs', () => {
    const conv1 = makeConv('c-1', 'resolved', '2026-12-06T10:05:00Z')
    const msg1 = makeMsg('m-1', 'c-1', 'first question')

    // Ignores null conversation or empty messages
    expect(appendArchivedSegment([], null, [msg1])).toEqual([])
    expect(appendArchivedSegment([], conv1, [])).toEqual([])

    // Appends valid segment
    const afterFirst: ArchivedConversationSegment[] = appendArchivedSegment([], conv1, [msg1])
    expect(afterFirst).toEqual([
      {
        id: 'c-1',
        endedAt: '2026-12-06T10:05:00Z',
        messages: [msg1],
      },
    ])

    // Deduplicates by conv.id
    const msg2 = makeMsg('m-2', 'c-1', 'duplicate attempt')
    expect(appendArchivedSegment(afterFirst, conv1, [msg1, msg2])).toBe(afterFirst)

    // Appends subsequent distinct segment
    const conv2 = makeConv('c-2', 'resolved', '2026-12-06T10:15:00Z')
    const msg3 = makeMsg('m-3', 'c-2', 'second question')
    const afterSecond = appendArchivedSegment(afterFirst, conv2, [msg3])
    expect(afterSecond.map((s) => s.id)).toEqual(['c-1', 'c-2'])
  })
})
