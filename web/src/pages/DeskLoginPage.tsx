import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Compass, Lock } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'

export function DeskLoginPage() {
  const navigate = useNavigate()
  const { locale, t } = useI18n()
  const [email, setEmail] = useState('admin@vera.local')
  const [password, setPassword] = useState('vera-admin-123')
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(false)
  const [sandboxLoading, setSandboxLoading] = useState(false)

  const handleLaunchSandbox = async () => {
    setError(null)
    setSandboxLoading(true)
    try {
      const res = await deskApi.createSandbox(locale === 'en' ? 'en' : 'zh')
      localStorage.setItem('vera_token', res.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(res.operator))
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
      const res = await deskApi.login(email, password)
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
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-indigo-500 focus:bg-white focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-zinc-700">{t('login.password')}</label>
            <input
              type="password"
              required
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-indigo-500 focus:bg-white focus:outline-none"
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

        <div className="mt-5 border-t border-slate-100 pt-4">
          <button
            type="button"
            disabled={sandboxLoading}
            onClick={() => void handleLaunchSandbox()}
            className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl border border-zinc-200 bg-[#FAFAFA] px-4 py-2 text-xs font-medium text-zinc-900 transition hover:bg-zinc-100 disabled:opacity-50"
          >
            <Compass className="h-3.5 w-3.5" />
            {sandboxLoading ? t('login.launchingSandbox') : t('login.launchSandbox')}
          </button>
          <p className="mt-1.5 text-center text-[11px] text-zinc-400">{t('login.sandboxHint')}</p>

          <div className="mt-4 mb-2 text-[11px] font-medium text-slate-500">{t('login.demoRoles')}</div>
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => {
                setEmail('admin@vera.local')
                setPassword('vera-admin-123')
              }}
              className="flex-1 rounded-md border border-slate-200 py-1.5 text-xs text-slate-700 hover:bg-slate-50"
            >
              Admin
            </button>
            <button
              type="button"
              onClick={() => {
                setEmail('operator@vera.local')
                setPassword('vera-admin-123')
              }}
              className="flex-1 rounded-md border border-slate-200 py-1.5 text-xs text-slate-700 hover:bg-slate-50"
            >
              Operator
            </button>
          </div>
          {import.meta.env.VITE_APP_MODE !== 'desk' && (
            <div className="mt-3 text-center">
              <Link to="/chat" className="text-xs font-medium text-indigo-600 hover:underline">
                {t('login.goVisitor')}
              </Link>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
