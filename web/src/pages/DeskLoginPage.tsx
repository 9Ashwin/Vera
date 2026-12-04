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

  const renderLangToggle = (tone: 'dark' | 'light') => (
    <div
      role="radiogroup"
      aria-label={t('login.langAria')}
      className={cn(
        'inline-flex items-center rounded-lg p-0.5',
        tone === 'dark'
          ? 'border border-white/10 bg-white/[0.06]'
          : 'border border-[var(--vera-border-hairline)] bg-[#EEF1F4]',
      )}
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
              'cursor-pointer rounded-md px-2.5 py-1 text-[13px] font-medium transition-[background-color,color] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0D6E6E]/50',
              tone === 'dark'
                ? active
                  ? 'bg-[#1A343B] text-[#F4F7F8]'
                  : 'text-[#9BB0B6] hover:text-[#F4F7F8]'
                : active
                  ? 'bg-white text-[#101B1E] shadow-2xs'
                  : 'text-[#4A5A60] hover:text-[#101B1E]',
            )}
          >
            {opt.label}
          </button>
        )
      })}
    </div>
  )

  return (
    <div className="grid min-h-screen bg-[#F6F7F9] text-[#101B1E] lg:grid-cols-[1.08fr_1fr]">
      {/* Left Architectural Marine-Slate Editorial Brand Panel */}
      <aside className="relative hidden flex-col justify-between overflow-hidden bg-[#0F1E22] px-12 py-10 text-[#F4F7F8] lg:flex xl:px-16">
        {/* Custom subtle architectural line-grid motif */}
        <svg
          aria-hidden="true"
          viewBox="0 0 800 900"
          fill="none"
          className="pointer-events-none absolute inset-0 h-full w-full opacity-[0.16]"
          preserveAspectRatio="xMidYMid slice"
        >
          <defs>
            <pattern id="vera-arch-grid" width="64" height="64" patternUnits="userSpaceOnUse">
              <path d="M 64 0 L 0 0 0 64" stroke="#B9DEDC" strokeWidth="0.75" strokeOpacity="0.45" />
            </pattern>
            <radialGradient id="vera-arch-glow" cx="24%" cy="30%" r="65%">
              <stop offset="0%" stopColor="#0D6E6E" stopOpacity="0.65" />
              <stop offset="100%" stopColor="#0F1E22" stopOpacity="0" />
            </radialGradient>
          </defs>
          <rect width="800" height="900" fill="url(#vera-arch-grid)" />
          <rect width="800" height="900" fill="url(#vera-arch-glow)" />
          <circle cx="640" cy="720" r="240" stroke="#B9DEDC" strokeWidth="1" strokeOpacity="0.4" />
          <circle cx="640" cy="720" r="152" stroke="#B9DEDC" strokeWidth="0.75" strokeOpacity="0.3" />
          <line x1="0" y1="640" x2="800" y2="380" stroke="#B9DEDC" strokeWidth="0.8" strokeOpacity="0.32" />
        </svg>

        <div className="relative z-10 flex items-center justify-between">
          <div className="flex items-center gap-3">
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-9 w-9" />
            <span className="text-[19px] font-bold tracking-[-0.02em] text-[#F4F7F8]">Vera</span>
          </div>
          {renderLangToggle('dark')}
        </div>

        <div className="relative z-10 my-auto max-w-[34rem] py-12">
          <h1 className="text-[clamp(2.25rem,3.4vw,3.15rem)] font-semibold leading-[1.1] tracking-[-0.03em] text-[#F4F7F8]">
            {t('login.brandHeadline')}
          </h1>
          <p className="mt-5 max-w-[44ch] text-[15px] leading-relaxed text-[#9BB0B6]">
            {t('login.brandSupporting')}
          </p>
        </div>

        <div className="relative z-10 h-4" />
      </aside>

      {/* Right Mineral Porcelain Sign-In Canvas */}
      <main className="flex min-h-screen flex-col bg-[#F6F7F9]">
        <div className="flex items-center justify-between px-5 pt-5 lg:hidden">
          <div className="flex items-center gap-2.5">
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-8 w-8" />
            <span className="text-[17px] font-bold tracking-[-0.02em] text-[#101B1E]">Vera</span>
          </div>
          {renderLangToggle('light')}
        </div>

        <div className="flex flex-1 items-center justify-center px-5 py-10 sm:px-8">
          <div className="w-full max-w-[400px] rounded-2xl border border-[var(--vera-border-hairline)] bg-white p-7 shadow-[0_1px_2px_rgba(16,27,30,0.04),0_12px_28px_-12px_rgba(16,27,30,0.09)] sm:p-8">
            <div>
              <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[#101B1E]">
                {t('login.title')}
              </h2>
              <p className="mt-1 text-[13.5px] text-[#4A5A60]">{t('login.subtitle')}</p>
            </div>

            <form onSubmit={(e) => void handleSubmit(e)} className="mt-6 space-y-4">
              <div>
                <label
                  htmlFor="vera-login-email"
                  className="mb-1.5 block text-[13px] font-medium text-[#101B1E]"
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
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#101B1E] placeholder:text-[#64767E] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#0D6E6E] focus:outline-none focus:ring-2 focus:ring-[#0D6E6E]/15"
                />
              </div>

              <div>
                <label
                  htmlFor="vera-login-password"
                  className="mb-1.5 block text-[13px] font-medium text-[#101B1E]"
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
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#101B1E] placeholder:text-[#64767E] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#0D6E6E] focus:outline-none focus:ring-2 focus:ring-[#0D6E6E]/15"
                />
              </div>

              {error && (
                <div
                  role="alert"
                  className="rounded-lg border border-[#C82838]/25 bg-[#C82838]/[0.07] px-3.5 py-2.5 text-[13px] text-[#C82838]"
                >
                  {error}
                </div>
              )}

              <button
                type="submit"
                disabled={loading}
                className="inline-flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#0D6E6E] px-4 text-sm font-medium text-white transition-colors duration-150 ease-out hover:bg-[#095757] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0D6E6E]/40 focus-visible:ring-offset-1 disabled:cursor-not-allowed disabled:opacity-50"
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
                    className="mb-2.5 inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[#B9DEDC] bg-[#E6F3F2] px-3.5 text-[13px] font-medium text-[#095757] transition-colors duration-150 ease-out hover:bg-[#D7ECEA] disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <ArrowRight className="h-3.5 w-3.5" />
                    {t('login.resumeSandbox', { slug: existingSandboxSlug })}
                  </button>
                )}

                {authCfg.sandbox_requires_code && (
                  <div className="mb-3">
                    <label
                      htmlFor="vera-sandbox-code"
                      className="mb-1.5 flex items-center gap-1.5 text-[13px] font-medium text-[#4A5A60]"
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
                      className="h-9 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-[13px] text-[#101B1E] placeholder:text-[#64767E] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#0D6E6E] focus:outline-none focus:ring-2 focus:ring-[#0D6E6E]/15"
                    />
                  </div>
                )}

                <button
                  type="button"
                  disabled={sandboxLoading}
                  onClick={() => void handleLaunchSandbox()}
                  className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--vera-border-control)] bg-[#F6F7F9] px-3.5 text-[13px] font-medium text-[#101B1E] transition-colors duration-150 ease-out hover:bg-[#EEF1F4] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Compass className="h-4 w-4 text-[#0D6E6E]" />
                  {sandboxLoading ? t('login.launchingSandbox') : t('login.launchSandbox')}
                </button>
                <p className="mt-2 text-center text-[13px] text-[#64767E] tabular-nums">
                  {t('login.sandboxHintQuota', {
                    hours: authCfg.sandbox_ttl_hours,
                    turns: authCfg.sandbox_max_ai_turns,
                  })}
                </p>
              </div>
            )}

            {authCfg.demo_quick_login && (
              <div className="mt-5 border-t border-[var(--vera-border-hairline)] pt-4">
                <div className="mb-2 text-[13px] font-medium text-[#4A5A60]">
                  {t('login.demoRoles')}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('admin@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-9 cursor-pointer rounded-lg border border-[var(--vera-border-control)] bg-white text-[13px] font-medium text-[#101B1E] transition-colors duration-150 ease-out hover:bg-[#EEF1F4]/70"
                  >
                    {t('layout.roleOwner')}
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('operator@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-9 cursor-pointer rounded-lg border border-[var(--vera-border-control)] bg-white text-[13px] font-medium text-[#101B1E] transition-colors duration-150 ease-out hover:bg-[#EEF1F4]/70"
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
                  className="text-[13px] font-medium text-[#0D6E6E] underline-offset-4 transition-colors duration-150 ease-out hover:text-[#095757] hover:underline"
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
