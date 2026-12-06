import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowUpRight, Plus, Sparkles, Trash2 } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatTokenCount } from '@/components/runtime/runtimeFormat'
import { Switch, cn } from '@vera/ui'
import type { ModelCatalogSpec, SensitiveWordRule, WorkspaceSettings } from '@/lib/types'

interface SettingsPolicyPanelProps {
  token: string
  settings: WorkspaceSettings
  onChange: (next: WorkspaceSettings) => void
  apiKeyInput: string
  onChangeApiKeyInput: (val: string) => void
}

function findMatchingModel(models: ModelCatalogSpec[], rawId: string): ModelCatalogSpec | undefined {
  const q = rawId.trim().toLowerCase()
  if (!q || models.length === 0) return undefined
  const stripped = q.includes('/') ? q.slice(q.indexOf('/') + 1) : q
  return models.find((m) => {
    const mid = m.model_id.toLowerCase()
    return mid === q || mid === stripped
  })
}

export function SettingsPolicyPanel({
  token,
  settings,
  onChange,
  apiKeyInput,
  onChangeApiKeyInput,
}: SettingsPolicyPanelProps) {
  const { t } = useI18n()
  const [newWordInput, setNewWordInput] = useState('')
  const [newWordAction, setNewWordAction] = useState<SensitiveWordRule['action']>('mask')
  const [modelProbe, setModelProbe] = useState<{ ok: boolean; message: string } | null>(null)
  const [testingModel, setTestingModel] = useState(false)
  const [catalogModels, setCatalogModels] = useState<ModelCatalogSpec[]>([])

  useEffect(() => {
    if (!token) return
    let active = true
    deskApi
      .getModelCatalog(token)
      .then((res) => {
        if (active) setCatalogModels(res.models ?? [])
      })
      .catch(() => {})
    return () => {
      active = false
    }
  }, [token])

  const primarySpec = useMemo(
    () => findMatchingModel(catalogModels, settings.primary_model),
    [catalogModels, settings.primary_model],
  )
  const visionSpec = useMemo(
    () => findMatchingModel(catalogModels, settings.vision_model),
    [catalogModels, settings.vision_model],
  )
  const visionModels = useMemo(
    () => catalogModels.filter((m) => m.supports_vision),
    [catalogModels],
  )

  const formatSpecHint = (spec: ModelCatalogSpec | undefined): string | null => {
    if (!spec) return null
    const parts = [formatTokenCount(spec.context_window)]
    if (spec.supports_tools) parts.push(t('runtime.models.capToolsShort'))
    if (spec.supports_vision) parts.push(t('runtime.models.capVisionShort'))
    if (spec.supports_thinking) parts.push(t('runtime.models.capThinkingShort'))
    return t('settings.modelCatalogMatched', { summary: parts.join(' · ') })
  }

  const handleTestModel = async () => {
    if (!token) return
    setTestingModel(true)
    setModelProbe(null)
    try {
      const res = await deskApi.testModelConnection(token, {
        llm_base_url: settings.llm_base_url,
        llm_api_key: apiKeyInput.trim() || undefined,
        primary_model: settings.primary_model,
      })
      setModelProbe({ ok: res.ok, message: res.message })
    } catch (err: unknown) {
      setModelProbe({
        ok: false,
        message: err instanceof Error ? err.message : t('settings.testConnFailed'),
      })
    } finally {
      setTestingModel(false)
    }
  }

  return (
    <>
      <section className="py-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-medium text-[var(--foreground)]">
              {t('settings.modelSectionTitle')}
            </h3>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
              {t('settings.modelSectionDesc')}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Link
              to="/desk/runtime?tab=models"
              className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
            >
              <span>{t('settings.openRuntime')}</span>
              <ArrowUpRight className="h-3.5 w-3.5" />
            </Link>
            <button
              type="button"
              disabled={testingModel}
              onClick={() => void handleTestModel()}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition-colors hover:bg-[var(--secondary)]"
            >
              <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
              {testingModel ? t('settings.testing') : t('settings.testConn')}
            </button>
          </div>
        </div>

        {modelProbe && (
          <div
            className={cn(
              'mt-3 rounded-lg px-3 py-2 text-xs',
              modelProbe.ok ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-800',
            )}
          >
            {modelProbe.message}
          </div>
        )}

        <div className="mt-5 grid gap-4 sm:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.baseUrl')}
            </label>
            <input
              value={settings.llm_base_url}
              onChange={(e) => onChange({ ...settings, llm_base_url: e.target.value })}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.apiKey', {
                status: settings.has_api_key
                  ? t('settings.apiKeyConfigured')
                  : t('settings.apiKeyUnset'),
              })}
            </label>
            <input
              type="password"
              value={apiKeyInput}
              onChange={(e) => onChangeApiKeyInput(e.target.value)}
              placeholder={t('settings.apiKeyPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.primaryModel')}
            </label>
            <input
              list="vera-catalog-chat-models"
              value={settings.primary_model}
              onChange={(e) => onChange({ ...settings, primary_model: e.target.value })}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
            <datalist id="vera-catalog-chat-models">
              {catalogModels.map((m) => (
                <option key={`${m.provider}:${m.model_id}`} value={m.model_id}>
                  {m.display_name} ({m.provider})
                </option>
              ))}
            </datalist>
            {formatSpecHint(primarySpec) && (
              <p className="mt-1 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                {formatSpecHint(primarySpec)}
              </p>
            )}
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.visionModel')}
            </label>
            <input
              list="vera-catalog-vision-models"
              value={settings.vision_model}
              onChange={(e) => onChange({ ...settings, vision_model: e.target.value })}
              placeholder={t('settings.visionPlaceholder')}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
            <datalist id="vera-catalog-vision-models">
              {visionModels.map((m) => (
                <option key={`${m.provider}:${m.model_id}`} value={m.model_id}>
                  {m.display_name} ({m.provider})
                </option>
              ))}
            </datalist>
            {formatSpecHint(visionSpec) && (
              <p className="mt-1 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                {formatSpecHint(visionSpec)}
              </p>
            )}
          </div>
        </div>
      </section>

      <section className="py-6">
        <h3 className="text-sm font-medium text-[var(--foreground)]">
          {t('settings.riskSectionTitle')}
        </h3>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.brandName')}
            </label>
            <input
              value={settings.brand_name}
              onChange={(e) => onChange({ ...settings, brand_name: e.target.value })}
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.refundLimit')}
            </label>
            <input
              type="number"
              min={1}
              value={settings.refund_auto_limit_cny}
              onChange={(e) =>
                onChange({ ...settings, refund_auto_limit_cny: Number(e.target.value) || 500 })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
        </div>
        <div className="mt-4">
          <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
            {t('settings.systemPromptLabel')}
          </label>
          <textarea
            rows={4}
            value={settings.system_prompt}
            onChange={(e) => onChange({ ...settings, system_prompt: e.target.value })}
            placeholder={t('settings.systemPromptPlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs leading-relaxed focus:border-[var(--ring)] focus:outline-none"
          />
        </div>
      </section>

      <section className="py-6">
        <h3 className="text-sm font-medium text-[var(--foreground)]">
          {t('settings.memorySectionTitle')}
        </h3>
        <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
          {t('settings.memorySectionDesc')}
        </p>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.memoryModeLabel')}
            </label>
            <select
              value={settings.memory_mode ?? 'auto'}
              onChange={(e) =>
                onChange({
                  ...settings,
                  memory_mode: e.target.value as WorkspaceSettings['memory_mode'],
                })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            >
              <option value="auto">{t('settings.memoryModeAuto')}</option>
              <option value="rules_only">{t('settings.memoryModeRules')}</option>
              <option value="off">{t('settings.memoryModeOff')}</option>
            </select>
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.memoryDelayLabel')}
            </label>
            <input
              type="number"
              min={0}
              max={3600}
              value={settings.memory_extract_delay_seconds ?? 60}
              onChange={(e) =>
                onChange({
                  ...settings,
                  memory_extract_delay_seconds: Math.max(0, Math.min(3600, Number(e.target.value) || 0)),
                })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
        </div>
        <div className="mt-4 flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
          <div>
            <div className="text-xs font-medium text-[var(--foreground)]">
              {t('settings.memoryVectorRecallLabel')}
            </div>
            <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
              {t('settings.memoryVectorRecallDesc')}
            </div>
          </div>
          <Switch
            checked={settings.memory_vector_recall ?? true}
            onCheckedChange={(checked) =>
              onChange({ ...settings, memory_vector_recall: checked })
            }
            ariaLabel={t('settings.memoryVectorRecallLabel')}
          />
        </div>
        <div className="mt-4">
          <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
            {t('settings.memoryInstructionsLabel')}
          </label>
          <textarea
            rows={3}
            value={settings.memory_instructions ?? ''}
            onChange={(e) => onChange({ ...settings, memory_instructions: e.target.value })}
            placeholder={t('settings.memoryInstructionsPlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs leading-relaxed focus:border-[var(--ring)] focus:outline-none"
          />
        </div>
      </section>

      <section className="border-t border-[var(--border)] py-6">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-medium text-[var(--foreground)]">
              {t('settings.guardrailsTitle')}
            </h3>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
              {t('settings.guardrailsDesc')}
            </p>
          </div>
          <span className="rounded-full bg-[var(--accent)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--muted-foreground)] tabular-nums">
            {t('settings.kbGenerationBadge', { gen: settings.kb_generation ?? 1 })}
          </span>
        </div>

        <div className="mt-4 space-y-3">
          <div className="flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
            <div>
              <div className="text-xs font-medium text-[var(--foreground)]">
                {t('settings.piiMaskingLabel')}
              </div>
              <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                {t('settings.piiMaskingDesc')}
              </div>
            </div>
            <Switch
              checked={settings.pii_masking_enabled ?? true}
              onCheckedChange={(checked) =>
                onChange({ ...settings, pii_masking_enabled: checked })
              }
              ariaLabel={t('settings.piiMaskingLabel')}
            />
          </div>

          <div className="flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
            <div>
              <div className="text-xs font-medium text-[var(--foreground)]">
                {t('settings.semanticCacheLabel')}
              </div>
              <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                {t('settings.semanticCacheDesc')}
              </div>
            </div>
            <Switch
              checked={settings.semantic_cache_enabled ?? false}
              onCheckedChange={(checked) =>
                onChange({ ...settings, semantic_cache_enabled: checked })
              }
              ariaLabel={t('settings.semanticCacheLabel')}
            />
          </div>
        </div>

        <div className="mt-4 grid gap-4 sm:grid-cols-3">
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.approvalTimeoutLabel')}
            </label>
            <input
              type="number"
              min={0}
              max={10080}
              value={settings.approval_timeout_minutes ?? 60}
              onChange={(e) =>
                onChange({
                  ...settings,
                  approval_timeout_minutes: Math.max(0, Math.min(10080, Number(e.target.value) || 0)),
                })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.dailyTokenQuotaLabel')}
            </label>
            <input
              type="number"
              min={0}
              value={settings.daily_token_quota ?? 0}
              onChange={(e) =>
                onChange({
                  ...settings,
                  daily_token_quota: Math.max(0, Number(e.target.value) || 0),
                })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
              {t('settings.visitorDailyTurnQuotaLabel')}
            </label>
            <input
              type="number"
              min={0}
              value={settings.visitor_daily_turn_quota ?? 0}
              onChange={(e) =>
                onChange({
                  ...settings,
                  visitor_daily_turn_quota: Math.max(0, Number(e.target.value) || 0),
                })
              }
              className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
          </div>
        </div>

        <div className="mt-4 rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
          <div className="text-xs font-medium text-[var(--foreground)]">
            {t('settings.sensitiveWordsLabel')}
          </div>
          <div className="mt-2 flex flex-wrap gap-2">
            <input
              value={newWordInput}
              onChange={(e) => setNewWordInput(e.target.value)}
              placeholder={t('settings.sensitiveWordPlaceholder')}
              className="min-w-[180px] flex-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
            />
            <select
              value={newWordAction}
              onChange={(e) =>
                setNewWordAction(e.target.value as SensitiveWordRule['action'])
              }
              className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
            >
              <option value="block">{t('settings.wordActionBlock')}</option>
              <option value="mask">{t('settings.wordActionMask')}</option>
              <option value="review">{t('settings.wordActionReview')}</option>
            </select>
            <button
              type="button"
              onClick={() => {
                const w = newWordInput.trim()
                if (!w) return
                const curr = settings.sensitive_words ?? []
                if (curr.some((r) => r.word.toLowerCase() === w.toLowerCase())) return
                onChange({
                  ...settings,
                  sensitive_words: [...curr, { word: w, action: newWordAction }],
                })
                setNewWordInput('')
              }}
              className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] hover:brightness-95"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('settings.addSensitiveWord')}
            </button>
          </div>
          {(settings.sensitive_words ?? []).length > 0 && (
            <div className="mt-2.5 flex flex-wrap gap-1.5">
              {(settings.sensitive_words ?? []).map((rule, idx) => (
                <span
                  key={`${rule.word}-${idx}`}
                  className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--background)] px-2.5 py-1 text-[11px]"
                >
                  <span className="font-medium text-[var(--foreground)]">{rule.word}</span>
                  <span className="text-[var(--muted-foreground)]">({rule.action})</span>
                  <button
                    type="button"
                    onClick={() =>
                      onChange({
                        ...settings,
                        sensitive_words: (settings.sensitive_words ?? []).filter(
                          (_, i) => i !== idx,
                        ),
                      })
                    }
                    className="cursor-pointer text-[var(--muted-foreground)] hover:text-rose-600"
                  >
                    <Trash2 className="h-3 w-3" />
                  </button>
                </span>
              ))}
            </div>
          )}
        </div>
      </section>
    </>
  )
}
