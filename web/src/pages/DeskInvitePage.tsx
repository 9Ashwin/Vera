import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ShieldCheck, UserPlus } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import type { InvitationPreview } from '@/lib/types'
import { formatTime } from '@vera/ui'

export function DeskInvitePage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { t } = useI18n()
  const inviteToken = searchParams.get('token') ?? ''

  const [preview, setPreview] = useState<InvitationPreview | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)

  const [name, setName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)

  useEffect(() => {
    if (!inviteToken) {
      setLoadError(t('invite.missingToken'))
      setLoading(false)
      return
    }
    deskApi
      .previewInvitation(inviteToken)
      .then((p) => {
        setPreview(p)
        setLoadError(null)
      })
      .catch((err: unknown) => {
        setLoadError(err instanceof Error ? err.message : t('invite.invalid'))
      })
      .finally(() => setLoading(false))
  }, [inviteToken, t])

  const roleLabel = (role: string) => {
    switch (role) {
      case 'owner':
        return t('layout.roleOwner')
      case 'admin':
        return t('layout.roleAdmin')
      case 'operator':
        return t('layout.roleOperator')
      default:
        return t('layout.roleViewer')
    }
  }

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setSubmitError(null)
    if (password.trim().length < 8) {
      setSubmitError(t('invite.passwordMinHint'))
      return
    }
    setSubmitting(true)
    try {
      const res = await deskApi.acceptInvitation(inviteToken, {
        email: email.trim(),
        name: name.trim(),
        password,
      })
      localStorage.setItem('vera_token', res.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(res.operator))
      navigate('/desk', { replace: true })
    } catch (err: unknown) {
      setSubmitError(err instanceof Error ? err.message : t('invite.acceptFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-[#F8F8FA] px-4">
      <div className="w-full max-w-sm rounded-2xl border border-zinc-200/90 bg-white p-7 shadow-sm">
        <div className="flex items-center gap-3">
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-10 w-10" />
          <div>
            <h1 className="text-base font-semibold tracking-tight text-zinc-900">{t('invite.title')}</h1>
            <p className="text-xs text-zinc-500">{t('invite.subtitle')}</p>
          </div>
        </div>

        {loading ? (
          <div className="mt-6 py-8 text-center text-xs text-zinc-400">{t('common.loading')}</div>
        ) : loadError || !preview ? (
          <div className="mt-6 space-y-4">
            <div className="rounded-xl border border-rose-200 bg-rose-50 px-3.5 py-3 text-xs text-rose-700">
              {loadError || t('invite.invalid')}
            </div>
            <Link
              to="/desk/login"
              className="inline-flex w-full items-center justify-center rounded-xl border border-zinc-200 px-4 py-2 text-xs font-medium text-zinc-800 hover:bg-zinc-50"
            >
              {t('invite.backToLogin')}
            </Link>
          </div>
        ) : (
          <>
            <div className="mt-5 rounded-xl border border-zinc-200/80 bg-[#FAFAFA] p-3.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-zinc-900">{preview.workspace_name}</span>
                <span className="inline-flex items-center gap-1 rounded-full bg-zinc-900 px-2 py-0.5 text-[10px] font-medium text-white">
                  <ShieldCheck className="h-3 w-3" />
                  {roleLabel(preview.role)}
                </span>
              </div>
              {preview.note && <p className="mt-1.5 text-[11px] text-zinc-500">{preview.note}</p>}
              <p className="mt-1.5 text-[11px] text-zinc-400">
                {t('invite.expiresAt', { time: formatTime(preview.expires_at) })}
              </p>
            </div>

            <form onSubmit={(e) => void handleSubmit(e)} className="mt-5 space-y-3.5">
              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-700">{t('invite.nameLabel')}</label>
                <input
                  type="text"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder={t('invite.namePlaceholder')}
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-zinc-500 focus:bg-white focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-700">{t('login.email')}</label>
                <input
                  type="email"
                  required
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder={t('login.emailPlaceholder')}
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-zinc-500 focus:bg-white focus:outline-none"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-700">{t('login.password')}</label>
                <input
                  type="password"
                  required
                  minLength={8}
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={t('invite.passwordMinHint')}
                  className="w-full rounded-xl border border-zinc-200 bg-zinc-50/50 px-3 py-2 text-sm focus:border-zinc-500 focus:bg-white focus:outline-none"
                />
              </div>
              {submitError && (
                <div className="rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700">
                  {submitError}
                </div>
              )}
              <button
                type="submit"
                disabled={submitting}
                className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl bg-zinc-900 px-4 py-2.5 text-sm font-medium text-white transition-colors hover:bg-zinc-800 disabled:opacity-50"
              >
                <UserPlus className="h-4 w-4" />
                {submitting ? t('invite.joining') : t('invite.joinSubmit')}
              </button>
            </form>
          </>
        )}
      </div>
    </div>
  )
}
