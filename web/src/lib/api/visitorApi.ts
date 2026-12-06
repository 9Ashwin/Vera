import { requestJSON } from '@/lib/http'
import { postAGUIStream } from './aguiStream'
import type {
  AGUIEvent,
  ApprovalRecord,
  CSATStatusResponse,
  ChatMessage,
  Conversation,
  DemoBuyer,
  HandoffPackage,
  OrderCard,
  ProactivePromptsResponse,
  PublicWidgetConfig,
  UploadedAttachment,
  VisitorQueueStatus,
  VisitorTokenResponse,
} from '@/lib/types'

export const visitorApi = {
  listDemoBuyers: (workspace = 'default') =>
    requestJSON<{ buyers: DemoBuyer[] }>(
      `/api/v1/visitor/demos?workspace=${encodeURIComponent(workspace)}`,
    ).then((r) => r.buyers),

  getWidgetConfig: (workspace = 'default') =>
    requestJSON<PublicWidgetConfig>(
      `/api/v1/public/widget-config?workspace=${encodeURIComponent(workspace)}`,
    ),

  issueToken: (externalId?: string, displayName?: string, workspaceSlug?: string) =>
    requestJSON<VisitorTokenResponse>('/api/v1/visitor/token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        external_id: externalId ?? '',
        display_name: displayName ?? '',
        workspace: workspaceSlug ?? '',
        workspace_slug: workspaceSlug ?? '',
      }),
    }),

  listConversations: (token: string) =>
    requestJSON<{ conversations: Conversation[] }>('/api/v1/visitor/conversations', {
      headers: { 'X-Visitor-Token': token },
    }).then((r) => r.conversations ?? []),

  createConversation: (token: string, channelKind = 'web') =>
    requestJSON<Conversation>('/api/v1/visitor/conversations', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ channel_kind: channelKind }),
    }),

  requestHumanHandoff: (token: string, convId: string, reason = '') =>
    requestJSON<{ status: string; handoff_package: HandoffPackage }>(
      `/api/v1/visitor/conversations/${convId}/request-human`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
        body: JSON.stringify({ reason }),
      },
    ),

  uploadAttachment: async (
    token: string,
    file: File,
    conversationId?: string,
  ): Promise<UploadedAttachment> => {
    const fd = new FormData()
    fd.append('file', file)
    if (conversationId) fd.append('conversation_id', conversationId)
    return requestJSON<UploadedAttachment>('/api/v1/visitor/attachments', {
      method: 'POST',
      headers: { 'X-Visitor-Token': token },
      body: fd,
    })
  },

  getMessages: (token: string, convId: string) =>
    requestJSON<{ conversation: Conversation; messages: ChatMessage[] }>(
      `/api/v1/visitor/conversations/${convId}/messages`,
      { headers: { 'X-Visitor-Token': token } },
    ),

  listApprovals: (token: string, convId: string) =>
    requestJSON<{ approvals: ApprovalRecord[] }>(
      `/api/v1/visitor/conversations/${convId}/approvals`,
      { headers: { 'X-Visitor-Token': token } },
    ).then((r) => r.approvals ?? []),

  decideConfirmation: (token: string, approvalId: string, approve: boolean, note = '') =>
    requestJSON<{ approval: ApprovalRecord; error_message?: string }>(
      `/api/v1/visitor/approvals/${approvalId}/decide`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
        body: JSON.stringify({ approve, note }),
      },
    ),

  getCSAT: (token: string, convId: string) =>
    requestJSON<CSATStatusResponse>(`/api/v1/visitor/conversations/${convId}/csat`, {
      headers: { 'X-Visitor-Token': token },
    }),

  submitCSAT: (token: string, convId: string, score: number, comment = '') =>
    requestJSON<{ status: string }>(`/api/v1/visitor/conversations/${convId}/csat`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ score, comment }),
    }),

  listOrders: (token: string, tab = 'all') =>
    requestJSON<{
      orders: OrderCard[]
      tabs: Array<{ id: string; label: string }>
    }>(`/api/v1/visitor/orders?tab=${encodeURIComponent(tab)}`, {
      headers: { 'X-Visitor-Token': token },
    }),

  getProactivePrompts: (token: string) =>
    requestJSON<ProactivePromptsResponse>('/api/v1/visitor/proactive-prompts', {
      headers: { 'X-Visitor-Token': token },
    }),

  submitMessageFeedback: (
    token: string,
    convId: string,
    messageId: string,
    rating: 'up' | 'down',
    reason = '',
  ) =>
    requestJSON<{ id: string; rating: string }>(
      `/api/v1/visitor/conversations/${convId}/messages/${messageId}/feedback`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
        body: JSON.stringify({ rating, reason }),
      },
    ),

  clearContext: (token: string, convId: string) =>
    requestJSON<{ conversation_id: string; context_cleared_at: string }>(
      `/api/v1/visitor/conversations/${convId}/clear-context`,
      {
        method: 'POST',
        headers: { 'X-Visitor-Token': token },
      },
    ),

  trackActivity: (
    token: string,
    payload: {
      event_type?: string
      title?: string
      page_url?: string
      metadata?: Record<string, unknown>
    },
  ) =>
    requestJSON<import('@/lib/types').VisitorActivity>('/api/v1/visitor/activities', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify(payload),
    }),

  streamMessage: async (
    token: string,
    convId: string,
    content: string,
    onEvent: (evt: AGUIEvent) => void,
    card?: OrderCard,
    attachments?: UploadedAttachment[],
    signal?: AbortSignal,
  ): Promise<void> => {
    const payload: Record<string, unknown> = { content }
    if (card) payload.card = card
    if (attachments && attachments.length > 0) payload.attachments = attachments
    await postAGUIStream(
      `/api/v1/visitor/conversations/${convId}/messages`,
      { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      payload,
      onEvent,
      signal,
    )
  },

  getQueueStatus: (token: string, convId: string) =>
    requestJSON<VisitorQueueStatus>(`/api/v1/visitor/conversations/${convId}/queue-status`, {
      headers: { 'X-Visitor-Token': token },
    }),

  createOfflineLeaveMessage: (token: string, convId: string, note = '') =>
    requestJSON<{ ticket_id: string }>(`/api/v1/visitor/conversations/${convId}/leave-message`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ note }),
    }),
}
