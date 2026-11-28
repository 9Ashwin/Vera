import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  ArrowRight,
  BookOpen,
  Bot,
  CheckCircle2,
  Compass,
  FlaskConical,
  Settings,
  X,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import { cn } from '@/components/ui'

interface OnboardingWizardProps {
  open: boolean
  onClose: () => void
  visitorPortalUrl: string
}

interface SpotlightRect {
  top: number
  left: number
  width: number
  height: number
}

export function OnboardingWizard({ open, onClose, visitorPortalUrl }: OnboardingWizardProps) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const [step, setStep] = useState(0)
  const [rect, setRect] = useState<SpotlightRect | null>(null)

  const steps = [
    {
      id: 'models',
      route: '/desk/settings',
      selector: '[data-tour="nav-settings"]',
      icon: Settings,
      title: t('onboarding.step1Title'),
      desc: t('onboarding.step1Desc'),
      highlights: [
        t('onboarding.step1Point1'),
        t('onboarding.step1Point2'),
        t('onboarding.step1Point3'),
      ],
      ctaLabel: t('onboarding.step1Cta'),
    },
    {
      id: 'knowledge',
      route: '/desk/knowledge',
      selector: '[data-tour="nav-knowledge"]',
      icon: BookOpen,
      title: t('onboarding.step2Title'),
      desc: t('onboarding.step2Desc'),
      highlights: [
        t('onboarding.step2Point1'),
        t('onboarding.step2Point2'),
        t('onboarding.step2Point3'),
      ],
      ctaLabel: t('onboarding.step2Cta'),
    },
    {
      id: 'profiles',
      route: '/desk/approvals',
      selector: '[data-tour="nav-approvals"]',
      icon: Bot,
      title: t('onboarding.step3Title'),
      desc: t('onboarding.step3Desc'),
      highlights: [
        t('onboarding.step3Point1'),
        t('onboarding.step3Point2'),
        t('onboarding.step3Point3'),
      ],
      ctaLabel: t('onboarding.step3Cta'),
    },
    {
      id: 'evals',
      route: '/desk/evals',
      selector: '[data-tour="nav-evals"]',
      icon: FlaskConical,
      title: t('onboarding.step4Title'),
      desc: t('onboarding.step4Desc'),
      highlights: [
        t('onboarding.step4Point1'),
        t('onboarding.step4Point2'),
        t('onboarding.step4Point3'),
      ],
      ctaLabel: t('onboarding.step4Cta'),
    },
  ]

  const current = steps[step]

  const measureTarget = useCallback(() => {
    if (!open) return
    const el = document.querySelector(current.selector)
    if (!el) {
      setRect(null)
      return
    }
    const box = el.getBoundingClientRect()
    const pad = 6
    setRect({
      top: Math.max(4, box.top - pad),
      left: Math.max(4, box.left - pad),
      width: box.width + pad * 2,
      height: box.height + pad * 2,
    })
  }, [open, current.selector])

  useEffect(() => {
    if (!open) return
    navigate(current.route)
    const timer = window.setTimeout(measureTarget, 60)
    window.addEventListener('resize', measureTarget)
    return () => {
      window.clearTimeout(timer)
      window.removeEventListener('resize', measureTarget)
    }
  }, [open, current.route, measureTarget, navigate])

  if (!open) return null

  const Icon = current.icon

  const dismiss = () => {
    localStorage.setItem('vera_onboarding_dismissed', '1')
    onClose()
  }

  const cardTop = rect
    ? Math.min(Math.max(24, rect.top - 12), Math.max(24, window.innerHeight - 430))
    : 120
  const cardLeft = rect ? rect.left + rect.width + 18 : 96

  return (
    <div className="fixed inset-0 z-50" role="dialog" aria-modal="true" aria-label={t('onboarding.title')}>
      {/* Clickable dim backdrop (when spotlight is active, the cutout ring casts the backdrop shadow) */}
      {!rect && <div className="fixed inset-0 bg-zinc-950/40 backdrop-blur-[1px]" onClick={dismiss} />}

      {/* Animated Spotlight Cutout Ring around Target Nav Element */}
      {rect && (
        <div
          className="pointer-events-none fixed rounded-2xl ring-2 ring-[#d4a459] transition-all duration-200 ease-out"
          style={{
            top: rect.top,
            left: rect.left,
            width: rect.width,
            height: rect.height,
            boxShadow: '0 0 0 9999px rgba(15, 23, 42, 0.44)',
          }}
        />
      )}

      {/* Floating Tour Popover anchored next to spotlighted element */}
      <div
        className="fixed w-[420px] max-w-[calc(100vw-110px)] overflow-hidden rounded-2xl border border-zinc-200/90 bg-white shadow-2xl transition-all duration-200 ease-out"
        style={{ top: cardTop, left: cardLeft }}
      >
        <div className="flex items-center justify-between border-b border-zinc-100 px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-[#17253d] text-white">
              <Compass className="h-3.5 w-3.5" />
            </div>
            <div>
              <h2 className="text-xs font-semibold text-zinc-950">{t('onboarding.title')}</h2>
              <p className="text-[11px] text-zinc-400">
                {t('onboarding.stepCounter', { current: step + 1, total: steps.length })}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={dismiss}
            className="rounded-lg p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700"
            aria-label={t('onboarding.skip')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex gap-1 border-b border-zinc-100 bg-[#FAFAFA] px-5 py-2">
          {steps.map((s, idx) => (
            <button
              key={s.id}
              type="button"
              onClick={() => setStep(idx)}
              className={cn(
                'flex-1 rounded-full py-1 text-[10px] font-medium transition',
                idx === step
                  ? 'bg-[#17253d] text-white'
                  : idx < step
                    ? 'bg-zinc-200/80 text-zinc-700 hover:bg-zinc-200'
                    : 'bg-zinc-100 text-zinc-400 hover:text-zinc-600',
              )}
            >
              {idx + 1}. {s.title}
            </button>
          ))}
        </div>

        <div className="px-5 py-4">
          <div className="flex items-start gap-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-zinc-200/80 bg-[#FAFAFA] text-[#17253d]">
              <Icon className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h3 className="text-sm font-semibold tracking-tight text-zinc-950">{current.title}</h3>
              <p className="mt-1 text-xs leading-relaxed text-zinc-500">{current.desc}</p>
            </div>
          </div>

          <ul className="mt-3.5 space-y-2 rounded-xl border border-zinc-200/70 bg-[#FAFAFA]/70 p-3.5">
            {current.highlights.map((item) => (
              <li key={item} className="flex items-start gap-2 text-xs text-zinc-700">
                <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[#17253d]" />
                <span>{item}</span>
              </li>
            ))}
          </ul>

          <div className="mt-3 flex items-center justify-between">
            <button
              type="button"
              onClick={() => {
                dismiss()
                navigate(current.route)
              }}
              className="inline-flex items-center gap-1 text-xs font-medium text-[#17253d] underline-offset-4 hover:underline"
            >
              {current.ctaLabel}
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
            {step === steps.length - 1 && (
              <a
                href={visitorPortalUrl}
                target="_blank"
                rel="noreferrer"
                className="text-xs text-zinc-500 underline-offset-4 hover:text-zinc-900 hover:underline"
              >
                {t('onboarding.openVisitor')}
              </a>
            )}
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-zinc-100 bg-[#FAFAFA]/60 px-5 py-3">
          <button
            type="button"
            onClick={dismiss}
            className="text-xs text-zinc-400 transition hover:text-zinc-700"
          >
            {t('onboarding.skip')}
          </button>
          <div className="flex items-center gap-2">
            {step > 0 && (
              <button
                type="button"
                onClick={() => setStep((s) => s - 1)}
                className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs font-medium text-zinc-700 hover:bg-zinc-50"
              >
                {t('onboarding.prev')}
              </button>
            )}
            {step < steps.length - 1 ? (
              <button
                type="button"
                onClick={() => setStep((s) => s + 1)}
                className="rounded-lg bg-[#17253d] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#24395a]"
              >
                {t('onboarding.next')}
              </button>
            ) : (
              <button
                type="button"
                onClick={() => {
                  dismiss()
                  navigate('/desk')
                }}
                className="rounded-lg bg-[#17253d] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#24395a]"
              >
                {t('onboarding.finish')}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
