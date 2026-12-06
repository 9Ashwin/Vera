const PROVIDER_DISPLAY: Record<string, string> = {
  openai: 'OpenAI',
  anthropic: 'Anthropic',
  gemini: 'Gemini',
  deepseek: 'DeepSeek',
  qwen: 'Qwen',
  glm: 'GLM',
}

export const PROVIDER_ORDER = ['openai', 'anthropic', 'gemini', 'deepseek', 'qwen', 'glm']

export function formatProviderName(provider: string): string {
  const key = provider.trim().toLowerCase()
  return PROVIDER_DISPLAY[key] ?? (provider || '-')
}

export function formatTokenCount(count?: number): string {
  if (!count || count <= 0) return '-'
  if (count >= 1_000_000) {
    const val = count / 1_000_000
    return `${val % 1 === 0 ? val.toFixed(0) : val.toFixed(2).replace(/0$/, '')}M`
  }
  if (count >= 1_000) {
    return `${Math.round(count / 1_000)}K`
  }
  return String(count)
}
