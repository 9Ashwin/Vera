import { requestJSON } from '@/lib/http'

export interface FaultScenarioRuleSpec {
  fault_type: string
  enabled: boolean
  target: string
  delay_ms: number
  top_k: number
}

export type FaultScenarioConclusion = 'idle' | 'running' | 'passed' | 'failed'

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

function authHeaders(token: string, json = false): Record<string, string> {
  return json
    ? { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }
    : { Authorization: `Bearer ${token}` }
}

const scenarioBase = '/api/v1/desk/runtime/faults/scenarios'

export const faultScenariosApi = {
  list: (token: string) =>
    requestJSON<FaultDrillScenarioList>(scenarioBase, { headers: authHeaders(token) }),

  apply: (token: string, id: string) =>
    requestJSON<FaultDrillScenario>(`${scenarioBase}/${encodeURIComponent(id)}/apply`, {
      method: 'POST',
      headers: authHeaders(token, true),
    }),

  reset: (token: string, id: string) =>
    requestJSON<FaultDrillScenario>(`${scenarioBase}/${encodeURIComponent(id)}/reset`, {
      method: 'POST',
      headers: authHeaders(token, true),
    }),

}
