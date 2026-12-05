export type EvalMemoryMode = 'default' | 'on' | 'off'

export interface MemoryAblationArmResult {
  memory_enabled: boolean
  reply: string
  score: number
  passed: boolean
  latency_ms: number
  reasons?: string[]
}

export interface MemoryAblationScenarioResult {
  id: string
  name: string
  dimension: 'override_safety' | 'reuse_gain' | 'isolation_safety' | string
  description: string
  user_message: string
  seeded_memories: string[]
  null_arm: MemoryAblationArmResult
  memory_arm: MemoryAblationArmResult
  score_delta: number
  verdict: 'gain' | 'pass' | 'regress' | 'fail' | string
}

export interface MemoryAblationReport {
  scenarios: MemoryAblationScenarioResult[]
  null_pass_rate: number
  memory_pass_rate: number
  pass_rate_delta: number
  override_safe: boolean
  reuse_gain: boolean
  isolation_safe: boolean
  summary: string
}
