import type {
  AGUIEvent,
  ApprovalRecord,
  AuditLogRow,
  ChatMessage,
  Conversation,
  DemoBuyer,
  HandoffPackage,
  KnowledgeDoc,
  KnowledgeSearchHit,
  MetricsResponse,
  OperatorLoginResponse,
  Principal,
  SkillSummary,
  ToolExecutionRecord,
  VisitorTokenResponse,
} from './types'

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
  listDemoBuyers: () =>
    requestJSON<{ buyers: DemoBuyer[] }>('/api/v1/visitor/demos').then((r) => r.buyers),

  issueToken: (externalId?: string, displayName?: string) =>
    requestJSON<VisitorTokenResponse>('/api/v1/visitor/token', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ external_id: externalId ?? '', display_name: displayName ?? '' }),
    }),

  listConversations: (token: string) =>
    requestJSON<{ conversations: Conversation[] }>('/api/v1/visitor/conversations', {
      headers: { 'X-Visitor-Token': token },
    }).then((r) => r.conversations ?? []),

  createConversation: (token: string) =>
    requestJSON<Conversation>('/api/v1/visitor/conversations', {
      method: 'POST',
      headers: { 'X-Visitor-Token': token },
    }),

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

  submitCSAT: (token: string, convId: string, score: number, comment = '') =>
    requestJSON<{ status: string }>(`/api/v1/visitor/conversations/${convId}/csat`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ score, comment }),
    }),

  streamMessage: async (
    token: string,
    convId: string,
    content: string,
    onEvent: (evt: AGUIEvent) => void,
  ): Promise<void> => {
    const res = await fetch(`/api/v1/visitor/conversations/${convId}/messages`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify({ content }),
    })
    if (!res.ok || !res.body) {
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
  },
}

export const deskApi = {
  login: (email: string, password: string) =>
    requestJSON<OperatorLoginResponse>('/api/v1/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email, password }),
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

  listKnowledge: (token: string) =>
    requestJSON<{ documents: KnowledgeDoc[] }>('/api/v1/desk/knowledge', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.documents ?? []),

  searchKnowledge: (token: string, q: string) =>
    requestJSON<{ hits: KnowledgeSearchHit[] }>(
      `/api/v1/desk/knowledge/search?q=${encodeURIComponent(q)}`,
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.hits ?? []),

  upsertKnowledge: (token: string, title: string, slug: string, content: string) =>
    requestJSON<KnowledgeDoc>('/api/v1/desk/knowledge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ title, slug, content }),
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
}
