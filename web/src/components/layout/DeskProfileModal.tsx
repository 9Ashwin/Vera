import type { RefObject } from 'react'
import { Camera, ExternalLink, LogOut, MessageCircle, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import { getVisitorEmbedUrl, getVisitorPortalUrl } from '@/lib/portal'
import type { OperatorProfile, Principal } from '@/lib/types'
import { PRESET_AVATARS, PopoverPanel, UserAvatar } from '@vera/ui'
import { cn } from '@/components/ui'

interface DeskProfileModalProps {
  profileOpen: boolean
  onCloseProfile: () => void
  popoverOffsetClass: string
  profile: OperatorProfile | null
  operator: Principal | null
  profileAvatar: string
  profileName: string
  profileStatus: 'online' | 'busy' | 'away'
  profileWecomUserId: string
  profileFeishuOpenId: string
  savingProfile: boolean
  avatarInputRef: RefObject<HTMLInputElement | null>
  onChangeName: (v: string) => void
  onChangeStatus: (v: 'online' | 'busy' | 'away') => void
  onChangeAvatar: (v: string) => void
  onChangeWecom: (v: string) => void
  onChangeFeishu: (v: string) => void
  onUploadAvatar: (e: React.ChangeEvent<HTMLInputElement>) => void
  onSaveProfile: (e: React.FormEvent) => void
  onLogout: () => void
  visitorPreviewOpen: boolean
  onCloseVisitorPreview: () => void
  workspaceSlug?: string
  currentWsLabel: string
}

export function DeskProfileModal({
  profileOpen,
  onCloseProfile,
  popoverOffsetClass,
  profile,
  operator,
  profileAvatar,
  profileName,
  profileStatus,
  profileWecomUserId,
  profileFeishuOpenId,
  savingProfile,
  avatarInputRef,
  onChangeName,
  onChangeStatus,
  onChangeAvatar,
  onChangeWecom,
  onChangeFeishu,
  onUploadAvatar,
  onSaveProfile,
  onLogout,
  visitorPreviewOpen,
  onCloseVisitorPreview,
  workspaceSlug,
  currentWsLabel,
}: DeskProfileModalProps) {
  const { locale, t } = useI18n()

  return (
    <>
      <PopoverPanel
        open={profileOpen}
        onClose={onCloseProfile}
        className={cn('absolute bottom-4 w-80 p-4 text-[var(--foreground)]', popoverOffsetClass)}
      >
        <div className="flex items-center justify-between border-b border-[var(--border)] pb-3">
          <div className="flex items-center gap-2.5">
            <UserAvatar src={profileAvatar} name={profileName} status={profileStatus} size="lg" />
            <div className="min-w-0">
              <div className="truncate text-[13px] font-semibold text-[var(--foreground)]">
                {profile?.name ?? operator?.name}
              </div>
              <div className="truncate text-[12px] text-[var(--muted-foreground)]">{operator?.email}</div>
            </div>
          </div>
          <button
            type="button"
            onClick={onCloseProfile}
            className="cursor-pointer rounded-md p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>

        <form onSubmit={onSaveProfile} className="mt-3 space-y-3">
          <div>
            <label className="mb-1 block text-[12.5px] font-medium text-[var(--muted-foreground)]">
              {t('layout.profileNickname')}
            </label>
            <input
              value={profileName}
              onChange={(e) => onChangeName(e.target.value)}
              className="h-8.5 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
            />
          </div>

          <div>
            <label className="mb-1 block text-[12.5px] font-medium text-[var(--muted-foreground)]">
              {t('layout.profileStatus')}
            </label>
            <div className="grid grid-cols-3 gap-1.5">
              {[
                { id: 'online' as const, label: t('layout.statusOnline'), dot: 'bg-[var(--success)]' },
                { id: 'busy' as const, label: t('layout.statusBusy'), dot: 'bg-[var(--warning)]' },
                { id: 'away' as const, label: t('layout.statusAway'), dot: 'bg-[var(--muted-foreground)]' },
              ].map((st) => (
                <button
                  key={st.id}
                  type="button"
                  onClick={() => onChangeStatus(st.id)}
                  className={cn(
                    'inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-lg border py-1.5 text-[12.5px] font-medium transition-colors',
                    profileStatus === st.id
                      ? 'border-[var(--primary)]/30 bg-[var(--primary)]/10 text-[var(--primary)]'
                      : 'border-[var(--border)] bg-[var(--card)] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                  )}
                >
                  <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                  {st.label}
                </button>
              ))}
            </div>
          </div>

          <div>
            <div className="mb-1.5 flex items-center justify-between">
              <span className="text-[12.5px] font-medium text-[var(--muted-foreground)]">{t('layout.profileAvatar')}</span>
              <input
                ref={avatarInputRef}
                type="file"
                accept="image/png,image/jpeg,image/webp"
                onChange={onUploadAvatar}
                className="hidden"
              />
              <button
                type="button"
                onClick={() => avatarInputRef.current?.click()}
                className="inline-flex cursor-pointer items-center gap-1 text-[12.5px] font-medium text-[var(--primary)] hover:underline"
              >
                <Camera className="h-3.5 w-3.5" />
                {t('layout.uploadAvatar')}
              </button>
            </div>
            <div className="flex flex-wrap gap-2">
              {PRESET_AVATARS.filter((p) => p.kind === 'agent').map((p) => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => onChangeAvatar(p.id)}
                  className={cn(
                    'cursor-pointer rounded-full p-0.5 transition-opacity',
                    profileAvatar === p.id ? 'ring-2 ring-[var(--primary)]' : 'opacity-80 hover:opacity-100',
                  )}
                  title={p.label}
                >
                  <UserAvatar src={p.id} size="sm" />
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className="mb-1 block text-[12.5px] font-medium text-[var(--muted-foreground)]">
              {t('layout.profileWecomUserId')}
            </label>
            <input
              value={profileWecomUserId}
              onChange={(e) => onChangeWecom(e.target.value)}
              placeholder={t('layout.profileWecomPlaceholder')}
              className="h-8.5 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
            />
          </div>

          <div>
            <label className="mb-1 block text-[12.5px] font-medium text-[var(--muted-foreground)]">
              {t('layout.profileFeishuOpenId')}
            </label>
            <input
              value={profileFeishuOpenId}
              onChange={(e) => onChangeFeishu(e.target.value)}
              placeholder={t('layout.profileFeishuPlaceholder')}
              className="h-8.5 w-full rounded-lg border border-[var(--input)] bg-[var(--background)] px-3 text-[13px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
            />
          </div>

          <button
            type="submit"
            disabled={savingProfile}
            className="h-8.5 w-full cursor-pointer rounded-lg bg-[var(--primary)] text-[13px] font-medium text-[var(--primary-foreground)] shadow-xs transition-[filter] hover:brightness-105 disabled:opacity-40"
          >
            {savingProfile ? t('common.saving') : t('layout.saveProfile')}
          </button>
        </form>

        <div className="mt-3 border-t border-[var(--border)] pt-2.5">
          <button
            type="button"
            onClick={onLogout}
            className="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg py-1.5 text-[12.5px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
          >
            <LogOut className="h-4 w-4" />
            {t('nav.logout')}
          </button>
        </div>
      </PopoverPanel>

      {visitorPreviewOpen && (
        <div className="vera-drawer-right fixed inset-y-0 right-0 z-40 flex w-[410px] max-w-[94vw] flex-col border-l border-[var(--border)] bg-[var(--card)] shadow-2xl">
          <div className="flex items-center justify-between border-b border-[var(--border)] bg-[var(--sidebar)] px-4 py-3">
            <div className="flex items-center gap-2.5">
              <MessageCircle className="h-4 w-4 text-[var(--primary)]" />
              <div>
                <div className="text-[13px] font-semibold text-[var(--foreground)]">{t('layout.visitorPreviewTitle')}</div>
                <div className="text-[11.5px] text-[var(--muted-foreground)]">{currentWsLabel}</div>
              </div>
            </div>
            <div className="flex items-center gap-1.5">
              <a
                href={getVisitorPortalUrl(locale, workspaceSlug)}
                target="_blank"
                rel="noreferrer"
                title={t('layout.visitorOpenNewTab')}
                className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--input)] bg-[var(--card)] px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <ExternalLink className="h-3.5 w-3.5" />
                <span>{t('layout.visitorOpenNewTab')}</span>
              </a>
              <button
                type="button"
                onClick={onCloseVisitorPreview}
                aria-label={t('common.close')}
                className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          </div>
          <iframe
            src={getVisitorEmbedUrl(locale, workspaceSlug)}
            title={t('layout.visitorPreviewTitle')}
            className="h-full w-full flex-1 border-0 bg-[var(--background)]"
          />
        </div>
      )}
    </>
  )
}
