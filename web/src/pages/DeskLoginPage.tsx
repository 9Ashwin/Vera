import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowRight, Compass, KeyRound, Lock } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { PublicAuthConfig } from '@/lib/types'
import { cn } from '@/components/ui'

export function DeskLoginPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { locale, setLocale, t } = useI18n()

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [inviteCode, setInviteCode] = useState(() => searchParams.get('invite') ?? '')
  const [authCfg, setAuthCfg] = useState<PublicAuthConfig>({
    demo_quick_login: false,
    sandbox_enabled: true,
    sandbox_requires_code: false,
    sandbox_ttl_hours: 24,
    sandbox_max_ai_turns: 30,
  })
  const [existingSandboxSlug, setExistingSandboxSlug] = useState<string | null>(() => {
    const savedTok = localStorage.getItem('vera_sandbox_token')
    const savedSlug = localStorage.getItem('vera_sandbox_slug')
    return savedTok && savedSlug ? savedSlug : null
  })
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [sandboxLoading, setSandboxLoading] = useState(false)

  useEffect(() => {
    deskApi
      .getAuthConfig()
      .then((cfg) => setAuthCfg(cfg))
      .catch(() => {})
  }, [])

  const handleResumeSandbox = async () => {
    const savedTok = localStorage.getItem('vera_sandbox_token')
    if (!savedTok) {
      setExistingSandboxSlug(null)
      return
    }
    setError(null)
    setSandboxLoading(true)
    try {
      const me = await deskApi.me(savedTok)
      localStorage.setItem('vera_token', savedTok)
      localStorage.setItem('vera_operator', JSON.stringify(me))
      navigate('/desk')
    } catch {
      localStorage.removeItem('vera_sandbox_token')
      localStorage.removeItem('vera_sandbox_slug')
      setExistingSandboxSlug(null)
      setError(t('login.sandboxExpired'))
    } finally {
      setSandboxLoading(false)
    }
  }

  const handleLaunchSandbox = async () => {
    setError(null)
    if (authCfg.sandbox_requires_code && !inviteCode.trim()) {
      setError(t('login.sandboxCodeRequired'))
      return
    }
    setSandboxLoading(true)
    try {
      const res = await deskApi.createSandbox(locale === 'en' ? 'en' : 'zh', inviteCode.trim())
      localStorage.setItem('vera_token', res.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(res.operator))
      localStorage.setItem('vera_sandbox_token', res.access_token)
      localStorage.setItem('vera_sandbox_slug', res.workspace_slug)
      localStorage.removeItem('vera_onboarding_dismissed')
      sessionStorage.setItem('vera_open_onboarding', '1')
      navigate('/desk')
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('login.failed'))
    } finally {
      setSandboxLoading(false)
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError(null)
    setLoading(true)
    try {
      const res = await deskApi.login(email.trim(), password)
      localStorage.setItem('vera_token', res.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(res.operator))
      navigate('/desk')
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('login.failed'))
    } finally {
      setLoading(false)
    }
  }

  const renderLangToggle = () => (
    <div
      role="radiogroup"
      aria-label={t('login.langAria')}
      className="inline-flex items-center rounded-lg border border-slate-200/90 bg-white/80 p-0.5 shadow-2xs"
    >
      {(
        [
          { id: 'zh' as const, label: t('login.langZh') },
          { id: 'en' as const, label: t('login.langEn') },
        ] as const
      ).map((opt) => {
        const active = locale === opt.id
        return (
          <button
            key={opt.id}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => setLocale(opt.id)}
            className={cn(
              'cursor-pointer rounded-md px-2.5 py-1 text-[13px] font-medium transition-[background-color,color,box-shadow] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2563EB]/30',
              active
                ? 'bg-[#0F172A] text-white shadow-2xs'
                : 'text-[#475569] hover:text-[#0F172A]',
            )}
          >
            {opt.label}
          </button>
        )
      })}
    </div>
  )

  return (
    <div className="grid min-h-screen bg-white text-[#0F172A] lg:grid-cols-[1.08fr_1fr]">
      {/* Left Swiss Gallery Light Editorial Brand Panel */}
      <aside className="relative hidden flex-col justify-between overflow-hidden border-r border-slate-200/80 bg-gradient-to-br from-[#F8FAFC] via-[#F1F5F9] to-[#EFF6FF] px-12 py-10 text-[#0F172A] lg:flex xl:px-16">
        {/* Ultra-subtle cobalt-slate architectural grid motif */}
        <svg
          aria-hidden="true"
          viewBox="0 0 800 900"
          fill="none"
          className="pointer-events-none absolute inset-0 h-full w-full"
          preserveAspectRatio="xMidYMid slice"
        >
          <defs>
            <pattern id="vera-arch-grid" width="64" height="64" patternUnits="userSpaceOnUse">
              <path d="M 64 0 L 0 0 0 64" stroke="#94A3B8" strokeWidth="0.7" strokeOpacity="0.18" />
            </pattern>
            <radialGradient id="vera-arch-glow" cx="22%" cy="28%" r="65%">
              <stop offset="0%" stopColor="#2563EB" stopOpacity="0.09" />
              <stop offset="100%" stopColor="#F8FAFC" stopOpacity="0" />
            </radialGradient>
          </defs>
          <rect width="800" height="900" fill="url(#vera-arch-grid)" />
          <rect width="800" height="900" fill="url(#vera-arch-glow)" />
          <circle cx="640" cy="720" r="240" stroke="#2563EB" strokeWidth="1" strokeOpacity="0.12" />
          <circle cx="640" cy="720" r="152" stroke="#2563EB" strokeWidth="0.75" strokeOpacity="0.09" />
          <line x1="0" y1="640" x2="800" y2="380" stroke="#2563EB" strokeWidth="0.75" strokeOpacity="0.1" />
        </svg>

        <div className="relative z-10 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-9 w-9" />
            <span className="text-[19px] font-bold tracking-[-0.02em] text-[#0F172A]">Vera</span>
          </div>
          {renderLangToggle()}
        </div>

        <div className="relative z-10 my-auto max-w-[34rem] py-12">
          <h1 className="text-[clamp(2.25rem,3.4vw,3.15rem)] font-semibold leading-[1.1] tracking-[-0.03em] text-[#0F172A]">
            {t('login.brandHeadline')}
          </h1>
          <p className="mt-5 max-w-[44ch] text-[15px] leading-relaxed text-[#475569]">
            {t('login.brandSupporting')}
          </p>
        </div>

        <div className="relative z-10 h-4" />
      </aside>

      {/* Right Gallery White Sign-In Canvas */}
      <main className="flex min-h-screen flex-col bg-white">
        <div className="flex items-center justify-between px-5 pt-5 lg:hidden">
          <div className="flex items-center gap-2.5">
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-8 w-8" />
            <span className="text-[17px] font-bold tracking-[-0.02em] text-[#0F172A]">Vera</span>
          </div>
          {renderLangToggle()}
        </div>

        <div className="flex flex-1 items-center justify-center px-5 py-10 sm:px-8">
          <div className="w-full max-w-[400px] rounded-2xl border border-slate-200/80 bg-white p-7 shadow-[0_1px_2px_rgba(15,23,42,0.04),0_12px_28px_-12px_rgba(15,23,42,0.08)] sm:p-8">
            <div>
              <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[#0F172A]">
                {t('login.title')}
              </h2>
              <p className="mt-1 text-[13.5px] text-[#475569]">{t('login.subtitle')}</p>
            </div>

            <form onSubmit={(e) => void handleSubmit(e)} className="mt-6 space-y-4">
              <div>
                <label
                  htmlFor="vera-login-email"
                  className="mb-1.5 block text-[13px] font-medium text-[#0F172A]"
                >
                  {t('login.email')}
                </label>
                <input
                  id="vera-login-email"
                  type="email"
                  required
                  autoComplete="email"
                  placeholder={t('login.emailPlaceholder')}
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
              </div>

              <div>
                <label
                  htmlFor="vera-login-password"
                  className="mb-1.5 block text-[13px] font-medium text-[#0F172A]"
                >
                  {t('login.password')}
                </label>
                <input
                  id="vera-login-password"
                  type="password"
                  required
                  autoComplete="current-password"
                  placeholder={t('login.passwordPlaceholder')}
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
              </div>

              {error && (
                <div
                  role="alert"
                  className="rounded-lg border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-[13px] text-rose-700"
                >
                  {error}
                </div>
              )}

              <button
                type="submit"
                disabled={loading}
                className="inline-flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#0F172A] px-4 text-sm font-medium text-white shadow-2xs transition-colors duration-150 ease-out hover:bg-[#1E293B] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2563EB]/40 focus-visible:ring-offset-1 disabled:cursor-not-allowed disabled:opacity-50"
              >
                <Lock className="h-4 w-4" />
                {loading ? t('login.submitting') : t('login.submit')}
              </button>
            </form>

            {authCfg.sandbox_enabled && (
              <div className="mt-6 border-t border-[var(--vera-border-hairline)] pt-5">
                {existingSandboxSlug && (
                  <button
                    type="button"
                    disabled={sandboxLoading}
                    onClick={() => void handleResumeSandbox()}
                    className="mb-2.5 inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[#BFDBFE] bg-[#EFF6FF] px-3.5 text-[13px] font-medium text-[#1D4ED8] transition-colors duration-150 ease-out hover:bg-[#DBEAFE] disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <ArrowRight className="h-3.5 w-3.5" />
                    {t('login.resumeSandbox', { slug: existingSandboxSlug })}
                  </button>
                )}

                {authCfg.sandbox_requires_code && (
                  <div className="mb-3">
                    <label
                      htmlFor="vera-sandbox-code"
                      className="mb-1.5 flex items-center gap-1.5 text-[13px] font-medium text-[#475569]"
                    >
                      <KeyRound className="h-3.5 w-3.5" />
                      {t('login.sandboxCodeLabel')}
                    </label>
                    <input
                      id="vera-sandbox-code"
                      type="text"
                      value={inviteCode}
                      onChange={(e) => setInviteCode(e.target.value)}
                      placeholder={t('login.sandboxCodePlaceholder')}
                      className="h-9 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-[13px] text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                    />
                  </div>
                )}

                <button
                  type="button"
                  disabled={sandboxLoading}
                  onClick={() => void handleLaunchSandbox()}
                  className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--vera-border-control)] bg-[#F8FAFC] px-3.5 text-[13px] font-medium text-[#0F172A] transition-colors duration-150 ease-out hover:bg-[#F1F5F9] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Compass className="h-4 w-4 text-[#2563EB]" />
                  {sandboxLoading ? t('login.launchingSandbox') : t('login.launchSandbox')}
                </button>
                <p className="mt-2 text-center text-[13px] text-[#64748B] tabular-nums">
                  {t('login.sandboxHintQuota', {
                    hours: authCfg.sandbox_ttl_hours,
                    turns: authCfg.sandbox_max_ai_turns,
                  })}
                </p>
              </div>
            )}

            {authCfg.demo_quick_login && (
              <div className="mt-5 border-t border-[var(--vera-border-hairline)] pt-4">
                <div className="mb-2 text-[13px] font-medium text-[#475569]">
                  {t('login.demoRoles')}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('admin@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-9 cursor-pointer rounded-lg border border-[var(--vera-border-control)] bg-white text-[13px] font-medium text-[#0F172A] transition-colors duration-150 ease-out hover:bg-[#F8FAFC]"
                  >
                    {t('layout.roleOwner')}
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('operator@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-9 cursor-pointer rounded-lg border border-[var(--vera-border-control)] bg-white text-[13px] font-medium text-[#0F172A] transition-colors duration-150 ease-out hover:bg-[#F8FAFC]"
                  >
                    {t('layout.roleOperator')}
                  </button>
                </div>
              </div>
            )}

            {import.meta.env.VITE_APP_MODE !== 'desk' && (
              <div className="mt-5 text-center">
                <Link
                  to="/chat"
                  className="text-[13px] font-medium text-[#2563EB] underline-offset-4 transition-colors duration-150 ease-out hover:text-[#1D4ED8] hover:underline"
                >
                  {t('login.goVisitor')}
                </Link>
              </div>
            )}
          </div>
        </div>
      </main>
    </div>
  )
}
