import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  ArrowRight,
  BookOpen,
  Bot,
  CheckCircle2,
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
      {!rect && <div className="vera-backdrop fixed inset-0" onClick={dismiss} />}

      {rect && (
        <div
          className="pointer-events-none fixed rounded-2xl ring-2 ring-[var(--primary)] transition-[top,left,width,height] duration-200 ease-out"
          style={{
            top: rect.top,
            left: rect.left,
            width: rect.width,
            height: rect.height,
            boxShadow: '0 0 0 9999px rgba(0, 0, 0, 0.36)',
          }}
        />
      )}

      <div
        className="vera-glass-dialog fixed w-[420px] max-w-[calc(100vw-110px)] overflow-hidden rounded-2xl transition-[top,left,opacity] duration-200 ease-out"
        style={{ top: cardTop, left: cardLeft }}
      >
        <div className="flex items-center justify-between border-b border-[var(--border)] px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 shrink-0 object-contain" />
            <div>
              <h2 className="text-[13px] font-semibold text-[var(--foreground)]">{t('onboarding.title')}</h2>
              <p className="text-[11px] text-[var(--muted-foreground)]">
                {t('onboarding.stepCounter', { current: step + 1, total: steps.length })}
              </p>
            </div>
          </div>
          <button
            type="button"
            onClick={dismiss}
            className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            aria-label={t('onboarding.skip')}
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex gap-1 border-b border-[var(--border)] bg-[var(--secondary)] px-5 py-2">
          {steps.map((s, idx) => (
            <button
              key={s.id}
              type="button"
              onClick={() => setStep(idx)}
              className={cn(
                'flex-1 cursor-pointer rounded-full py-1 text-[11px] font-medium transition-colors',
                idx === step
                  ? 'bg-[var(--primary)] text-[var(--primary-foreground)]'
                  : idx < step
                    ? 'bg-[var(--primary)]/12 text-[var(--primary)]'
                    : 'bg-[var(--accent)] text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
              )}
            >
              {idx + 1}. {s.title}
            </button>
          ))}
        </div>

        <div className="px-5 py-4">
          <div className="flex items-start gap-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-[var(--primary)]/20 bg-[var(--primary)]/10 text-[var(--primary)]">
              <Icon className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h3 className="text-sm font-semibold tracking-tight text-[var(--foreground)]">{current.title}</h3>
              <p className="mt-1 text-xs leading-relaxed text-[var(--muted-foreground)]">{current.desc}</p>
            </div>
          </div>

          <ul className="mt-3.5 space-y-2 rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3.5">
            {current.highlights.map((item) => (
              <li key={item} className="flex items-start gap-2 text-xs text-[var(--foreground)]">
                <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--primary)]" />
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
              className="inline-flex cursor-pointer items-center gap-1 text-xs font-medium text-[var(--primary)] underline-offset-4 hover:underline"
            >
              {current.ctaLabel}
              <ArrowRight className="h-3.5 w-3.5" />
            </button>
            {step === steps.length - 1 && (
              <a
                href={visitorPortalUrl}
                target="_blank"
                rel="noreferrer"
                className="text-xs text-[var(--muted-foreground)] underline-offset-4 hover:text-[var(--foreground)] hover:underline"
              >
                {t('onboarding.openVisitor')}
              </a>
            )}
          </div>
        </div>

        <div className="flex items-center justify-between border-t border-[var(--border)] bg-[var(--secondary)] px-5 py-3">
          <button
            type="button"
            onClick={dismiss}
            className="cursor-pointer text-xs text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)]"
          >
            {t('onboarding.skip')}
          </button>
          <div className="flex items-center gap-2">
            {step > 0 && (
              <button
                type="button"
                onClick={() => setStep((s) => s - 1)}
                className="cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                {t('onboarding.prev')}
              </button>
            )}
            {step < steps.length - 1 ? (
              <button
                type="button"
                onClick={() => setStep((s) => s + 1)}
                className="cursor-pointer rounded-lg bg-[var(--primary)] px-3.5 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-colors hover:brightness-105"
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
                className="cursor-pointer rounded-lg bg-[var(--primary)] px-3.5 py-1.5 text-xs font-medium text-[var(--primary-foreground)] transition-colors hover:brightness-105"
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
