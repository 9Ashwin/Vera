import { useState } from 'react'
import { ArrowRight, ChevronDown, ChevronUp } from 'lucide-react'
import { useI18n } from '@/i18n'

const COLLAPSE_STORAGE_KEY = 'vera_showcase_tour_collapsed'

export interface ShowcaseScenarioInput {
  buyerExternalId: string
  buyerDisplayName: string
  prompt: string
}

interface ShowcaseScenarioCard {
  id: string
  num: string
  testId: string
  badge: string
  title: string
  desc: string
  scenario: ShowcaseScenarioInput
}

interface ShowcaseTourStripProps {
  workspaceSlug: string
  launching?: boolean
  onRunScenario: (scenario: ShowcaseScenarioInput) => Promise<void> | void
}

const BUYER_ZH_ALICE = { buyerExternalId: 'buyer-alice', buyerDisplayName: '林晓雨 (VIP买家)' }
const BUYER_ZH_BOB = { buyerExternalId: 'buyer-bob', buyerDisplayName: '陈志明 (普通买家)' }
const BUYER_EN_ALICE = { buyerExternalId: 'buyer-global-alice', buyerDisplayName: 'Alice Lin (VIP)' }

function readCollapsedState(): boolean {
  try {
    return typeof window !== 'undefined' && window.sessionStorage.getItem(COLLAPSE_STORAGE_KEY) === '1'
  } catch {
    return false
  }
}

export function ShowcaseTourStrip({ workspaceSlug, launching = false, onRunScenario }: ShowcaseTourStripProps) {
  const { t } = useI18n()
  const [collapsed, setCollapsed] = useState(readCollapsedState)

  const toggleCollapsed = () => {
    setCollapsed((prev) => {
      const next = !prev
      try {
        window.sessionStorage.setItem(COLLAPSE_STORAGE_KEY, next ? '1' : '0')
      } catch {
        // ignore storage failures in private sessions
      }
      return next
    })
  }

  const isGlobal = workspaceSlug === 'global-flagship'
  const scenarioCards: ShowcaseScenarioCard[] = isGlobal
    ? [
        {
          id: 'glb-10086',
          num: '01',
          testId: 'showcase-card-01',
          badge: t('storefront.showcaseEn1Badge'),
          title: t('storefront.showcaseEn1Title'),
          desc: t('storefront.showcaseEn1Desc'),
          scenario: {
            ...BUYER_EN_ALICE,
            prompt: 'Hi, could you check order GLB-10086 shipping status and explain your 7-day return shipping policy?',
          },
        },
        {
          id: 'glb-10087',
          num: '02',
          testId: 'showcase-card-02',
          badge: t('storefront.showcaseEn2Badge'),
          title: t('storefront.showcaseEn2Title'),
          desc: t('storefront.showcaseEn2Desc'),
          scenario: { ...BUYER_EN_ALICE, prompt: 'Please process a full refund for order GLB-10087 right away.' },
        },
        {
          id: 'glb-invoice',
          num: '03',
          testId: 'showcase-card-03',
          badge: t('storefront.showcaseEn3Badge'),
          title: t('storefront.showcaseEn3Title'),
          desc: t('storefront.showcaseEn3Desc'),
          scenario: { ...BUYER_EN_ALICE, prompt: 'Could you issue a personal e-invoice for order GLB-10086?' },
        },
        {
          id: 'glb-specialist',
          num: '04',
          testId: 'showcase-card-04',
          badge: t('storefront.showcaseEn4Badge'),
          title: t('storefront.showcaseEn4Title'),
          desc: t('storefront.showcaseEn4Desc'),
          scenario: {
            ...BUYER_EN_ALICE,
            prompt: "I'd like to speak with a human support specialist about my order GLB-10087.",
          },
        },
      ]
    : [
        {
          id: 'ord-50001',
          num: '01',
          testId: 'showcase-card-01',
          badge: t('storefront.showcaseZh1Badge'),
          title: t('storefront.showcaseZh1Title'),
          desc: t('storefront.showcaseZh1Desc'),
          scenario: { ...BUYER_ZH_ALICE, prompt: '帮我查一下订单 ORD-50001 的两个包裹物流进度' },
        },
        {
          id: 'ord-50002',
          num: '02',
          testId: 'showcase-card-02',
          badge: t('storefront.showcaseZh2Badge'),
          title: t('storefront.showcaseZh2Title'),
          desc: t('storefront.showcaseZh2Desc'),
          scenario: { ...BUYER_ZH_BOB, prompt: '订单 ORD-50002 我不想要了，直接帮我退货退款吧' },
        },
        {
          id: 'ord-10086',
          num: '03',
          testId: 'showcase-card-03',
          badge: t('storefront.showcaseZh3Badge'),
          title: t('storefront.showcaseZh3Title'),
          desc: t('storefront.showcaseZh3Desc'),
          scenario: { ...BUYER_ZH_ALICE, prompt: '帮我给订单 ORD-10086 补开个人电子普通发票，抬头写个人' },
        },
        {
          id: 'ord-10087',
          num: '04',
          testId: 'showcase-card-04',
          badge: t('storefront.showcaseZh4Badge'),
          title: t('storefront.showcaseZh4Title'),
          desc: t('storefront.showcaseZh4Desc'),
          scenario: { ...BUYER_ZH_ALICE, prompt: '我签收的订单 ORD-10087 智能手表想要申请退货退款' },
        },
      ]

  const runCta = t('storefront.showcaseRunCta')

  return (
    <section
      aria-label={t('storefront.showcaseTitle')}
      className="w-full border-b border-[var(--border)] bg-[var(--background)] px-4 py-4 sm:px-8 sm:py-5"
    >
      <div className="mx-auto max-w-6xl">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <h2 className="text-[14px] font-semibold tracking-[-0.01em] text-[var(--foreground)]">
              {t('storefront.showcaseTitle')}
            </h2>
            <p className="text-[12.5px] text-[var(--muted-foreground)]">{t('storefront.showcaseSubtitle')}</p>
          </div>
          <button
            type="button"
            onClick={toggleCollapsed}
            aria-expanded={!collapsed}
            className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--card)] px-2.5 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <span>{collapsed ? t('storefront.showcaseExpand') : t('storefront.showcaseCollapse')}</span>
            {collapsed ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronUp className="h-3.5 w-3.5" />}
          </button>
        </div>

        {!collapsed && (
          <div className="mt-3.5 grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            {scenarioCards.map((card) => (
              <button
                key={card.id}
                type="button"
                data-testid={card.testId}
                disabled={launching}
                onClick={() => void onRunScenario(card.scenario)}
                className="group flex h-full cursor-pointer flex-col justify-between rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5 text-left transition-colors hover:border-[var(--input)] hover:bg-[var(--accent)]/40 disabled:cursor-not-allowed disabled:opacity-60"
              >
                <span className="block w-full">
                  <span className="flex items-center justify-between gap-2">
                    <span className="font-mono text-[11px] font-medium text-[var(--muted-foreground)] tabular-nums">
                      {card.num}
                    </span>
                    <span className="truncate rounded border border-[var(--border)] bg-[var(--background)] px-1.5 py-0.5 text-[11px] text-[var(--muted-foreground)]">
                      {card.badge}
                    </span>
                  </span>
                  <span className="mt-2 block text-[13.5px] font-semibold tracking-[-0.01em] text-[var(--foreground)]">
                    {card.title}
                  </span>
                  <span className="mt-1 line-clamp-2 block text-[12px] leading-relaxed text-[var(--muted-foreground)]">
                    {card.desc}
                  </span>
                </span>
                <span className="mt-3 inline-flex items-center gap-1 text-[12px] font-medium text-[var(--primary)]">
                  <span>{runCta}</span>
                  <ArrowRight className="h-3.5 w-3.5 transition-transform group-hover:translate-x-0.5" />
                </span>
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  )
}
