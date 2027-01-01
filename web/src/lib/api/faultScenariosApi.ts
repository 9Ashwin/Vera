import { requestJSON } from '@/lib/http'
import type { FaultExecution } from '@/lib/types'

export interface FaultScenarioRuleSpec {
  fault_type: string
  enabled: boolean
  target: string
  delay_ms: number
  top_k: number
}

export type FaultScenarioConclusion = 'idle' | 'running' | 'passed' | 'failed' | 'expired'

export interface FaultDrillCheck {
  id: string
  label: string
  fault_type: string
  passed: boolean
  observed_count: number
  min_count: number
}

export interface FaultDrillScenario {
  id: string
  title: string
  description: string
  category?: string
  risk_level?: string
  stage: string
  expected: string
  active: boolean
  started_at?: string
  expires_at?: string
  elapsed_ms?: number
  conclusion?: FaultScenarioConclusion
  passed?: boolean
  rules: FaultScenarioRuleSpec[]
  checks: FaultDrillCheck[]
}

export interface FaultDrillScenarioList {
  scenarios: FaultDrillScenario[]
  environment: string
  environment_allowed: boolean
}

export interface FaultScenarioAssertion {
  key: string
  label: string
  fault_type?: string
  observed: number
  required: number
  passed: boolean
}

export interface FaultScenarioReport {
  scenario_id: string
  title: string
  description?: string
  category?: string
  risk_level?: string
  stage?: string
  status: string
  conclusion: FaultScenarioConclusion
  passed: boolean
  started_at?: string
  expires_at?: string
  finished_at?: string
  elapsed_ms: number
  assertions: FaultScenarioAssertion[]
  affected_executions: number
  rule_counts: Record<string, number>
  recent_executions: FaultExecution[]
  generated_at: string
}

function authHeaders(token: string, json = false): Record<string, string> {
  return json
    ? { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }
    : { Authorization: `Bearer ${token}` }
}

const scenarioBase = '/api/v1/desk/runtime/faults/scenarios'

export const faultScenariosApi = {
  list: (token: string) =>
    requestJSON<FaultDrillScenarioList>(scenarioBase, { headers: authHeaders(token) }),

  apply: (token: string, id: string, ttlSeconds?: number) =>
    requestJSON<FaultDrillScenario>(`${scenarioBase}/${encodeURIComponent(id)}/apply`, {
      method: 'POST',
      headers: authHeaders(token, true),
      body: ttlSeconds !== undefined ? JSON.stringify({ ttl_seconds: ttlSeconds }) : undefined,
    }),

  reset: (token: string, id: string) =>
    requestJSON<FaultDrillScenario>(`${scenarioBase}/${encodeURIComponent(id)}/reset`, {
      method: 'POST',
      headers: authHeaders(token, true),
    }),

  report: (token: string, id: string) =>
    requestJSON<FaultScenarioReport>(`${scenarioBase}/${encodeURIComponent(id)}/report`, {
      headers: authHeaders(token),
    }),
}
