import type { AdoptMiningPayload, UpsertKnowledgeOptions } from '@/lib/knowledgeGovernance'
import type {
  AGUIEvent,
  ApprovalRecord,
  AssistSuggestion,
  AuditLogRow,
  AutomationRule,
  ChannelRecord,
  ChatMessage,
  Conversation,
  CRMProfileResponse,
  CSATStatusResponse,
  DemoBuyer,
  EvalCase,
  EvalCaseResult,
  EvalCompareResult,
  EvalDataset,
  EvalCalibrationReport,
  EvalRedTeamReport,
  EvalReplayResponse,
  EvalRun,
  RSIArtifactRevision,
  RSICycle,
  RSICycleDetail,
  FallbackRule,
  FeedbackRow,
  FeedbackStats,
  HandoffPackage,
  KnowledgeChunk,
  KnowledgeDoc,
  KnowledgeRevision,
  KnowledgeSearchHit,
  MCPServerConfig,
  MetricsResponse,
  OperatorLoginResponse,
  OperatorProfile,
  OrderCard,
  Principal,
  ProactivePromptsResponse,
  PublicWidgetConfig,
  SkillSummary,
  TicketEvent,
  TicketRecord,
  TicketStats,
  ToolExecutionRecord,
  UploadedAttachment,
  VisitorMemory,
  VisitorMemoryBundle,
  VisitorTokenResponse,
  WorkspaceMembership,
  WorkspaceOperator,
  WorkspaceSettings,
  SkillGroup,
  VisitorQueueStatus,
  QAReport,
  QASummary,
  KnowledgeMiningItem,
  APIToolGroup,
  APIToolSpec,
  APIToolTestResult,
  AgentProfile,
  ToolDescriptor,
  WorkspaceSkill,
} from './types'
import type { EvalRedTeamRequest } from './analyticsTypes'
import type { EvalMemoryMode, MemoryAblationReport } from './evalMemoryAblation'

async function consumeAGUISSE(res: Response, onEvent: (evt: AGUIEvent) => void): Promise<void> {
  if (!res.body) {
    throw new Error(`Stream failed (${res.status})`)
  }
  const reader = res.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''

  for (;;) {
    const { value, done } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    const lines = buffer.split('\n')
    buffer = lines.pop() ?? ''
    for (const line of lines) {
      if (!line.startsWith('data: ')) continue
      try {
        const parsed = JSON.parse(line.slice(6)) as AGUIEvent
        onEvent(parsed)
      } catch {
        // ignore malformed SSE line
      }
    }
  }
}

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = (await res.json()) as { error?: { message?: string } }
      if (body.error?.message) msg = body.error.message
    } catch {
      // ignore non-json error body
    }
    throw new Error(msg)
  }
  return (await res.json()) as T
}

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

  cancelRun: (token: string, convId: string, reason = 'visitor_stopped') =>
    requestJSON<{ canceled: boolean; run_id: string; reason: string }>(
      `/api/v1/visitor/conversations/${convId}/cancel`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
        body: JSON.stringify({ reason }),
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
    requestJSON<import('./types').VisitorActivity>('/api/v1/visitor/activities', {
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
    const res = await fetch(`/api/v1/visitor/conversations/${convId}/messages`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify(payload),
      signal,
    })
    if (!res.ok || !res.body) {
      throw new Error(`Stream failed (${res.status})`)
    }
    await consumeAGUISSE(res, onEvent)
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

const inFlightSSOTickets = new Map<string, Promise<OperatorLoginResponse>>()

export const deskApi = {
  getAuthConfig: () => requestJSON<import('./types').PublicAuthConfig>('/api/v1/auth/config'),

  exchangeSSOTicket: (ticket: string) => {
    const trimmed = ticket.trim()
    const existing = inFlightSSOTickets.get(trimmed)
    if (existing) return existing
    const p = requestJSON<OperatorLoginResponse>('/api/v1/auth/sso/exchange', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ticket: trimmed }),
    }).finally(() => {
      // Keep brief cache against React StrictMode immediate double-mount before ticket disappears from URL
      setTimeout(() => inFlightSSOTickets.delete(trimmed), 2000)
    })
    inFlightSSOTickets.set(trimmed, p)
    return p
  },

  login: (email: string, password: string) =>
    requestJSON<OperatorLoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password }),
    }),

  createSandbox: (locale: 'zh' | 'en' = 'zh', inviteCode = '') =>
    requestJSON<OperatorLoginResponse & { workspace_slug: string; sandbox: boolean; ttl_hours?: number }>('/api/v1/auth/sandbox', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ locale, invite_code: inviteCode }),
    }),

  previewInvitation: (inviteToken: string) =>
    requestJSON<import('./types').InvitationPreview>(`/api/v1/auth/invitations/${encodeURIComponent(inviteToken)}`),

  acceptInvitation: (inviteToken: string, payload: { email: string; name: string; password: string }) =>
    requestJSON<OperatorLoginResponse>(`/api/v1/auth/invitations/${encodeURIComponent(inviteToken)}/accept`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    }),

  changeOwnPassword: (token: string, currentPassword: string, newPassword: string) =>
    requestJSON<OperatorLoginResponse>('/api/v1/desk/profile/password', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
    }),

  listMembers: (token: string) =>
    requestJSON<{ members: import('./types').MemberRecord[] }>('/api/v1/desk/members', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.members ?? []),

  createMember: (
    token: string,
    payload: { email: string; name: string; role: import('./types').OperatorRole; password?: string },
  ) =>
    requestJSON<import('./types').CreatedMemberResult>('/api/v1/desk/members', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  updateMemberRole: (token: string, memberId: string, role: import('./types').OperatorRole) =>
    requestJSON<{ status: string }>(`/api/v1/desk/members/${memberId}/role`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ role }),
    }),

  updateMemberStatus: (token: string, memberId: string, isActive: boolean) =>
    requestJSON<{ status: string; is_active: boolean }>(`/api/v1/desk/members/${memberId}/status`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ is_active: isActive }),
    }),

  resetMemberPassword: (token: string, memberId: string, password = '') =>
    requestJSON<{ status: string; temporary_password: string }>(`/api/v1/desk/members/${memberId}/reset-password`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ password }),
    }),

  removeMember: (token: string, memberId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/members/${memberId}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listInvitations: (token: string) =>
    requestJSON<{ invitations: import('./types').InvitationRecord[] }>('/api/v1/desk/invitations', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.invitations ?? []),

  createInvitation: (
    token: string,
    payload: { role: import('./types').OperatorRole; note?: string; max_uses: number; expires_in_hours: number },
  ) =>
    requestJSON<import('./types').CreatedInvitationResult>('/api/v1/desk/invitations', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  revokeInvitation: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/invitations/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listAPIKeys: (token: string) =>
    requestJSON<{ api_keys: import('./types').APIKeyRecord[] }>('/api/v1/desk/api-keys', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.api_keys ?? []),

  createAPIKey: (token: string, payload: { name: string; scopes: string[] }) =>
    requestJSON<import('./types').CreatedAPIKey>('/api/v1/desk/api-keys', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  revokeAPIKey: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/api-keys/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  me: (token: string) =>
    requestJSON<Principal>('/api/v1/auth/me', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  listConversations: (token: string, status = '') =>
    requestJSON<{ conversations: Conversation[] }>(
      `/api/v1/desk/conversations${status ? `?status=${encodeURIComponent(status)}` : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.conversations ?? []),

  getConversation: (token: string, convId: string) =>
    requestJSON<{
      conversation: Conversation
      messages: ChatMessage[]
      handoff_package?: HandoffPackage | null
    }>(`/api/v1/desk/conversations/${convId}`, {
      headers: { Authorization: `Bearer ${token}` },
    }),

  listToolExecutions: (token: string, convId: string) =>
    requestJSON<{ tool_executions: ToolExecutionRecord[] }>(
      `/api/v1/desk/conversations/${convId}/tool-executions`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.tool_executions ?? []),

  claim: (token: string, convId: string) =>
    requestJSON<Conversation>(`/api/v1/desk/conversations/${convId}/claim`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  reply: (token: string, convId: string, content: string, visibility: 'public' | 'internal') =>
    requestJSON<ChatMessage>(`/api/v1/desk/conversations/${convId}/reply`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ content, visibility }),
    }),

  returnToAI: (token: string, convId: string) =>
    requestJSON<Conversation>(`/api/v1/desk/conversations/${convId}/return-to-ai`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  resolve: (token: string, convId: string, note = '') =>
    requestJSON<Conversation>(`/api/v1/desk/conversations/${convId}/resolve`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ note }),
    }),

  listApprovals: (token: string, status = '') =>
    requestJSON<{ approvals: ApprovalRecord[] }>(
      `/api/v1/desk/approvals${status ? `?status=${encodeURIComponent(status)}` : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.approvals ?? []),

  decideApproval: (token: string, approvalId: string, approve: boolean, note = '') =>
    requestJSON<{ approval: ApprovalRecord; uncertain?: boolean; error_message?: string }>(
      `/api/v1/desk/approvals/${approvalId}/decide`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ approve, note }),
      },
    ),

  retryApprovalExecution: (token: string, approvalId: string) =>
    requestJSON<{ approval: ApprovalRecord; uncertain?: boolean; error_message?: string }>(
      `/api/v1/desk/approvals/${approvalId}/retry-execution`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  listKnowledge: (token: string) =>
    requestJSON<{ documents: KnowledgeDoc[] }>('/api/v1/desk/knowledge', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.documents ?? []),

  searchKnowledge: (token: string, q: string) =>
    requestJSON<{ hits: KnowledgeSearchHit[] }>(
      `/api/v1/desk/knowledge/search?q=${encodeURIComponent(q)}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.hits ?? []),

  upsertKnowledge: (
    token: string,
    title: string,
    slug: string,
    content: string,
    category = '通用政策',
    opts?: UpsertKnowledgeOptions,
  ) =>
    requestJSON<KnowledgeDoc>('/api/v1/desk/knowledge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ title, slug, content, category, ...opts }),
    }),

  importKnowledgeURL: (
    token: string,
    payload: { url: string; title?: string; category?: string; slug?: string },
  ) =>
    requestJSON<KnowledgeDoc>('/api/v1/desk/knowledge/import-url', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  uploadKnowledgeFile: async (token: string, file: File, category = '通用政策') => {
    const fd = new FormData()
    fd.append('file', file)
    fd.append('category', category)
    return requestJSON<KnowledgeDoc>('/api/v1/desk/knowledge/upload', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
      body: fd,
    })
  },

  listKnowledgeChunks: (token: string, docId: string) =>
    requestJSON<{ chunks: KnowledgeChunk[] }>(`/api/v1/desk/knowledge/${docId}/chunks`, {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.chunks ?? []),

  updateKnowledgeChunk: (token: string, chunkId: string, content: string) =>
    requestJSON<KnowledgeChunk>(`/api/v1/desk/knowledge/chunks/${chunkId}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ content }),
    }),

  listKnowledgeRevisions: (token: string, docId: string) =>
    requestJSON<{ revisions: KnowledgeRevision[] }>(`/api/v1/desk/knowledge/${docId}/revisions`, {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.revisions ?? []),

  rollbackKnowledgeRevision: (token: string, docId: string, revId: string) =>
    requestJSON<KnowledgeDoc>(`/api/v1/desk/knowledge/${docId}/revisions/${revId}/rollback`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  deleteKnowledge: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/knowledge/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listSkills: (token: string) =>
    requestJSON<{ skills: SkillSummary[] }>('/api/v1/desk/skills', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.skills ?? []),

  getMetrics: (token: string) =>
    requestJSON<MetricsResponse>('/api/v1/desk/metrics', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  listAuditLogs: (token: string, limit = 40) =>
    requestJSON<{ audit_logs: AuditLogRow[] }>(`/api/v1/desk/audit-logs?limit=${limit}`, {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.audit_logs ?? []),

  getConversationCRM: (token: string, convId: string) =>
    requestJSON<CRMProfileResponse>(`/api/v1/desk/conversations/${convId}/crm`, {
      headers: { Authorization: `Bearer ${token}` },
    }),

  generateCopilotAssist: (token: string, convId: string) =>
    requestJSON<AssistSuggestion>(`/api/v1/desk/conversations/${convId}/assist`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listTickets: (token: string, params?: { status?: string; priority?: string; mine?: boolean; conversation_id?: string }) => {
    const qs = new URLSearchParams()
    if (params?.status) qs.set('status', params.status)
    if (params?.priority) qs.set('priority', params.priority)
    if (params?.mine) qs.set('mine', 'true')
    if (params?.conversation_id) qs.set('conversation_id', params.conversation_id)
    const suffix = qs.toString() ? `?${qs.toString()}` : ''
    return requestJSON<{ tickets: TicketRecord[]; stats: TicketStats }>(`/api/v1/desk/tickets${suffix}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
  },

  createTicket: (
    token: string,
    payload: {
      conversation_id?: string
      unique_key?: string
      title: string
      description: string
      category: string
      priority: string
    },
  ) =>
    requestJSON<TicketRecord>('/api/v1/desk/tickets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  getTicket: (token: string, ticketId: string) =>
    requestJSON<{ ticket: TicketRecord; events: TicketEvent[] }>(`/api/v1/desk/tickets/${ticketId}`, {
      headers: { Authorization: `Bearer ${token}` },
    }),

  claimTicket: (token: string, ticketId: string) =>
    requestJSON<TicketRecord>(`/api/v1/desk/tickets/${ticketId}/claim`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  transferTicket: (token: string, ticketId: string, targetOperatorId: string, note = '') =>
    requestJSON<TicketRecord>(`/api/v1/desk/tickets/${ticketId}/transfer`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ target_operator_id: targetOperatorId, note }),
    }),

  replyTicket: (token: string, ticketId: string, body: string) =>
    requestJSON<TicketEvent>(`/api/v1/desk/tickets/${ticketId}/reply`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ body }),
    }),

  updateTicketStatus: (token: string, ticketId: string, status: string, note = '') =>
    requestJSON<TicketRecord>(`/api/v1/desk/tickets/${ticketId}/status`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ status, note }),
    }),

  urgeTicket: (token: string, ticketId: string, note = '') =>
    requestJSON<TicketRecord>(`/api/v1/desk/tickets/${ticketId}/urge`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ note }),
    }),

  listOperators: (token: string) =>
    requestJSON<{ operators: WorkspaceOperator[] }>('/api/v1/desk/operators', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.operators ?? []),

  listFeedback: (token: string, rating = '', status = '') => {
    const qs = new URLSearchParams()
    if (rating) qs.set('rating', rating)
    if (status) qs.set('status', status)
    const suffix = qs.toString() ? `?${qs.toString()}` : ''
    return requestJSON<{ feedback: FeedbackRow[]; stats: FeedbackStats }>(`/api/v1/desk/feedback${suffix}`, {
      headers: { Authorization: `Bearer ${token}` },
    })
  },

  updateFeedbackStatus: (token: string, id: string, status: 'open' | 'reviewed' | 'resolved') =>
    requestJSON<FeedbackRow>(`/api/v1/desk/feedback/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ status }),
    }),

  listFallbackRules: (token: string) =>
    requestJSON<{ rules: FallbackRule[] }>('/api/v1/desk/fallback-rules', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.rules ?? []),

  toggleFallbackRule: (token: string, id: string, enabled: boolean) =>
    requestJSON<FallbackRule>(`/api/v1/desk/fallback-rules/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ enabled }),
    }),

  listEvalDatasets: (token: string) =>
    requestJSON<{ datasets: EvalDataset[]; otlp_target: string }>('/api/v1/desk/evals/datasets', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  createEvalDataset: (token: string, payload: { name: string; version: string; description: string }) =>
    requestJSON<EvalDataset>('/api/v1/desk/evals/datasets', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  listEvalCases: (token: string, datasetId: string) =>
    requestJSON<{ cases: EvalCase[] }>(`/api/v1/desk/evals/datasets/${datasetId}/cases`, {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.cases ?? []),

  createEvalCase: (token: string, datasetId: string, payload: Record<string, unknown>) =>
    requestJSON<EvalCase>(`/api/v1/desk/evals/datasets/${datasetId}/cases`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteEvalCase: (token: string, caseId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/evals/cases/${caseId}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  promoteFeedbackToEval: (token: string, feedbackId: string, datasetId = '') =>
    requestJSON<EvalCase>(`/api/v1/desk/feedback/${feedbackId}/promote-eval`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ dataset_id: datasetId }),
    }),

  listEvalRuns: (token: string, datasetId = '') =>
    requestJSON<{ runs: EvalRun[] }>(
      `/api/v1/desk/evals/runs${datasetId ? `?dataset_id=${encodeURIComponent(datasetId)}` : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.runs ?? []),

  runEvalExperiment: (
    token: string,
    payload: {
      dataset_id: string
      candidate_name: string
      model_slot?: string
      prompt_override?: string
      memory_mode?: EvalMemoryMode
      judge_enabled?: boolean
      trials?: number
      splits?: string[]
    },
  ) =>
    requestJSON<{ run: EvalRun; results: EvalCaseResult[] }>('/api/v1/desk/evals/runs', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  getEvalRun: (token: string, runId: string) =>
    requestJSON<{ run: EvalRun; results: EvalCaseResult[] }>(`/api/v1/desk/evals/runs/${runId}`, {
      headers: { Authorization: `Bearer ${token}` },
    }),

  compareEvalRuns: (token: string, runA: string, runB: string) =>
    requestJSON<EvalCompareResult>(
      `/api/v1/desk/evals/compare?run_a=${encodeURIComponent(runA)}&run_b=${encodeURIComponent(runB)}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  replayEvalConversation: (
    token: string,
    payload: {
      conversation_id: string
      candidate_prompt?: string
      candidate_profile_slug?: string
      max_turns?: number
    },
  ) =>
    requestJSON<EvalReplayResponse>('/api/v1/desk/evals/replay', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  runEvalCalibration: (token: string) =>
    requestJSON<EvalCalibrationReport>('/api/v1/desk/evals/calibrate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({}),
    }),

  runEvalRedTeam: (token: string, payload: EvalRedTeamRequest) =>
    requestJSON<EvalRedTeamReport>('/api/v1/desk/evals/redteam', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  runEvalMemoryAblation: (token: string, scenarioIds?: string[]) =>
    requestJSON<MemoryAblationReport>('/api/v1/desk/evals/memory-ablation', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(scenarioIds?.length ? { scenario_ids: scenarioIds } : {}),
    }),

  runRSICycle: (
    token: string,
    payload: {
      dataset_id?: string
      trials?: number
      auto_promote?: boolean
      judge_enabled?: boolean
      include_online_mining?: boolean
      include_red_team?: boolean
    },
  ) =>
    requestJSON<RSICycleDetail>('/api/v1/desk/evals/rsi/cycles', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  listRSICycles: (token: string) =>
    requestJSON<{ cycles: RSICycle[] }>('/api/v1/desk/evals/rsi/cycles', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.cycles ?? []),

  listRSIRevisions: (token: string) =>
    requestJSON<{ revisions: RSIArtifactRevision[] }>('/api/v1/desk/evals/rsi/revisions', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.revisions ?? []),

  rollbackRSIRevision: (token: string, revisionId: string) =>
    requestJSON<{ revision: RSIArtifactRevision; rolled_back: boolean; summary: string }>(
      `/api/v1/desk/evals/rsi/revisions/${revisionId}/rollback`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({}),
      },
    ),

  // --- Phase 4: Settings, Channels, Memories, Automations, Workspaces ---

  getSettings: (token: string) =>
    requestJSON<{ settings: WorkspaceSettings; workspace_slug: string; visitor_app_url: string }>(
      '/api/v1/desk/settings',
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  updateSettings: (
    token: string,
    payload: Omit<WorkspaceSettings, 'workspace_id' | 'has_api_key' | 'updated_at'> & {
      llm_api_key?: string
      mcp_servers: MCPServerConfig[]
    },
  ) =>
    requestJSON<{ settings: WorkspaceSettings }>('/api/v1/desk/settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  testModelConnection: (
    token: string,
    payload: { llm_base_url?: string; llm_api_key?: string; primary_model?: string },
  ) =>
    requestJSON<{ ok: boolean; latency_ms: number; model?: string; message: string }>(
      '/api/v1/desk/settings/test-model',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify(payload),
      },
    ),

  testToolServer: (token: string, endpoint: string) =>
    requestJSON<{ ok: boolean; latency_ms: number; status_code?: number; message: string }>(
      '/api/v1/desk/settings/test-tool',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ endpoint }),
      },
    ),

  listChannels: (token: string) =>
    requestJSON<{ channels: ChannelRecord[] }>('/api/v1/desk/channels', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.channels ?? []),

  createChannel: (
    token: string,
    payload: { kind: ChannelRecord['kind']; name: string; config?: Record<string, unknown> },
  ) =>
    requestJSON<ChannelRecord>('/api/v1/desk/channels', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  updateChannel: (
    token: string,
    id: string,
    payload: { name: string; status: 'active' | 'paused'; config?: Record<string, unknown> },
  ) =>
    requestJSON<ChannelRecord>(`/api/v1/desk/channels/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteChannel: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/channels/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  simulateChannelMessage: (
    channelId: string,
    secret: string,
    payload: { user_id: string; user_name: string; text: string },
  ) =>
    requestJSON<{ conversation_id: string; channel_kind: string; reply: string }>(
      `/api/v1/channels/${channelId}/webhook`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Channel-Secret': secret },
        body: JSON.stringify(payload),
      },
    ),

  listConversationMemories: (token: string, convId: string, includeHistory = false) =>
    requestJSON<VisitorMemoryBundle>(
      `/api/v1/desk/conversations/${convId}/memories${includeHistory ? '?include_history=true' : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => ({
      memories: r.memories ?? [],
      pending: r.pending ?? [],
      history: r.history ?? [],
      visitor_memory_enabled: r.visitor_memory_enabled ?? true,
      generation: r.generation ?? 1,
      workspace_mode: r.workspace_mode ?? 'auto',
    })),

  addConversationMemory: (
    token: string,
    convId: string,
    category: VisitorMemory['category'],
    content: string,
    tier: 'stable' | 'ephemeral' = 'stable',
  ) =>
    requestJSON<VisitorMemory>(`/api/v1/desk/conversations/${convId}/memories`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ category, content, tier }),
    }),

  updateVisitorMemory: (
    token: string,
    memoryId: string,
    payload: { category: VisitorMemory['category']; content: string; tier?: 'stable' | 'ephemeral' },
  ) =>
    requestJSON<VisitorMemory>(`/api/v1/desk/memories/${memoryId}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  approveVisitorMemory: (token: string, memoryId: string) =>
    requestJSON<VisitorMemory>(`/api/v1/desk/memories/${memoryId}/approve`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  rejectVisitorMemory: (token: string, memoryId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/memories/${memoryId}/reject`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  deleteVisitorMemory: (token: string, memoryId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/memories/${memoryId}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  setVisitorMemoryEnabled: (token: string, convId: string, enabled: boolean) =>
    requestJSON<{ visitor_id: string; enabled: boolean; generation: number }>(
      `/api/v1/desk/conversations/${convId}/memory-state`,
      {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ enabled }),
      },
    ),

  clearConversationMemories: (token: string, convId: string) =>
    requestJSON<{ status: string; generation: number }>(`/api/v1/desk/conversations/${convId}/memories`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listAutomations: (token: string) =>
    requestJSON<{ rules: AutomationRule[] }>('/api/v1/desk/automations', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.rules ?? []),

  toggleAutomation: (token: string, id: string, enabled: boolean) =>
    requestJSON<AutomationRule>(`/api/v1/desk/automations/${id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ enabled }),
    }),

  runAutomationNow: (token: string, id: string) =>
    requestJSON<AutomationRule>(`/api/v1/desk/automations/${id}/run`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listWorkspaces: (token: string) =>
    requestJSON<{ workspaces: WorkspaceMembership[]; current_workspace_id: string }>(
      '/api/v1/desk/workspaces',
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  createWorkspace: (token: string, name: string, slug = '') =>
    requestJSON<{ id: string; slug: string; name: string }>('/api/v1/desk/workspaces', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ name, slug }),
    }),

  switchWorkspace: (token: string, workspaceId: string) =>
    requestJSON<OperatorLoginResponse>(`/api/v1/desk/workspaces/${workspaceId}/switch`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  getProfile: (token: string) =>
    requestJSON<OperatorProfile>('/api/v1/desk/profile', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  updateProfile: (
    token: string,
    payload: {
      name: string
      avatar_url: string
      status: 'online' | 'busy' | 'away'
      wecom_userid?: string
      feishu_open_id?: string
    },
  ) =>
    requestJSON<OperatorProfile>('/api/v1/desk/profile', {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  uploadAvatar: async (token: string, file: File): Promise<{ url: string }> => {
    const fd = new FormData()
    fd.append('file', file)
    return requestJSON<{ url: string }>('/api/v1/desk/profile/avatar', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
      body: fd,
    })
  },

  listSkillGroups: (token: string) =>
    requestJSON<{ skill_groups: SkillGroup[] }>('/api/v1/desk/skill-groups', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.skill_groups ?? []),

  upsertSkillGroup: (
    token: string,
    slug: string,
    payload: {
      name: string
      description: string
      priority_weight: number
      auto_route_keywords: string[]
      default_wecom_userid: string
      default_feishu_open_id: string
    },
  ) =>
    requestJSON<SkillGroup>(`/api/v1/desk/skill-groups/${encodeURIComponent(slug)}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  assignSkillGroup: (token: string, convId: string, skillGroupSlug: string) =>
    requestJSON<{ status: string; skill_group_slug: string }>(
      `/api/v1/desk/conversations/${convId}/skill-group`,
      {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ skill_group_slug: skillGroupSlug }),
      },
    ),

  listQAReports: (token: string, status = '') =>
    requestJSON<{ reports: QAReport[]; summary: QASummary }>(
      `/api/v1/desk/qa/reports${status ? `?status=${encodeURIComponent(status)}` : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  inspectConversationQA: (token: string, convId: string) =>
    requestJSON<QAReport>(`/api/v1/desk/qa/conversations/${convId}/inspect`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  markQAReviewed: (token: string, reportId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/qa/reports/${reportId}/review`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listKnowledgeMining: (token: string, status = '') =>
    requestJSON<{ items: KnowledgeMiningItem[] }>(
      `/api/v1/desk/knowledge/mining${status ? `?status=${encodeURIComponent(status)}` : ''}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.items ?? []),

  adoptMiningItem: (token: string, itemId: string, payload: AdoptMiningPayload) =>
    requestJSON<{ doc_id: string }>(`/api/v1/desk/knowledge/mining/${itemId}/adopt`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  ignoreMiningItem: (token: string, itemId: string, reason = '') =>
    requestJSON<{ status: string }>(`/api/v1/desk/knowledge/mining/${itemId}/ignore`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ reason }),
    }),

  listAPIToolGroups: (token: string) =>
    requestJSON<{ groups: APIToolGroup[] }>('/api/v1/desk/api-tool-groups', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.groups ?? []),

  upsertAPIToolGroup: (
    token: string,
    payload: {
      id?: string
      name: string
      base_url: string
      auth_kind: 'none' | 'bearer' | 'hmac_sha256'
      auth_header: string
      auth_secret?: string
      description: string
      tools: APIToolSpec[]
      enabled?: boolean
    },
  ) =>
    requestJSON<APIToolGroup>('/api/v1/desk/api-tool-groups', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteAPIToolGroup: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/api-tool-groups/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  testAPITool: (
    token: string,
    groupId: string,
    payload: { method: 'GET' | 'POST'; path: string; params: Record<string, unknown> },
  ) =>
    requestJSON<APIToolTestResult>(`/api/v1/desk/api-tool-groups/${groupId}/test`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  listAgentProfiles: (token: string) =>
    requestJSON<{ profiles: AgentProfile[]; tool_catalog: ToolDescriptor[] }>('/api/v1/desk/agent-profiles', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  upsertAgentProfile: (
    token: string,
    payload: {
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
      enabled?: boolean
      memory_enabled?: boolean
    },
  ) =>
    requestJSON<AgentProfile>('/api/v1/desk/agent-profiles', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteAgentProfile: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/agent-profiles/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listWorkspaceSkills: (token: string) =>
    requestJSON<{ skills: WorkspaceSkill[] }>('/api/v1/desk/workspace-skills', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.skills ?? []),

  upsertWorkspaceSkill: (
    token: string,
    payload: {
      slug: string
      name: string
      description: string
      content: string
      enabled?: boolean
    },
  ) =>
    requestJSON<WorkspaceSkill>('/api/v1/desk/workspace-skills', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteWorkspaceSkill: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/workspace-skills/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listCannedResponses: (token: string) =>
    requestJSON<{ canned_responses: import('./types').CannedResponseRecord[] }>('/api/v1/desk/canned-responses', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.canned_responses ?? []),

  upsertCannedResponse: (
    token: string,
    payload: { short_code: string; title: string; content: string; category?: string },
  ) =>
    requestJSON<import('./types').CannedResponseRecord>('/api/v1/desk/canned-responses', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteCannedResponse: (token: string, id: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/canned-responses/${id}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  listMacros: (token: string) =>
    requestJSON<{ macros: import('./types').DeskMacro[] }>('/api/v1/desk/macros', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.macros ?? []),

  executeMacro: (token: string, convId: string, macroId: string) =>
    requestJSON<import('./types').MacroExecutionResult>(
      `/api/v1/desk/conversations/${convId}/macros/${macroId}/execute`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  snoozeConversation: (token: string, convId: string, durationMinutes: number) =>
    requestJSON<import('./types').SnoozeResult>(`/api/v1/desk/conversations/${convId}/snooze`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ duration_minutes: durationMinutes }),
    }),

  updateOperatorCapacity: (token: string, maxConcurrentChats: number, skillGroups: string[]) =>
    requestJSON<{ id: string; status: string; max_concurrent_chats: number; skill_groups: string[] }>(
      '/api/v1/desk/profile/capacity',
      {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ max_concurrent_chats: maxConcurrentChats, skill_groups: skillGroups }),
      },
    ),

  drainACDQueue: (token: string) =>
    requestJSON<{
      assigned_count: number
      assignments: Array<{
        conversation_id: string
        operator_id: string
        operator_name: string
        skill_group_slug: string
      }>
    }>('/api/v1/desk/acd/drain', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  clearContext: (token: string, convId: string) =>
    requestJSON<{ conversation_id: string; context_cleared_at: string }>(
      `/api/v1/desk/conversations/${convId}/clear-context`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  getConversationInsights: (token: string, convId: string) =>
    requestJSON<import('./types').VisitorInsightsBundle>(
      `/api/v1/desk/conversations/${convId}/insights`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  // --- Vera 2.0 Runtime Control Plane: Model Catalog, Channel Outbox & ADK/A2A ---

  getModelCatalog: (token: string) =>
    requestJSON<import('./types').ModelCatalogResponse>('/api/v1/desk/models/catalog', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  listChannelOutbox: (token: string, status = '', limit = 50) => {
    const qs = new URLSearchParams()
    if (status) qs.set('status', status)
    if (limit > 0) qs.set('limit', String(limit))
    const suffix = qs.toString() ? `?${qs.toString()}` : ''
    return requestJSON<import('./types').ChannelOutboxResponse>(
      `/api/v1/desk/channels/outbox${suffix}`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    )
  },

  retryChannelOutbox: (token: string, id: string) =>
    requestJSON<import('./types').ChannelOutboxItem>(
      `/api/v1/desk/channels/outbox/${encodeURIComponent(id)}/retry`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  listADKApps: (token: string) =>
    requestJSON<string[]>('/api/v1/adk/list-apps', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  getADKAppInfo: (token: string, appName = 'vera') =>
    requestJSON<import('./types').ADKAppInfoResponse>(
      `/api/v1/adk/apps/${encodeURIComponent(appName)}/app-info`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  getAgentCard: () =>
    requestJSON<import('./types').A2AAgentCard>('/.well-known/agent-card.json'),

  listEmbedChannels: (token: string) =>
    requestJSON<{ channels: import('./types').EmbedChannelRecord[] }>('/api/v1/desk/embed-channels', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.channels ?? []),

  createEmbedChannel: (token: string, payload: import('./types').EmbedChannelUpsertInput) =>
    requestJSON<import('./types').EmbedChannelRecord>('/api/v1/desk/embed-channels', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  updateEmbedChannel: (token: string, channelId: string, payload: import('./types').EmbedChannelUpsertInput) =>
    requestJSON<import('./types').EmbedChannelRecord>(
      `/api/v1/desk/embed-channels/${encodeURIComponent(channelId)}`,
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify(payload),
      },
    ),

  deleteEmbedChannel: (token: string, channelId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/embed-channels/${encodeURIComponent(channelId)}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  rotateEmbedChannelToken: (token: string, channelId: string) =>
    requestJSON<import('./types').EmbedChannelRecord>(
      `/api/v1/desk/embed-channels/${encodeURIComponent(channelId)}/rotate-token`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  issueEmbedPreviewToken: (token: string, channelId: string) =>
    requestJSON<{ session_token: string; expires_in: number }>(
      `/api/v1/desk/embed-channels/${encodeURIComponent(channelId)}/preview-token`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),
}

export const embedPublicApi = {
  getConfig: (channelId: string, embedToken: string) =>
    requestJSON<import('./types').EmbedChannelPublicConfig>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/config`,
      { headers: { Authorization: `Embed ${embedToken}` } },
    ),

  createSession: (
    channelId: string,
    embedToken: string,
    payload: { visitor_id?: string; display_name?: string; context?: Record<string, unknown> },
  ) =>
    requestJSON<import('./types').EmbedSessionCreateResponse>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Embed ${embedToken}`,
        },
        body: JSON.stringify(payload),
      },
    ),

  verifySession: (channelId: string, embedToken: string, convId: string, sig: string) =>
    requestJSON<{ valid: boolean; conversation: Conversation; messages: ChatMessage[] }>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/verify`,
      {
        method: 'POST',
        headers: {
          Authorization: `Embed ${embedToken}`,
          'X-Embed-Session': sig,
        },
      },
    ),

  streamMessage: async (
    channelId: string,
    embedToken: string,
    convId: string,
    sig: string,
    content: string,
    onEvent: (evt: AGUIEvent) => void,
    options?: { card?: OrderCard; context?: Record<string, unknown>; signal?: AbortSignal },
  ): Promise<void> => {
    const payload: Record<string, unknown> = { content }
    if (options?.card) payload.card = options.card
    if (options?.context && Object.keys(options.context).length > 0) payload.context = options.context
    const res = await fetch(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/messages`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Embed ${embedToken}`,
          'X-Embed-Session': sig,
        },
        body: JSON.stringify(payload),
        signal: options?.signal,
      },
    )
    if (!res.ok) {
      throw new Error(`Stream failed (${res.status})`)
    }
    await consumeAGUISSE(res, onEvent)
  },

  requestHandoff: (channelId: string, embedToken: string, convId: string, sig: string, reason = '') =>
    requestJSON<{ status: string; handoff_package: HandoffPackage }>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/handoff`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Embed ${embedToken}`,
          'X-Embed-Session': sig,
        },
        body: JSON.stringify({ reason }),
      },
    ),
}
