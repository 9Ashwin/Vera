import type {
  AGUIEvent,
  ApprovalRecord,
  AssistSuggestion,
  AuditLogRow,
  ChatMessage,
  Conversation,
  CRMProfileResponse,
  DemoBuyer,
  EvalCase,
  EvalCaseResult,
  EvalCompareResult,
  EvalDataset,
  EvalRun,
  FallbackRule,
  FeedbackRow,
  FeedbackStats,
  HandoffPackage,
  KnowledgeDoc,
  KnowledgeSearchHit,
  MetricsResponse,
  OperatorLoginResponse,
  OrderCard,
  Principal,
  ProactivePromptsResponse,
  SkillSummary,
  TicketEvent,
  TicketRecord,
  TicketStats,
  ToolExecutionRecord,
  VisitorTokenResponse,
  WorkspaceOperator,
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

  streamMessage: async (
    token: string,
    convId: string,
    content: string,
    onEvent: (evt: AGUIEvent) => void,
    card?: OrderCard,
  ): Promise<void> => {
    const res = await fetch(`/api/v1/visitor/conversations/${convId}/messages`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Visitor-Token': token },
      body: JSON.stringify(card ? { content, card } : { content }),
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
      judge_enabled?: boolean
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
}
