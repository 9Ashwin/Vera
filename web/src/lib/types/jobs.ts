export type JobStatus = 'running' | 'paused' | 'completed' | 'canceled' | 'expired' | 'failed'

export type JobAction = 'pause' | 'resume' | 'cancel' | 'replan' | 'scan'

export type JobStepStatus = 'pending' | 'in_progress' | 'done' | 'failed' | 'skipped'

export interface JobStep {
  key: string
  label: string
  status: JobStepStatus
  detail?: string
  updated_at?: string | null
}

export interface JobStepInput {
  key?: string
  label: string
  status?: JobStepStatus
  detail?: string
}

export interface JobLogEntry {
  id: string
  at: string
  kind: string
  message: string
}

export interface JobRecord {
  id: string
  workspace_id: string
  conversation_id?: string
  kind: string
  title: string
  status: JobStatus
  payload?: Record<string, unknown>
  check_interval_seconds: number
  deadline?: string | null
  revision: number
  plan_version: number
  replan_count: number
  last_replan_reason?: string
  last_scan_at?: string | null
  next_scan_at?: string | null
  last_error?: string
  result_summary?: string
  logs?: JobLogEntry[]
  steps?: JobStep[]
  created_at: string
  updated_at: string
}

export interface JobMutationResult {
  job: JobRecord
  replan_required?: boolean
  replan_reason?: string
  changed_fields?: string[]
}

export interface CreateJobInput {
  kind: string
  title: string
  conversation_id?: string
  payload?: Record<string, unknown>
  check_interval_seconds?: number
  deadline?: string
  steps?: JobStepInput[]
}

export interface UpdateJobInput {
  title?: string
  payload?: Record<string, unknown>
  check_interval_seconds?: number
  deadline?: string | null
  steps?: JobStepInput[]
}

export interface FaultRule {
  fault_type: string
  description: string
  stage: string
  target: string
  enabled: boolean
  delay?: number
  top_k?: number
  environment_allowed: boolean
}

export interface FaultExecution {
  id: string
  fault_type: string
  stage: string
  target: string
  reason: string
  created_at: string
}

export interface FaultSettings {
  environment: string
  environment_allowed: boolean
  allowed_environments: string[]
  rules: FaultRule[]
  executions?: FaultExecution[]
}
