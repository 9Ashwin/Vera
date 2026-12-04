import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowRight, Compass, KeyRound, Lock, Moon, Sun } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useTheme } from '@/lib/theme'
import type { PublicAuthConfig } from '@/lib/types'
import { cn } from '@/components/ui'

export function DeskLoginPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { locale, setLocale, t } = useI18n()
  const { theme, toggleTheme } = useTheme()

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
    if (searchParams.get('embed') === '1') {
      sessionStorage.setItem('vera_desk_embed', '1')
    }
    const ssoTicket = searchParams.get('ticket')?.trim()
    if (ssoTicket) {
      deskApi
        .exchangeSSOTicket(ssoTicket)
        .then((res) => {
          localStorage.setItem('vera_token', res.access_token)
          localStorage.setItem('vera_operator', JSON.stringify(res.operator))
          navigate('/desk', { replace: true })
        })
        .catch((err: unknown) => {
          setError(err instanceof Error ? err.message : t('layout.ssoFailed'))
        })
    }
    deskApi
      .getAuthConfig()
      .then((cfg) => setAuthCfg(cfg))
      .catch(() => {})
  }, [navigate, searchParams, t])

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

  return (
    <div className="relative flex min-h-screen flex-col bg-[var(--background)] text-[var(--foreground)]">
      {/* Top-right quiet floating utility controls (Theme + Language) */}
      <header className="flex h-[52px] shrink-0 items-center justify-end gap-2 px-5 sm:px-8">
        <button
          type="button"
          onClick={toggleTheme}
          aria-label={t('common.toggleTheme')}
          title={theme === 'dark' ? t('common.themeLight') : t('common.themeDark')}
          className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-transparent text-[var(--muted-foreground)] transition-colors duration-150 hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40"
        >
          {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </button>

        <div
          role="radiogroup"
          aria-label={t('login.langAria')}
          className="inline-flex items-center rounded-lg border border-[var(--border)] bg-[var(--card)] p-0.5"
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
                  'cursor-pointer rounded-md px-2.5 py-1 text-[12px] font-medium transition-[background-color,color] duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40',
                  active
                    ? 'bg-[var(--accent)] text-[var(--foreground)]'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {opt.label}
              </button>
            )
          })}
        </div>
      </header>

      {/* Centered Open-Canvas Auth Stage */}
      <main className="flex flex-1 flex-col items-center justify-center px-5 pb-14 pt-4">
        <div className="w-full max-w-[400px]">
          {/* Brand Icon + Display Title */}
          <div className="mb-7 flex flex-col items-center text-center">
            <img
              src="/icons/vera-icon.png"
              alt="Vera"
              className="h-16 w-16 object-contain drop-shadow-[0_10px_24px_rgba(67,85,232,0.16)]"
            />
            <h1 className="mt-4 text-[22px] font-semibold tracking-[-0.025em] text-[var(--foreground)]">
              {t('login.title')}
            </h1>
            <p className="mt-1.5 max-w-[34ch] text-[13.5px] leading-relaxed text-[var(--muted-foreground)]">
              {t('login.brandSupporting')}
            </p>
          </div>

          {/* Elevated Auth Surface */}
          <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-6 shadow-[0_1px_2px_rgb(0_0_0/4%),0_16px_40px_-20px_rgb(0_0_0/12%)] dark:shadow-none sm:p-7">
            <form onSubmit={(e) => void handleSubmit(e)} className="space-y-4">
              <div>
                <label
                  htmlFor="vera-login-email"
                  className="mb-1.5 block text-[12.5px] font-medium text-[var(--foreground)]"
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
                  className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] transition-[border-color,box-shadow] duration-150 focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
              </div>

              <div>
                <label
                  htmlFor="vera-login-password"
                  className="mb-1.5 block text-[12.5px] font-medium text-[var(--foreground)]"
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
                  className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] transition-[border-color,box-shadow] duration-150 focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
              </div>

              {error && (
                <div
                  role="alert"
                  className="rounded-lg border border-[var(--error)]/25 bg-[var(--error-surface)] px-3 py-2 text-[12.5px] text-[var(--error-foreground)]"
                >
                  {error}
                </div>
              )}

              <button
                type="submit"
                disabled={loading}
                className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-2 rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] shadow-xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] duration-150 hover:brightness-105 active:scale-[0.98] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40 disabled:cursor-not-allowed disabled:opacity-50"
              >
                <Lock className="h-3.5 w-3.5" />
                {loading ? t('login.submitting') : t('login.submit')}
              </button>
            </form>

            {authCfg.sandbox_enabled && (
              <div className="mt-5 border-t border-[var(--border)] pt-5">
                {existingSandboxSlug && (
                  <button
                    type="button"
                    disabled={sandboxLoading}
                    onClick={() => void handleResumeSandbox()}
                    className="mb-2.5 inline-flex h-8.5 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-3 text-[13px] font-medium text-[var(--primary)] transition-colors duration-150 hover:bg-[var(--primary)]/15 disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <ArrowRight className="h-3.5 w-3.5" />
                    {t('login.resumeSandbox', { slug: existingSandboxSlug })}
                  </button>
                )}

                {authCfg.sandbox_requires_code && (
                  <div className="mb-3">
                    <label
                      htmlFor="vera-sandbox-code"
                      className="mb-1.5 flex items-center gap-1.5 text-[12.5px] font-medium text-[var(--muted-foreground)]"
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
                      className="h-8.5 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                    />
                  </div>
                )}

                <button
                  type="button"
                  disabled={sandboxLoading}
                  onClick={() => void handleLaunchSandbox()}
                  className="inline-flex h-8.5 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--secondary)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors duration-150 hover:bg-[var(--accent)] active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <Compass className="h-3.5 w-3.5 text-[var(--primary)]" />
                  {sandboxLoading ? t('login.launchingSandbox') : t('login.launchSandbox')}
                </button>
                <p className="mt-2 text-center text-[12px] text-[var(--muted-foreground)] tabular-nums">
                  {t('login.sandboxHintQuota', {
                    hours: authCfg.sandbox_ttl_hours,
                    turns: authCfg.sandbox_max_ai_turns,
                  })}
                </p>
              </div>
            )}

            {authCfg.demo_quick_login && (
              <div className="mt-5 border-t border-[var(--border)] pt-4">
                <div className="mb-2 text-[12px] font-medium text-[var(--muted-foreground)]">
                  {t('login.demoRoles')}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('admin@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-8 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] text-[12.5px] font-medium text-[var(--foreground)] transition-colors duration-150 hover:bg-[var(--accent)]"
                  >
                    {t('layout.roleOwner')}
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setEmail('operator@vera.local')
                      setPassword('vera-admin-123')
                    }}
                    className="h-8 cursor-pointer rounded-lg border border-[var(--input)] bg-[var(--card)] text-[12.5px] font-medium text-[var(--foreground)] transition-colors duration-150 hover:bg-[var(--accent)]"
                  >
                    {t('layout.roleOperator')}
                  </button>
                </div>
              </div>
            )}
          </div>

          {import.meta.env.VITE_APP_MODE !== 'desk' && (
            <div className="mt-5 text-center">
              <Link
                to="/chat"
                className="text-[12.5px] font-medium text-[var(--muted-foreground)] underline-offset-4 transition-colors duration-150 hover:text-[var(--foreground)] hover:underline"
              >
                {t('login.goVisitor')}
              </Link>
            </div>
          )}
        </div>
      </main>
    </div>
  )
}
