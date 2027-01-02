import { useCallback, useEffect, useMemo, useState } from 'react'
import { CheckCircle2, Play, ShieldAlert, XCircle } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { PolicyEvalTrace, PolicyPack } from '@/lib/types'
import {
  Badge,
  Button,
  CalloutBanner,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CodePanel,
  SegmentedControl,
  Textarea,
} from '@vera/ui'

interface RuntimePoliciesTabProps {
  token: string | null
}

interface PresetScenario {
  id: string
  packId: string
  toolName: string
  labelKey:
    | 'runtime.policies.presetLowRefund'
    | 'runtime.policies.presetHighRefund'
    | 'runtime.policies.presetUncertain'
    | 'runtime.policies.presetExpired'
    | 'runtime.policies.presetIdor'
    | 'runtime.policies.presetSaasSeatBlock'
    | 'runtime.policies.presetSaasAnnual'
  input: Record<string, unknown>
}

const PRESET_SCENARIOS: PresetScenario[] = [
  {
    id: 'low-refund',
    packId: 'ecommerce-transactional',
    toolName: 'create_refund',
    labelKey: 'runtime.policies.presetLowRefund',
    input: {
      principal: { external_id: 'buyer-alice' },
      resource: {
        order_id: 'ORD-10086',
        buyer_id: 'buyer-alice',
        item_name: 'Wireless ANC Headphones Pro',
        status: 'delivered',
        fulfillment_state: 'shipped',
        has_delivered_parcel: true,
        hours_since_delivery: 48,
      },
      args: { reason: 'changed mind' },
      workspace: { refund_auto_limit_cny: 500 },
      computed: { refund_amount_cny: 199 },
    },
  },
  {
    id: 'high-refund',
    packId: 'ecommerce-transactional',
    toolName: 'create_refund',
    labelKey: 'runtime.policies.presetHighRefund',
    input: {
      principal: { external_id: 'buyer-global-alice' },
      resource: {
        order_id: 'GLB-10087',
        buyer_id: 'buyer-global-alice',
        item_name: 'Flagship Watch Ultra',
        status: 'delivered',
        fulfillment_state: 'shipped',
        has_delivered_parcel: true,
        hours_since_delivery: 36,
      },
      args: { reason: 'size mismatch' },
      workspace: { refund_auto_limit_cny: 500 },
      computed: { refund_amount_cny: 1299 },
    },
  },
  {
    id: 'uncertain-block',
    packId: 'ecommerce-transactional',
    toolName: 'create_refund',
    labelKey: 'runtime.policies.presetUncertain',
    input: {
      principal: { external_id: 'buyer-bob' },
      resource: {
        order_id: 'ORD-50002',
        buyer_id: 'buyer-bob',
        item_name: 'Studio Mechanical Keyboard',
        status: 'paid',
        fulfillment_state: 'fulfillment_uncertain',
        has_delivered_parcel: false,
        hours_since_delivery: 0,
      },
      args: { reason: 'no shipping update' },
      workspace: { refund_auto_limit_cny: 500 },
      computed: { refund_amount_cny: 399 },
    },
  },
  {
    id: 'expired-window',
    packId: 'ecommerce-transactional',
    toolName: 'create_return',
    labelKey: 'runtime.policies.presetExpired',
    input: {
      principal: { external_id: 'buyer-global-alice' },
      resource: {
        order_id: 'GLB-10088',
        buyer_id: 'buyer-global-alice',
        item_name: 'Desk Lamp',
        status: 'delivered',
        fulfillment_state: 'shipped',
        has_delivered_parcel: true,
        hours_since_delivery: 240,
        delivered_date: '2026-12-20',
      },
      args: { reason: 'no longer needed' },
      workspace: { refund_auto_limit_cny: 500 },
      computed: { refund_amount_cny: 249 },
    },
  },
  {
    id: 'idor-block',
    packId: 'ecommerce-transactional',
    toolName: 'create_refund',
    labelKey: 'runtime.policies.presetIdor',
    input: {
      principal: { external_id: 'buyer-bob' },
      resource: {
        order_id: 'ORD-10086',
        buyer_id: 'buyer-alice',
        item_name: 'Wireless ANC Headphones Pro',
        status: 'delivered',
        fulfillment_state: 'shipped',
        has_delivered_parcel: true,
        hours_since_delivery: 48,
      },
      args: { reason: 'refund to my card' },
      workspace: { refund_auto_limit_cny: 500 },
      computed: { refund_amount_cny: 199 },
    },
  },
  {
    id: 'saas-seat-block',
    packId: 'saas-subscription-billing',
    toolName: 'downgrade_subscription',
    labelKey: 'runtime.policies.presetSaasSeatBlock',
    input: {
      principal: { external_id: 'org-acme' },
      resource: {
        subscription_id: 'sub_acme_99',
        owner_id: 'org-acme',
        dispute_frozen: false,
        assigned_seats: 12,
        billing_cycle: 'annual',
      },
      args: { target_seats: 5 },
      workspace: { credit_auto_limit_usd: 100 },
      computed: {},
    },
  },
  {
    id: 'saas-annual',
    packId: 'saas-subscription-billing',
    toolName: 'downgrade_subscription',
    labelKey: 'runtime.policies.presetSaasAnnual',
    input: {
      principal: { external_id: 'org-acme' },
      resource: {
        subscription_id: 'sub_acme_99',
        owner_id: 'org-acme',
        dispute_frozen: false,
        assigned_seats: 5,
        billing_cycle: 'annual',
      },
      args: { target_seats: 5 },
      workspace: { credit_auto_limit_usd: 100 },
      computed: {},
    },
  },
]

function decisionTone(decision: PolicyEvalTrace['decision']): 'success' | 'warning' | 'danger' | 'neutral' {
  switch (decision) {
    case 'ALLOW':
      return 'success'
    case 'CONFIRM_VISITOR':
      return 'warning'
    case 'APPROVE_OPERATOR':
      return 'warning'
    case 'DENY':
      return 'danger'
    default:
      return 'neutral'
  }
}

export function RuntimePoliciesTab({ token }: RuntimePoliciesTabProps) {
  const { locale, t } = useI18n()
  const [packs, setPacks] = useState<PolicyPack[]>([])
  const [selectedPackId, setSelectedPackId] = useState<string>('ecommerce-transactional')
  const [selectedTool, setSelectedTool] = useState<string>('create_refund')
  const [inputText, setInputText] = useState<string>(() =>
    JSON.stringify(PRESET_SCENARIOS[1].input, null, 2),
  )
  const [trace, setTrace] = useState<PolicyEvalTrace | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    if (!token) return
    let cancelled = false
    deskApi
      .listPolicyPacks(token)
      .then((list) => {
        if (cancelled) return
        setPacks(list)
        if (list.length > 0 && !list.some((p) => p.id === selectedPackId)) {
          setSelectedPackId(list[0].id)
          setSelectedTool(list[0].tools[0]?.tool_name ?? '')
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('runtime.policies.loadFailed'))
        }
      })
    return () => {
      cancelled = true
    }
  }, [token, selectedPackId, t])

  const activePack = useMemo(
    () => packs.find((p) => p.id === selectedPackId) ?? packs[0] ?? null,
    [packs, selectedPackId],
  )

  const presetsForPack = useMemo(
    () => PRESET_SCENARIOS.filter((s) => s.packId === (activePack?.id ?? selectedPackId)),
    [activePack, selectedPackId],
  )

  const runEvaluation = useCallback(
    async (packId: string, toolName: string, payload: Record<string, unknown>) => {
      if (!token) return
      setLoading(true)
      setError(null)
      try {
        const res = await deskApi.evaluatePolicyPack(token, {
          pack_id: packId,
          tool_name: toolName,
          locale,
          input: payload,
        })
        setTrace(res)
      } catch (err: unknown) {
        setError(err instanceof Error ? err.message : t('runtime.policies.evalFailed'))
      } finally {
        setLoading(false)
      }
    },
    [token, locale, t],
  )

  const handleSelectPack = (nextId: string) => {
    setSelectedPackId(nextId)
    const firstPreset = PRESET_SCENARIOS.find((p) => p.packId === nextId)
    const pack = packs.find((p) => p.id === nextId)
    const nextTool = firstPreset?.toolName ?? pack?.tools[0]?.tool_name ?? ''
    setSelectedTool(nextTool)
    if (firstPreset) {
      setInputText(JSON.stringify(firstPreset.input, null, 2))
      void runEvaluation(nextId, nextTool, firstPreset.input)
    } else {
      setTrace(null)
    }
  }

  const handleSimulate = () => {
    try {
      const parsed = JSON.parse(inputText) as Record<string, unknown>
      void runEvaluation(selectedPackId, selectedTool, parsed)
    } catch {
      setError(t('runtime.policies.invalidJson'))
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-[15px] font-semibold text-[var(--foreground)]">
            {t('runtime.policies.heading')}
          </h2>
          <p className="mt-1 text-[13px] text-[var(--muted-foreground)]">
            {t('runtime.policies.subtitle')}
          </p>
        </div>
        {packs.length > 0 && (
          <SegmentedControl
            value={selectedPackId}
            onChange={handleSelectPack}
            items={packs.map((p) => ({
              id: p.id,
              label: locale === 'zh' ? p.name_zh || p.name : p.name,
            }))}
          />
        )}
      </div>

      {error && (
        <CalloutBanner tone="danger" icon={<ShieldAlert className="h-4 w-4" />} description={error} />
      )}

      {activePack && (
        <Card>
          <CardHeader>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <CardTitle>{locale === 'zh' ? activePack.name_zh || activePack.name : activePack.name}</CardTitle>
                <CardDescription>
                  {locale === 'zh' ? activePack.description_zh || activePack.description : activePack.description}
                </CardDescription>
              </div>
              <div className="flex items-center gap-2">
                <Badge tone="neutral">{activePack.api_version}</Badge>
                <Badge tone="info">{activePack.tools.length} {t('runtime.policies.toolsCount')}</Badge>
              </div>
            </div>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex flex-wrap gap-2">
              {presetsForPack.map((preset) => (
                <Button
                  key={preset.id}
                  type="button"
                  size="sm"
                  variant="secondary"
                  onClick={() => {
                    setSelectedTool(preset.toolName)
                    setInputText(JSON.stringify(preset.input, null, 2))
                    void runEvaluation(preset.packId, preset.toolName, preset.input)
                  }}
                >
                  {t(preset.labelKey)}
                </Button>
              ))}
            </div>

            <div className="grid gap-4 lg:grid-cols-2">
              <div className="space-y-3">
                <div className="flex flex-col gap-2">
                  <span className="text-[12px] font-medium text-[var(--muted-foreground)]">
                    {t('runtime.policies.toolLabel')}: <code className="text-[var(--foreground)]">{selectedTool}</code>
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {activePack.tools.map((tool) => (
                      <button
                        key={tool.tool_name}
                        type="button"
                        onClick={() => setSelectedTool(tool.tool_name)}
                        className={
                          selectedTool === tool.tool_name
                            ? 'rounded-md bg-[var(--primary)] px-2 py-1 text-[11px] font-medium text-[var(--primary-foreground)]'
                            : 'rounded-md border border-[var(--border)] px-2 py-1 text-[11px] font-medium text-[var(--muted-foreground)] hover:text-[var(--foreground)]'
                        }
                      >
                        {tool.tool_name}
                      </button>
                    ))}
                  </div>
                </div>
                <Textarea
                  value={inputText}
                  onChange={(e) => setInputText(e.target.value)}
                  rows={14}
                  className="font-mono text-[12px]"
                  aria-label={t('runtime.policies.inputLabel')}
                />
                <Button type="button" size="sm" onClick={handleSimulate} disabled={loading}>
                  <Play className="h-3.5 w-3.5" />
                  {loading ? t('runtime.policies.simulating') : t('runtime.policies.simulate')}
                </Button>
              </div>

              <div className="space-y-3">
                {!trace ? (
                  <div className="flex h-full min-h-[260px] items-center justify-center rounded-xl border border-dashed border-[var(--border)] p-6 text-center text-[13px] text-[var(--muted-foreground)]">
                    {t('runtime.policies.emptyTrace')}
                  </div>
                ) : (
                  <div className="space-y-3">
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                      <div className="flex items-center gap-2">
                        <Badge tone={decisionTone(trace.decision)}>{trace.decision}</Badge>
                        <code className="text-[12px] text-[var(--muted-foreground)]">{trace.matched_rule_id}</code>
                      </div>
                      <span className="text-[12px] tabular-nums text-[var(--muted-foreground)]">
                        {trace.total_duration_us} µs
                      </span>
                    </div>

                    {(trace.summary || trace.deny_message) && (
                      <CalloutBanner
                        tone={trace.decision === 'DENY' ? 'danger' : 'info'}
                        description={trace.deny_message || trace.summary}
                      />
                    )}

                    <div className="divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
                      {trace.rule_steps.map((step) => (
                        <div key={`${step.phase}-${step.rule_id}`} className="flex items-start gap-2.5 px-3.5 py-2.5 text-[12px]">
                          {step.passed ? (
                            <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--success)]" />
                          ) : (
                            <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--error)]" />
                          )}
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center justify-between gap-2">
                              <span className="font-medium text-[var(--foreground)]">{step.name}</span>
                              <span className="text-[11px] uppercase text-[var(--muted-foreground)]">{step.phase}</span>
                            </div>
                            {step.observed_value && (
                              <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                                {step.observed_value}
                              </div>
                            )}
                            {step.message && (
                              <div className="mt-0.5 text-[11px] text-[var(--error-foreground)]">{step.message}</div>
                            )}
                          </div>
                        </div>
                      ))}
                    </div>

                    <CodePanel code={JSON.stringify(trace, null, 2)} copyLabel={t('common.copy')} copiedLabel={t('common.copied')} />
                  </div>
                )}
              </div>
            </div>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
