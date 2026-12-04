import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { ShieldCheck, UserPlus } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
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
    <div className="flex min-h-screen items-center justify-center bg-gradient-to-br from-[#F8FAFC] via-white to-[#EFF6FF]/60 px-5 py-10 text-[#0F172A]">
      <div className="w-full max-w-[400px] rounded-2xl border border-slate-200/80 bg-white p-7 shadow-[0_1px_2px_rgba(15,23,42,0.04),0_12px_28px_-12px_rgba(15,23,42,0.08)] sm:p-8">
        <div className="flex items-center gap-3">
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-9 w-9" />
          <div>
            <h1 className="text-[18px] font-semibold tracking-[-0.02em] text-[#0F172A]">
              {t('invite.title')}
            </h1>
            <p className="mt-0.5 text-[13px] text-[#475569]">{t('invite.subtitle')}</p>
          </div>
        </div>

        {loading ? (
          <div className="mt-6 py-8 text-center text-[13px] text-[#64748B]">
            {t('common.loading')}
          </div>
        ) : loadError || !preview ? (
          <div className="mt-6 space-y-4">
            <div
              role="alert"
              className="rounded-lg border border-rose-200 bg-rose-50 px-3.5 py-3 text-[13px] text-rose-700"
            >
              {loadError || t('invite.invalid')}
            </div>
            <Link
              to="/desk/login"
              className="inline-flex h-9 w-full items-center justify-center rounded-lg border border-[var(--vera-border-control)] bg-white px-4 text-[13px] font-medium text-[#0F172A] transition-colors duration-150 ease-out hover:bg-[#F8FAFC]"
            >
              {t('invite.backToLogin')}
            </Link>
          </div>
        ) : (
          <>
            <div className="mt-5 rounded-xl border border-slate-200/70 bg-[#F8FAFC] p-4 text-[13px]">
              <div className="flex items-center justify-between gap-2">
                <span className="font-semibold text-[#0F172A]">{preview.workspace_name}</span>
                <span className="inline-flex items-center gap-1 text-[13px] font-medium text-[#2563EB]">
                  <ShieldCheck className="h-3.5 w-3.5" />
                  {roleLabel(preview.role)}
                </span>
              </div>
              {preview.note && <p className="mt-1.5 text-[13px] text-[#475569]">{preview.note}</p>}
              <p className="mt-1.5 text-[13px] text-[#64748B] tabular-nums">
                {t('invite.expiresAt', { time: formatTime(preview.expires_at) })}
              </p>
            </div>

            <form onSubmit={(e) => void handleSubmit(e)} className="mt-5 space-y-4">
              <div>
                <label
                  htmlFor="vera-invite-name"
                  className="mb-1.5 block text-[13px] font-medium text-[#0F172A]"
                >
                  {t('invite.nameLabel')}
                </label>
                <input
                  id="vera-invite-name"
                  type="text"
                  required
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder={t('invite.namePlaceholder')}
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
              </div>

              <div>
                <label
                  htmlFor="vera-invite-email"
                  className="mb-1.5 block text-[13px] font-medium text-[#0F172A]"
                >
                  {t('login.email')}
                </label>
                <input
                  id="vera-invite-email"
                  type="email"
                  required
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder={t('login.emailPlaceholder')}
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
              </div>

              <div>
                <label
                  htmlFor="vera-invite-password"
                  className="mb-1.5 block text-[13px] font-medium text-[#0F172A]"
                >
                  {t('login.password')}
                </label>
                <input
                  id="vera-invite-password"
                  type="password"
                  required
                  minLength={8}
                  autoComplete="new-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={t('invite.passwordMinHint')}
                  className="h-10 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-sm text-[#0F172A] placeholder:text-[#64748B] transition-[border-color,box-shadow] duration-150 ease-out focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
              </div>

              {submitError && (
                <div
                  role="alert"
                  className="rounded-lg border border-rose-200 bg-rose-50 px-3.5 py-2.5 text-[13px] text-rose-700"
                >
                  {submitError}
                </div>
              )}

              <button
                type="submit"
                disabled={submitting}
                className="inline-flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#0F172A] px-4 text-sm font-medium text-white shadow-2xs transition-colors duration-150 ease-out hover:bg-[#1E293B] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2563EB]/40 focus-visible:ring-offset-1 disabled:cursor-not-allowed disabled:opacity-50"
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
