import { requestJSON } from '@/lib/http'
import type { UpsertKnowledgeOptions } from '@/lib/knowledgeGovernance'
import type {
  ApprovalRecord,
  AssistSuggestion,
  AuditLogRow,
  CRMProfileResponse,
  ChatMessage,
  Conversation,
  HandoffPackage,
  KnowledgeChunk,
  KnowledgeDoc,
  KnowledgeRevision,
  KnowledgeSearchHit,
  MetricsResponse,
  OperatorLoginResponse,
  OperatorProfile,
  Principal,
  TicketEvent,
  TicketRecord,
  TicketStats,
  ToolExecutionRecord,
  WorkspaceMembership,
  WorkspaceOperator,
} from '@/lib/types'

const inFlightSSOTickets = new Map<string, Promise<OperatorLoginResponse>>()

export const deskCoreApi = {
  getAuthConfig: () => requestJSON<import('@/lib/types').PublicAuthConfig>('/api/v1/auth/config'),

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
    requestJSON<import('@/lib/types').InvitationPreview>(`/api/v1/auth/invitations/${encodeURIComponent(inviteToken)}`),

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
    requestJSON<{ members: import('@/lib/types').MemberRecord[] }>('/api/v1/desk/members', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.members ?? []),

  createMember: (
    token: string,
    payload: { email: string; name: string; role: import('@/lib/types').OperatorRole; password?: string },
  ) =>
    requestJSON<import('@/lib/types').CreatedMemberResult>('/api/v1/desk/members', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  updateMemberRole: (token: string, memberId: string, role: import('@/lib/types').OperatorRole) =>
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
    requestJSON<{ invitations: import('@/lib/types').InvitationRecord[] }>('/api/v1/desk/invitations', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.invitations ?? []),

  createInvitation: (
    token: string,
    payload: { role: import('@/lib/types').OperatorRole; note?: string; max_uses: number; expires_in_hours: number },
  ) =>
    requestJSON<import('@/lib/types').CreatedInvitationResult>('/api/v1/desk/invitations', {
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
    requestJSON<{ api_keys: import('@/lib/types').APIKeyRecord[] }>('/api/v1/desk/api-keys', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.api_keys ?? []),

  createAPIKey: (token: string, payload: { name: string; scopes: string[] }) =>
    requestJSON<import('@/lib/types').CreatedAPIKey>('/api/v1/desk/api-keys', {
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

  reply: (token: string, convId: string, content: string) =>
    requestJSON<ChatMessage>(`/api/v1/desk/conversations/${convId}/reply`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ content }),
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

  searchKnowledgeWithStrategy: (
    token: string,
    payload: { query: string; top_k?: number; compare_fixed?: boolean; strategy?: Partial<import('@/lib/types').KnowledgeSearchStrategy> },
  ) =>
    requestJSON<import('@/lib/types').KnowledgeSearchResult>('/api/v1/desk/knowledge/search', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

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



  listCannedResponses: (token: string) =>
    requestJSON<{ canned_responses: import('@/lib/types').CannedResponseRecord[] }>('/api/v1/desk/canned-responses', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.canned_responses ?? []),

  listMacros: (token: string) =>
    requestJSON<{ macros: import('@/lib/types').DeskMacro[] }>('/api/v1/desk/macros', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.macros ?? []),

  executeMacro: (token: string, convId: string, macroId: string) =>
    requestJSON<import('@/lib/types').MacroExecutionResult>(
      `/api/v1/desk/conversations/${convId}/macros/${macroId}/execute`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  snoozeConversation: (token: string, convId: string, durationMinutes: number) =>
    requestJSON<import('@/lib/types').SnoozeResult>(`/api/v1/desk/conversations/${convId}/snooze`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ duration_minutes: durationMinutes }),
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
    requestJSON<import('@/lib/types').VisitorInsightsBundle>(
      `/api/v1/desk/conversations/${convId}/insights`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  // --- Vera 2.0 Runtime Control Plane: Model Catalog, Channel Outbox & ADK/A2A ---

}
