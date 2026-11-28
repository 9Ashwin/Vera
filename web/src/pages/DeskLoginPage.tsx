import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ArrowRight, Compass, KeyRound, Lock } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { PublicAuthConfig } from '@/lib/types'

export function DeskLoginPage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { locale, t } = useI18n()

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

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#F8F8FA] px-4">
      <div className="w-full max-w-sm rounded-2xl border border-zinc-200/90 bg-white p-7 shadow-sm">
        <div className="flex items-center gap-3">
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-11 w-11" />
          <div>
            <h1 className="text-base font-semibold tracking-tight text-zinc-900">{t('login.title')}</h1>
            <p className="text-xs text-zinc-500">{t('login.subtitle')}</p>
          </div>
        </div>

        <form onSubmit={(e) => void handleSubmit(e)} className="mt-6 space-y-4">
          <div>
            <label className="mb-1 block text-xs font-medium text-zinc-700">{t('login.email')}</label>
            <input
              type="email"
              required
              autoComplete="email"
              placeholder={t('login.emailPlaceholder')}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-zinc-500 focus:bg-white focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-zinc-700">{t('login.password')}</label>
            <input
              type="password"
              required
              autoComplete="current-password"
              placeholder={t('login.passwordPlaceholder')}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-zinc-500 focus:bg-white focus:outline-none"
            />
          </div>
          {error && (
            <div className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700">
              {error}
            </div>
          )}
          <button
            type="submit"
            disabled={loading}
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl bg-zinc-900 px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-zinc-800 disabled:opacity-50"
          >
            <Lock className="h-4 w-4" />
            {loading ? t('login.submitting') : t('login.submit')}
          </button>
        </form>

        {authCfg.sandbox_enabled && (
          <div className="mt-5 border-t border-zinc-100 pt-4">
            {existingSandboxSlug && (
              <button
                type="button"
                disabled={sandboxLoading}
                onClick={() => void handleResumeSandbox()}
                className="mb-2 inline-flex w-full items-center justify-center gap-1.5 rounded-xl border border-zinc-900/15 bg-zinc-900/[0.04] px-4 py-2 text-xs font-medium text-zinc-900 transition hover:bg-zinc-900/[0.08] disabled:opacity-50"
              >
                <ArrowRight className="h-3.5 w-3.5" />
                {t('login.resumeSandbox', { slug: existingSandboxSlug })}
              </button>
            )}

            {authCfg.sandbox_requires_code && (
              <div className="mb-2.5">
                <label className="mb-1 flex items-center gap-1 text-[11px] font-medium text-zinc-600">
                  <KeyRound className="h-3 w-3" />
                  {t('login.sandboxCodeLabel')}
                </label>
                <input
                  type="text"
                  value={inviteCode}
                  onChange={(e) => setInviteCode(e.target.value)}
                  placeholder={t('login.sandboxCodePlaceholder')}
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-1.5 text-xs focus:border-zinc-500 focus:bg-white focus:outline-none"
                />
              </div>
            )}

            <button
              type="button"
              disabled={sandboxLoading}
              onClick={() => void handleLaunchSandbox()}
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl border border-zinc-200 bg-[#FAFAFA] px-4 py-2 text-xs font-medium text-zinc-900 transition hover:bg-zinc-100 disabled:opacity-50"
            >
              <Compass className="h-3.5 w-3.5" />
              {sandboxLoading ? t('login.launchingSandbox') : t('login.launchSandbox')}
            </button>
            <p className="mt-1.5 text-center text-[11px] text-zinc-400">
              {t('login.sandboxHintQuota', {
                hours: authCfg.sandbox_ttl_hours,
                turns: authCfg.sandbox_max_ai_turns,
              })}
            </p>
          </div>
        )}

        {authCfg.demo_quick_login && (
          <div className="mt-4 border-t border-zinc-100 pt-3">
            <div className="mb-2 text-[11px] font-medium text-zinc-500">{t('login.demoRoles')}</div>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => {
                  setEmail('admin@vera.local')
                  setPassword('vera-admin-123')
                }}
                className="flex-1 rounded-lg border border-zinc-200 py-1.5 text-xs text-zinc-700 hover:bg-zinc-50"
              >
                Owner
              </button>
              <button
                type="button"
                onClick={() => {
                  setEmail('operator@vera.local')
                  setPassword('vera-admin-123')
                }}
                className="flex-1 rounded-lg border border-zinc-200 py-1.5 text-xs text-zinc-700 hover:bg-zinc-50"
              >
                Operator
              </button>
            </div>
          </div>
        )}

        {import.meta.env.VITE_APP_MODE !== 'desk' && (
          <div className="mt-4 text-center">
            <Link to="/chat" className="text-xs font-medium text-zinc-600 underline-offset-2 hover:text-zinc-900 hover:underline">
              {t('login.goVisitor')}
            </Link>
          </div>
        )}
      </div>
    </div>
  )
}
