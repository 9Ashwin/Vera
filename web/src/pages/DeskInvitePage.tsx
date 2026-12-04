import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Moon, ShieldCheck, Sun, UserPlus } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useTheme } from '@/lib/theme'
import type { InvitationPreview } from '@/lib/types'
import { formatTime } from '@vera/ui'

export function DeskInvitePage() {
  const navigate = useNavigate()
  const [searchParams] = useSearchParams()
  const { t } = useI18n()
  const { theme, toggleTheme } = useTheme()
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
    <div className="flex min-h-screen flex-col bg-[var(--background)] text-[var(--foreground)]">
      <header className="flex h-[52px] shrink-0 items-center justify-end px-5 sm:px-8">
        <button
          type="button"
          onClick={toggleTheme}
          aria-label={t('common.toggleTheme')}
          title={theme === 'dark' ? t('common.themeLight') : t('common.themeDark')}
          className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
        >
          {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </button>
      </header>

      <main className="flex flex-1 items-center justify-center px-5 pb-14 pt-4">
        <div className="w-full max-w-[400px]">
          <div className="mb-6 flex flex-col items-center text-center">
            <img src="/icons/vera-icon.png" alt="Vera" className="h-14 w-14 object-contain" />
            <h1 className="mt-4 text-[20px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {t('invite.title')}
            </h1>
            <p className="mt-1 text-[13px] text-[var(--muted-foreground)]">{t('invite.subtitle')}</p>
          </div>

          <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-6 shadow-[0_1px_2px_rgb(0_0_0/4%),0_16px_40px_-20px_rgb(0_0_0/12%)] dark:shadow-none sm:p-7">
            {loading ? (
              <div className="py-8 text-center text-[13px] text-[var(--muted-foreground)]">
                {t('common.loading')}
              </div>
            ) : loadError || !preview ? (
              <div className="space-y-4">
                <div
                  role="alert"
                  className="rounded-lg border border-[var(--error)]/25 bg-[var(--error-surface)] px-3.5 py-3 text-[13px] text-[var(--error-foreground)]"
                >
                  {loadError || t('invite.invalid')}
                </div>
                <Link
                  to="/desk/login"
                  className="inline-flex h-9 w-full items-center justify-center rounded-lg border border-[var(--input)] bg-[var(--card)] px-4 text-[13px] font-medium text-[var(--foreground)] transition-colors duration-150 hover:bg-[var(--accent)]"
                >
                  {t('invite.backToLogin')}
                </Link>
              </div>
            ) : (
              <>
                <div className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3.5 text-[13px]">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-semibold text-[var(--foreground)]">
                      {preview.workspace_name}
                    </span>
                    <span className="inline-flex items-center gap-1 text-[12.5px] font-medium text-[var(--primary)]">
                      <ShieldCheck className="h-3.5 w-3.5" />
                      {roleLabel(preview.role)}
                    </span>
                  </div>
                  {preview.note && (
                    <p className="mt-1.5 text-[12.5px] text-[var(--muted-foreground)]">
                      {preview.note}
                    </p>
                  )}
                  <p className="mt-1.5 text-[12px] text-[var(--muted-foreground)] tabular-nums">
                    {t('invite.expiresAt', { time: formatTime(preview.expires_at) })}
                  </p>
                </div>

                <form onSubmit={(e) => void handleSubmit(e)} className="mt-5 space-y-4">
                  <div>
                    <label
                      htmlFor="vera-invite-name"
                      className="mb-1.5 block text-[12.5px] font-medium text-[var(--foreground)]"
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
                      className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                    />
                  </div>

                  <div>
                    <label
                      htmlFor="vera-invite-email"
                      className="mb-1.5 block text-[12.5px] font-medium text-[var(--foreground)]"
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
                      className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                    />
                  </div>

                  <div>
                    <label
                      htmlFor="vera-invite-password"
                      className="mb-1.5 block text-[12.5px] font-medium text-[var(--foreground)]"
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
                      className="h-9 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                    />
                  </div>

                  {submitError && (
                    <div
                      role="alert"
                      className="rounded-lg border border-[var(--error)]/25 bg-[var(--error-surface)] px-3.5 py-2.5 text-[12.5px] text-[var(--error-foreground)]"
                    >
                      {submitError}
                    </div>
                  )}

                  <button
                    type="submit"
                    disabled={submitting}
                    className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-2 rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] shadow-xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] duration-150 hover:brightness-105 active:scale-[0.98] disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    <UserPlus className="h-4 w-4" />
                    {submitting ? t('invite.joining') : t('invite.joinSubmit')}
                  </button>
                </form>
              </>
            )}
          </div>
        </div>
      </main>
    </div>
  )
}
