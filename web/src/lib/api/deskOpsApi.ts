import { requestJSON } from '@/lib/http'
import type { AdoptMiningPayload } from '@/lib/knowledgeGovernance'
import type { EvalRedTeamRequest } from '@/lib/analyticsTypes'
import type {
  APIToolGroup,
  APIToolSpec,
  APIToolTestResult,
  AgentProfile,
  AutomationRule,
  ChannelRecord,
  EvalCalibrationReport,
  EvalCase,
  EvalCaseResult,
  EvalCompareResult,
  EvalDataset,
  EvalRedTeamReport,
  EvalReplayResponse,
  EvalRun,
  PromptExperiment,
  PromptOptimizationRequest,
  PromptOptimizationResult,
  FallbackRule,
  FeedbackRow,
  FeedbackStats,
  KnowledgeMiningItem,
  MCPServerConfig,
  QAReport,
  QASummary,
  RSIArtifactRevision,
  RSICycle,
  RSICycleDetail,
  SkillGroup,
  ToolDescriptor,
  WorkspaceSettings,
  WorkspaceSkill,
} from '@/lib/types'

export const deskOpsApi = {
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

  listPromptOptimizations: (token: string) =>
    requestJSON<{ experiments: PromptExperiment[] }>('/api/v1/desk/evals/optimizations', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.experiments ?? []),

  optimizePrompt: (token: string, payload: PromptOptimizationRequest) =>
    requestJSON<PromptOptimizationResult>('/api/v1/desk/evals/optimizations', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  reviewPromptOptimization: (token: string, id: string, approve: boolean, note = '') =>
    requestJSON<PromptExperiment>(`/api/v1/desk/evals/optimizations/${id}/review`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ approve, note }),
    }),

  promotePromptOptimization: (token: string, id: string) =>
    requestJSON<PromptExperiment>(`/api/v1/desk/evals/optimizations/${id}/promote`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({}),
    }),

  rollbackPromptOptimization: (token: string, id: string, note = '') =>
    requestJSON<PromptExperiment>(`/api/v1/desk/evals/optimizations/${id}/rollback`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ note }),
    }),

  startPromptOnlineAB: (token: string, id: string) =>
    requestJSON<PromptExperiment>(`/api/v1/desk/evals/optimizations/${encodeURIComponent(id)}/start-ab`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  stopPromptOnlineAB: (token: string, id: string) =>
    requestJSON<PromptExperiment>(`/api/v1/desk/evals/optimizations/${encodeURIComponent(id)}/stop-ab`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
    }),

  getPromptOnlineABReport: (token: string, id: string) =>
    requestJSON<import('@/lib/types').OnlineABReport>(
      `/api/v1/desk/evals/optimizations/${encodeURIComponent(id)}/ab-report`,
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  listJudgeInvestigations: (token: string) =>
    requestJSON<{ investigations: import('@/lib/types').JudgeInvestigationReport[] }>(
      '/api/v1/desk/evals/judge',
      { headers: { Authorization: `Bearer ${token}` } },
    ).then((r) => r.investigations ?? []),

  runJudgeInvestigation: (
    token: string,
    payload: { conversation_id?: string; eval_run_id?: string; case_key?: string; run_counterfactual?: boolean },
  ) =>
    requestJSON<import('@/lib/types').JudgeInvestigationReport>('/api/v1/desk/evals/judge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  // --- Phase 4: Settings, Channels, Memories, Automations, Workspaces ---

  getSettings: (token: string) =>
    requestJSON<{ settings: WorkspaceSettings; workspace_slug: string; visitor_app_url: string }>(
      '/api/v1/desk/settings',
      { headers: { Authorization: `Bearer ${token}` } },
    ),

  updateSettings: (
    token: string,
    payload: Omit<WorkspaceSettings, 'workspace_id' | 'has_api_key' | 'updated_at' | 'embedding_model'> & {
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

  testToolServer: (token: string, endpoint: string, authHeader?: string) =>
    requestJSON<{ ok: boolean; mcp?: boolean; tool_count?: number; tools?: string[]; latency_ms: number; status_code?: number; message: string }>(
      '/api/v1/desk/settings/test-tool',
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ endpoint, auth_header: authHeader }),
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

  getModelCatalog: (token: string) =>
    requestJSON<import('@/lib/types').ModelCatalogResponse>('/api/v1/desk/models/catalog', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  listChannelOutbox: (token: string, status = '', limit = 50) => {
    const qs = new URLSearchParams()
    if (status) qs.set('status', status)
    if (limit > 0) qs.set('limit', String(limit))
    const suffix = qs.toString() ? `?${qs.toString()}` : ''
    return requestJSON<import('@/lib/types').ChannelOutboxResponse>(
      `/api/v1/desk/channels/outbox${suffix}`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    )
  },

  retryChannelOutbox: (token: string, id: string) =>
    requestJSON<import('@/lib/types').ChannelOutboxItem>(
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
    requestJSON<import('@/lib/types').ADKAppInfoResponse>(
      `/api/v1/adk/apps/${encodeURIComponent(appName)}/app-info`,
      {
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  getAgentCard: () =>
    requestJSON<import('@/lib/types').A2AAgentCard>('/.well-known/agent-card.json'),

  listEmbedChannels: (token: string) =>
    requestJSON<{ channels: import('@/lib/types').EmbedChannelRecord[] }>('/api/v1/desk/embed-channels', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.channels ?? []),

  createEmbedChannel: (token: string, payload: import('@/lib/types').EmbedChannelUpsertInput) =>
    requestJSON<import('@/lib/types').EmbedChannelRecord>('/api/v1/desk/embed-channels', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),

  deleteEmbedChannel: (token: string, channelId: string) =>
    requestJSON<{ status: string }>(`/api/v1/desk/embed-channels/${encodeURIComponent(channelId)}`, {
      method: 'DELETE',
      headers: { Authorization: `Bearer ${token}` },
    }),

  rotateEmbedChannelToken: (token: string, channelId: string) =>
    requestJSON<import('@/lib/types').EmbedChannelRecord>(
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

  getFaultSettings: (token: string) =>
    requestJSON<import('@/lib/types').FaultSettings>('/api/v1/desk/runtime/faults', {
      headers: { Authorization: `Bearer ${token}` },
    }),

  updateFaultRule: (
    token: string,
    faultType: string,
    payload: { enabled?: boolean; target?: string; delay_ms?: number; top_k?: number },
  ) =>
    requestJSON<import('@/lib/types').FaultRule>(
      `/api/v1/desk/runtime/faults/${encodeURIComponent(faultType)}`,
      {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify(payload),
      },
    ),

  resetFaultRule: (token: string, faultType: string) =>
    requestJSON<import('@/lib/types').FaultRule>(
      `/api/v1/desk/runtime/faults/${encodeURIComponent(faultType)}/reset`,
      {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      },
    ),

  listPolicyPacks: (token: string) =>
    requestJSON<{ packs: import('@/lib/types').PolicyPack[] }>('/api/v1/desk/runtime/policies', {
      headers: { Authorization: `Bearer ${token}` },
    }).then((r) => r.packs ?? []),

  evaluatePolicyPack: (
    token: string,
    payload: {
      pack_id: string
      tool_name: string
      locale: string
      input: Record<string, unknown>
    },
  ) =>
    requestJSON<import('@/lib/types').PolicyEvalTrace>('/api/v1/desk/runtime/policies/evaluate', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify(payload),
    }),
}
