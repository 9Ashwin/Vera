import { useEffect, useState } from 'react'
import { Check, ChevronDown, LogOut, MapPin, Sparkles, User, UserCheck, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { storefrontApi } from '@/lib/storefrontApi'
import type { StorefrontAuthResponse, StorefrontCustomer } from '@/lib/storefrontTypes'
import type { DemoBuyer } from '@/lib/types'
import { cn } from '@/components/ui'

interface StorefrontAuthModalProps {
  open: boolean
  workspaceSlug: string
  buyers: DemoBuyer[]
  currentCustomer?: StorefrontCustomer
  visitorToken?: string
  onClose: () => void
  onAuthenticated: (
    res: StorefrontAuthResponse,
    generatedCreds?: { handle: string; password: string },
  ) => Promise<void>
  onAddressUpdated?: (customer: StorefrontCustomer) => void
  onLogout?: () => Promise<void>
  onSwitchDemoBuyer: (externalId: string, displayName: string) => Promise<void>
}

export function StorefrontAuthModal({
  open,
  workspaceSlug,
  buyers,
  currentCustomer,
  visitorToken,
  onClose,
  onAuthenticated,
  onAddressUpdated,
  onLogout,
  onSwitchDemoBuyer,
}: StorefrontAuthModalProps) {
  const { t } = useI18n()
  const [mode, setMode] = useState<'login' | 'register'>('login')
  const [switchingAccount, setSwitchingAccount] = useState(false)
  const [profileAddress, setProfileAddress] = useState('')
  const [savingAddress, setSavingAddress] = useState(false)
  const [addressSaved, setAddressSaved] = useState(false)
  const [handle, setHandle] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [defaultAddress, setDefaultAddress] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [showDemoBuyers, setShowDemoBuyers] = useState(false)

  useEffect(() => {
    if (!open) return
    setSwitchingAccount(false)
    setError(null)
    setAddressSaved(false)
    setProfileAddress(currentCustomer?.default_address ?? '')
    // Only reset modal UI state when opened or switching active customer ID, not on in-place address save.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, currentCustomer?.customer_id])

  if (!open) return null

  const showProfileView = Boolean(currentCustomer && visitorToken && !switchingAccount)

  const handleSaveAddress = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!visitorToken || savingAddress) return
    const nextAddr = profileAddress.trim()
    if (!nextAddr) return
    setError(null)
    setAddressSaved(false)
    setSavingAddress(true)
    try {
      const updated = await storefrontApi.updateAddress(visitorToken, nextAddr)
      onAddressUpdated?.(updated)
      setProfileAddress(updated.default_address ?? nextAddr)
      setAddressSaved(true)
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('storefront.addressSaveFailed'))
    } finally {
      setSavingAddress(false)
    }
  }

  const submitForm = async (e: React.FormEvent) => {
    e.preventDefault()
    if (submitting) return
    setError(null)
    setSubmitting(true)
    try {
      const res =
        mode === 'login'
          ? await storefrontApi.login({
              handle: handle.trim(),
              password,
              workspace: workspaceSlug,
            })
          : await storefrontApi.register({
              handle: handle.trim(),
              display_name: displayName.trim() || handle.trim(),
              password,
              default_address: defaultAddress.trim() || t('storefront.defaultSampleAddress'),
              workspace: workspaceSlug,
            })
      await onAuthenticated(res)
      onClose()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('storefront.authFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  const handleQuickFriendAccount = async () => {
    if (submitting) return
    setError(null)
    setSubmitting(true)
    const rand = Math.random().toString(36).slice(2, 6)
    const genHandle = `friend_${rand}`
    const genPass = '123456'
    try {
      const res = await storefrontApi.register({
        handle: genHandle,
        display_name: t('storefront.quickFriendDisplayName', { suffix: rand.toUpperCase() }),
        password: genPass,
        default_address: t('storefront.defaultSampleAddress'),
        workspace: workspaceSlug,
      })
      await onAuthenticated(res, { handle: genHandle, password: genPass })
      onClose()
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('storefront.authFailed'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div
      className="vera-backdrop fixed inset-0 z-50 flex items-end justify-center p-0 sm:items-center sm:p-4"
      onClick={onClose}
    >
      <div
        className="w-full max-w-md rounded-t-2xl border border-[var(--border)] bg-[var(--card)] p-6 shadow-[0_24px_60px_-16px_rgba(15,23,42,0.22)] sm:rounded-2xl dark:shadow-[0_24px_60px_-16px_rgba(0,0,0,0.55)]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3">
          <div>
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              {showProfileView
                ? t('storefront.profileTitle')
                : mode === 'login'
                  ? t('storefront.authLoginTitle')
                  : t('storefront.authRegisterTitle')}
            </h2>
            <p className="mt-1 text-[13.5px] text-[var(--muted-foreground)]">
              {showProfileView ? t('storefront.profileSubtitle') : t('storefront.authSubtitle')}
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        {showProfileView && currentCustomer ? (
          <div className="mt-5 space-y-4">
            <div className="flex items-center gap-3 rounded-xl border border-[var(--border)] bg-[var(--background)] px-3.5 py-3">
              <span className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-[var(--primary)]/12 text-[var(--primary)]">
                <User className="h-4 w-4" />
              </span>
              <div className="min-w-0">
                <div className="truncate text-[14px] font-semibold text-[var(--foreground)]">
                  {currentCustomer.display_name}
                </div>
                <div className="truncate text-[12.5px] font-mono text-[var(--muted-foreground)]">
                  @{currentCustomer.handle}
                </div>
              </div>
            </div>

            <form onSubmit={(e) => void handleSaveAddress(e)} className="space-y-3">
              <div>
                <label className="flex items-center gap-1.5 text-[13px] font-medium text-[var(--foreground)]">
                  <MapPin className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  <span>{t('storefront.fieldDefaultAddress')}</span>
                </label>
                <input
                  type="text"
                  required
                  value={profileAddress}
                  onChange={(e) => {
                    setProfileAddress(e.target.value)
                    setAddressSaved(false)
                  }}
                  placeholder={t('storefront.fieldAddressPlaceholder')}
                  className="mt-1.5 h-9.5 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13.5px] text-[var(--foreground)] transition-colors focus:border-[var(--ring)] focus:outline-none"
                />
              </div>

              {error && (
                <p className="rounded-lg bg-[var(--error-surface)] px-3 py-2 text-[13px] text-[var(--error-foreground)]">
                  {error}
                </p>
              )}

              {addressSaved && (
                <p className="inline-flex items-center gap-1.5 text-[13px] font-medium text-[var(--success)]">
                  <Check className="h-3.5 w-3.5" />
                  <span>{t('storefront.addressSavedToast')}</span>
                </p>
              )}

              <button
                type="submit"
                disabled={savingAddress || !profileAddress.trim()}
                className="inline-flex h-10 w-full cursor-pointer items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter,opacity] hover:brightness-105 disabled:opacity-50"
              >
                {savingAddress ? t('storefront.savingAddressBtn') : t('storefront.saveAddressBtn')}
              </button>
            </form>

            <div className="flex items-center justify-between gap-2 border-t border-[var(--border)] pt-3.5">
              <button
                type="button"
                onClick={() => {
                  setSwitchingAccount(true)
                  setError(null)
                }}
                className="inline-flex h-8.5 cursor-pointer items-center rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                {t('storefront.switchAccountBtn')}
              </button>
              {onLogout && (
                <button
                  type="button"
                  onClick={async () => {
                    await onLogout()
                    onClose()
                  }}
                  className="inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-lg px-3 text-[13px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                >
                  <LogOut className="h-3.5 w-3.5" />
                  <span>{t('storefront.logoutBtn')}</span>
                </button>
              )}
            </div>
          </div>
        ) : (
          <>
            {currentCustomer && (
              <button
                type="button"
                onClick={() => {
                  setSwitchingAccount(false)
                  setError(null)
                }}
                className="mt-3 inline-flex cursor-pointer items-center text-[12.5px] font-medium text-[var(--primary)] hover:opacity-80"
              >
                ← {t('storefront.backToProfileBtn')}
              </button>
            )}

            {/* Mode Segmented Toggle */}
            <div
              role="tablist"
              className="mt-4 grid grid-cols-2 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5"
            >
              <button
                type="button"
                role="tab"
                aria-selected={mode === 'login'}
                onClick={() => {
                  setMode('login')
                  setError(null)
                }}
                className={cn(
                  'h-8 cursor-pointer rounded-md text-[13px] font-medium transition-colors',
                  mode === 'login'
                    ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {t('storefront.authTabLogin')}
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={mode === 'register'}
                onClick={() => {
                  setMode('register')
                  setError(null)
                }}
                className={cn(
                  'h-8 cursor-pointer rounded-md text-[13px] font-medium transition-colors',
                  mode === 'register'
                    ? 'bg-[var(--card)] text-[var(--foreground)] shadow-2xs'
                    : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
                )}
              >
                {t('storefront.authTabRegister')}
              </button>
            </div>

            <form onSubmit={(e) => void submitForm(e)} className="mt-4 space-y-3.5">
              <div>
                <label className="block text-[13px] font-medium text-[var(--foreground)]">
                  {t('storefront.fieldHandle')}
                </label>
                <input
                  type="text"
                  required
                  autoFocus
                  value={handle}
                  onChange={(e) => setHandle(e.target.value)}
                  placeholder={t('storefront.fieldHandlePlaceholder')}
                  className="mt-1.5 h-9.5 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] transition-colors focus:border-[var(--ring)] focus:outline-none"
                />
              </div>

              {mode === 'register' && (
                <div>
                  <label className="block text-[13px] font-medium text-[var(--foreground)]">
                    {t('storefront.fieldDisplayName')}
                  </label>
                  <input
                    type="text"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    placeholder={t('storefront.fieldDisplayNamePlaceholder')}
                    className="mt-1.5 h-9.5 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] transition-colors focus:border-[var(--ring)] focus:outline-none"
                  />
                </div>
              )}

              <div>
                <label className="block text-[13px] font-medium text-[var(--foreground)]">
                  {t('storefront.fieldPassword')}
                </label>
                <input
                  type="password"
                  required
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder={t('storefront.fieldPasswordPlaceholder')}
                  className="mt-1.5 h-9.5 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] transition-colors focus:border-[var(--ring)] focus:outline-none"
                />
              </div>

              {mode === 'register' && (
                <div>
                  <label className="block text-[13px] font-medium text-[var(--foreground)]">
                    {t('storefront.fieldDefaultAddress')}
                  </label>
                  <input
                    type="text"
                    value={defaultAddress}
                    onChange={(e) => setDefaultAddress(e.target.value)}
                    placeholder={t('storefront.fieldAddressPlaceholder')}
                    className="mt-1.5 h-9.5 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13.5px] text-[var(--foreground)] transition-colors focus:border-[var(--ring)] focus:outline-none"
                  />
                </div>
              )}

              {error && (
                <p className="rounded-lg bg-[var(--error-surface)] px-3 py-2 text-[13px] text-[var(--error-foreground)]">
                  {error}
                </p>
              )}

              <button
                type="submit"
                disabled={submitting}
                className="inline-flex h-10 w-full cursor-pointer items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-[13.5px] font-medium text-[var(--primary-foreground)] transition-[filter,opacity] hover:brightness-105 disabled:opacity-50"
              >
                {submitting
                  ? t('storefront.authSubmitting')
                  : mode === 'login'
                    ? t('storefront.authSubmitLogin')
                    : t('storefront.authSubmitRegister')}
              </button>
            </form>

            <div className="mt-4 space-y-2.5 border-t border-[var(--border)] pt-4">
              <button
                type="button"
                disabled={submitting}
                onClick={() => void handleQuickFriendAccount()}
                className="inline-flex h-9 w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg border border-[var(--input)] bg-[var(--card)] px-3 text-[13px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
              >
                <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
                {t('storefront.quickFriendBtn')}
              </button>

              {buyers.length > 0 && (
                <div>
                  <button
                    type="button"
                    onClick={() => setShowDemoBuyers((v) => !v)}
                    className="inline-flex w-full cursor-pointer items-center justify-between py-1 text-[12.5px] text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)]"
                  >
                    <span className="inline-flex items-center gap-1.5">
                      <UserCheck className="h-3.5 w-3.5" />
                      {t('storefront.demoPresetToggle')}
                    </span>
                    <ChevronDown className={cn('h-3.5 w-3.5 transition-transform', showDemoBuyers && 'rotate-180')} />
                  </button>
                  {showDemoBuyers && (
                    <div className="mt-2 divide-y divide-[var(--border)] rounded-lg border border-[var(--border)] bg-[var(--card)]">
                      {buyers.map((b) => (
                        <button
                          key={b.external_id}
                          type="button"
                          onClick={async () => {
                            await onSwitchDemoBuyer(b.external_id, b.display_name)
                            onClose()
                          }}
                          className="flex w-full cursor-pointer items-center justify-between gap-2 px-3 py-2 text-left text-[12.5px] transition-colors hover:bg-[var(--accent)]"
                        >
                          <span className="font-medium text-[var(--foreground)]">{b.display_name}</span>
                          <span className="truncate text-[var(--muted-foreground)]">{b.description}</span>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  )
}
