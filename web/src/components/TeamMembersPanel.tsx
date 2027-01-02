import { useCallback, useEffect, useState } from 'react'
import {
  Check,
  Copy,
  KeyRound,
  Link2,
  Shield,
  Trash2,
  UserCheck,
  UserPlus,
  UserX,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type {
  InvitationRecord,
  MemberRecord,
  OperatorRole,
  Principal,
} from '@/lib/types'
import { UserAvatar, cn, formatTime } from '@vera/ui'

interface Props {
  token: string
  operator: Principal | null
  onNotice: (msg: string) => void
  onError: (msg: string) => void
}

const ROLE_RANK: Record<OperatorRole, number> = {
  owner: 40,
  admin: 30,
  operator: 20,
  viewer: 10,
}

export function TeamMembersPanel({ token, operator, onNotice, onError }: Props) {
  const { t } = useI18n()
  const myRole: OperatorRole = operator?.role ?? 'viewer'
  const isOwner = myRole === 'owner'
  const isAdmin = myRole === 'owner' || myRole === 'admin'

  const assignableRoles: OperatorRole[] = isOwner
    ? ['owner', 'admin', 'operator', 'viewer']
    : isAdmin
      ? ['operator', 'viewer']
      : []

  const canManageTarget = (target: MemberRecord) => {
    if (!isAdmin) return false
    if (isOwner) return true
    return ROLE_RANK[target.role] < ROLE_RANK[myRole]
  }

  const [members, setMembers] = useState<MemberRecord[]>([])
  const [invitations, setInvitations] = useState<InvitationRecord[]>([])
  const [loading, setLoading] = useState(true)

  // Direct create member form
  const [newName, setNewName] = useState('')
  const [newEmail, setNewEmail] = useState('')
  const [newRole, setNewRole] = useState<OperatorRole>('operator')
  const [newPassword, setNewPassword] = useState('')
  const [creatingMember, setCreatingMember] = useState(false)
  const [oneTimeSecret, setOneTimeSecret] = useState<{
    title: string
    subtitle: string
    value: string
  } | null>(null)
  const [copiedSecret, setCopiedSecret] = useState(false)

  // Invite link form
  const [invRole, setInvRole] = useState<OperatorRole>('operator')
  const [invMaxUses, setInvMaxUses] = useState<number>(1)
  const [invHours, setInvHours] = useState<number>(72)
  const [invNote, setInvNote] = useState('')
  const [creatingInv, setCreatingInv] = useState(false)

  const refresh = useCallback(async () => {
    if (!token) return
    setLoading(true)
    try {
      const [mList, invList] = await Promise.all([
        deskApi.listMembers(token),
        isAdmin ? deskApi.listInvitations(token).catch(() => [] as InvitationRecord[]) : Promise.resolve([] as InvitationRecord[]),
      ])
      setMembers(mList)
      setInvitations(invList)
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, isAdmin, onError, t])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const roleLabel = (r: OperatorRole) => {
    switch (r) {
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

  const roleBadgeClass = (r: OperatorRole) => {
    switch (r) {
      case 'owner':
        return 'bg-[var(--btn-primary)] text-[var(--btn-primary-foreground)]'
      case 'admin':
        return 'bg-[var(--info-surface)] text-[var(--info-foreground)]'
      case 'operator':
        return 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
      default:
        return 'bg-[var(--secondary)] text-[var(--muted-foreground)]'
    }
  }

  const handleCreateMember = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newEmail.trim()) return
    setCreatingMember(true)
    try {
      const res = await deskApi.createMember(token, {
        email: newEmail.trim(),
        name: newName.trim(),
        role: newRole,
        password: newPassword.trim() || undefined,
      })
      setNewName('')
      setNewEmail('')
      setNewPassword('')
      if (res.initial_password) {
        setOneTimeSecret({
          title: t('members.createdCredentialTitle', { email: res.member.email }),
          subtitle: t('members.createdCredentialHint'),
          value: res.initial_password,
        })
      }
      onNotice(
        res.existing_account
          ? t('members.addedExistingNotice', { email: res.member.email })
          : t('members.createdNotice', { email: res.member.email }),
      )
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    } finally {
      setCreatingMember(false)
    }
  }

  const handleRoleChange = async (m: MemberRecord, nextRole: OperatorRole) => {
    if (m.role === nextRole) return
    try {
      await deskApi.updateMemberRole(token, m.id, nextRole)
      onNotice(t('members.roleUpdatedNotice', { name: m.name, role: roleLabel(nextRole) }))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    }
  }

  const handleToggleActive = async (m: MemberRecord) => {
    try {
      await deskApi.updateMemberStatus(token, m.id, !m.is_active)
      onNotice(
        m.is_active
          ? t('members.disabledNotice', { name: m.name })
          : t('members.enabledNotice', { name: m.name }),
      )
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    }
  }

  const handleResetPassword = async (m: MemberRecord) => {
    if (!window.confirm(t('members.resetPasswordConfirm', { name: m.name }))) return
    try {
      const res = await deskApi.resetMemberPassword(token, m.id)
      setOneTimeSecret({
        title: t('members.resetPasswordTitle', { email: m.email }),
        subtitle: t('members.resetPasswordHint'),
        value: res.temporary_password,
      })
      onNotice(t('members.resetPasswordNotice', { name: m.name }))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    }
  }

  const handleRemoveMember = async (m: MemberRecord) => {
    if (!window.confirm(t('members.removeConfirm', { name: m.name }))) return
    try {
      await deskApi.removeMember(token, m.id)
      onNotice(t('members.removedNotice', { name: m.name }))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    }
  }

  const handleCreateInvitation = async (e: React.FormEvent) => {
    e.preventDefault()
    setCreatingInv(true)
    try {
      const res = await deskApi.createInvitation(token, {
        role: invRole,
        note: invNote.trim(),
        max_uses: invMaxUses,
        expires_in_hours: invHours,
      })
      const inviteUrl = `${window.location.origin}/desk/invite?token=${res.token}`
      setOneTimeSecret({
        title: t('members.inviteLinkCreatedTitle'),
        subtitle: t('members.inviteLinkCreatedHint'),
        value: inviteUrl,
      })
      setInvNote('')
      onNotice(t('members.inviteCreatedNotice'))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    } finally {
      setCreatingInv(false)
    }
  }

  const handleRevokeInvitation = async (inv: InvitationRecord) => {
    try {
      await deskApi.revokeInvitation(token, inv.id)
      onNotice(t('members.inviteRevokedNotice'))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('members.actionFailed'))
    }
  }

  const copySecret = async (val: string) => {
    try {
      await navigator.clipboard.writeText(val)
      setCopiedSecret(true)
      setTimeout(() => setCopiedSecret(false), 1800)
    } catch {
      // clipboard unavailable
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-base font-semibold tracking-tight text-[var(--foreground)]">{t('members.title')}</h2>
        <p className="mt-1 text-xs text-[var(--muted-foreground)]">{t('members.subtitle')}</p>
      </div>

      {/* Role Hierarchy Legend */}
      <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        {(
          [
            { role: 'owner' as const, desc: t('members.roleDescOwner') },
            { role: 'admin' as const, desc: t('members.roleDescAdmin') },
            { role: 'operator' as const, desc: t('members.roleDescOperator') },
            { role: 'viewer' as const, desc: t('members.roleDescViewer') },
          ] as const
        ).map((item) => (
          <div key={item.role} className="rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-3">
            <span className={cn('inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-semibold', roleBadgeClass(item.role))}>
              <Shield className="h-2.5 w-2.5" />
              {roleLabel(item.role)}
            </span>
            <p className="mt-1.5 text-[11px] leading-relaxed text-[var(--muted-foreground)]">{item.desc}</p>
          </div>
        ))}
      </div>

      {/* One-time credential / invite link banner */}
      {oneTimeSecret && (
        <div className="rounded-2xl border border-[var(--success-border)] bg-[var(--success-surface)] p-4">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0">
              <div className="text-xs font-semibold text-[var(--success-foreground)]">{oneTimeSecret.title}</div>
              <p className="mt-0.5 text-[11px] text-[var(--success-foreground)]/90">{oneTimeSecret.subtitle}</p>
            </div>
            <button
              type="button"
              onClick={() => setOneTimeSecret(null)}
              className="text-[11px] text-[var(--success-foreground)] hover:underline"
            >
              {t('common.close')}
            </button>
          </div>
          <div className="mt-2.5 flex items-center gap-2">
            <code className="flex-1 overflow-x-auto rounded-lg border border-[var(--success-border)] bg-[var(--card)] px-3 py-2 font-mono text-xs text-[var(--foreground)] select-all">
              {oneTimeSecret.value}
            </code>
            <button
              type="button"
              onClick={() => void copySecret(oneTimeSecret.value)}
              className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[var(--btn-primary)] px-3 py-2 text-xs font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)]"
            >
              {copiedSecret ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
              {copiedSecret ? t('common.copied') : t('common.copy')}
            </button>
          </div>
        </div>
      )}

      {/* Workspace Members Table */}
      <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)]">
        <div className="flex items-center justify-between border-b border-[var(--border)] px-4 py-3">
          <div className="text-xs font-semibold text-[var(--foreground)]">
            {t('members.rosterTitle', { count: members.length })}
          </div>
          {!isAdmin && (
            <span className="text-[11px] text-[var(--muted-foreground)]">{t('members.readOnlyHint')}</span>
          )}
        </div>
        {loading ? (
          <div className="px-4 py-8 text-center text-xs text-[var(--muted-foreground)]">{t('common.loading')}</div>
        ) : (
          <div className="divide-y divide-[var(--border)]">
            {members.map((m) => {
              const isSelf = m.id === operator?.subject_id
              const manageable = canManageTarget(m)
              return (
                <div key={m.id} className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
                  <div className="flex min-w-0 items-center gap-3">
                    <UserAvatar src={m.avatar_url || 'preset:agent-luna'} name={m.name} size="sm" />
                    <div className="min-w-0">
                      <div className="flex items-center gap-1.5">
                        <span className="truncate text-xs font-medium text-[var(--foreground)]">{m.name}</span>
                        {isSelf && (
                          <span className="rounded bg-[var(--accent)] px-1.5 py-0.5 text-[10px] text-[var(--muted-foreground)]">
                            {t('members.youBadge')}
                          </span>
                        )}
                        {!m.is_active && (
                          <span className="rounded bg-[var(--error-surface)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--error-foreground)]">
                            {t('members.statusDisabled')}
                          </span>
                        )}
                        {m.must_change_password && m.is_active && (
                          <span className="rounded bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--warning-foreground)]">
                            {t('members.pendingPasswordChange')}
                          </span>
                        )}
                      </div>
                      <div className="truncate text-[11px] text-[var(--muted-foreground)]">{m.email}</div>
                    </div>
                  </div>

                  <div className="flex items-center gap-2">
                    {manageable && !isSelf ? (
                      <select
                        value={m.role}
                        onChange={(e) => void handleRoleChange(m, e.target.value as OperatorRole)}
                        className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 py-1 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
                      >
                        {assignableRoles.map((r) => (
                          <option key={r} value={r}>
                            {roleLabel(r)}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <span className={cn('rounded-full px-2.5 py-0.5 text-[11px] font-medium', roleBadgeClass(m.role))}>
                        {roleLabel(m.role)}
                      </span>
                    )}

                    {manageable && (
                      <>
                        <button
                          type="button"
                          onClick={() => void handleResetPassword(m)}
                          title={t('members.resetPasswordBtn')}
                          className="rounded-lg border border-[var(--border)] p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
                        >
                          <KeyRound className="h-3.5 w-3.5" />
                        </button>
                        {!isSelf && (
                          <>
                            <button
                              type="button"
                              onClick={() => void handleToggleActive(m)}
                              title={m.is_active ? t('members.disableBtn') : t('members.enableBtn')}
                              className="rounded-lg border border-[var(--border)] p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--secondary)] hover:text-[var(--foreground)]"
                            >
                              {m.is_active ? <UserX className="h-3.5 w-3.5" /> : <UserCheck className="h-3.5 w-3.5 text-[var(--success-foreground)]" />}
                            </button>
                            <button
                              type="button"
                              onClick={() => void handleRemoveMember(m)}
                              title={t('members.removeBtn')}
                              className="rounded-lg border border-[var(--border)] p-1.5 text-[var(--muted-foreground)] hover:border-[var(--error-border)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </>
                        )}
                      </>
                    )}
                  </div>
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* Admin+: Provision directly + Invite Links */}
      {isAdmin && (
        <div className="grid gap-5 lg:grid-cols-2">
          {/* Mode A: Direct Account Creation */}
          <form onSubmit={(e) => void handleCreateMember(e)} className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-4 space-y-3">
            <div className="flex items-center gap-2">
              <UserPlus className="h-4 w-4 text-[var(--foreground)]/85" />
              <h3 className="text-xs font-semibold text-[var(--foreground)]">{t('members.createTitle')}</h3>
            </div>
            <p className="text-[11px] text-[var(--muted-foreground)]">{t('members.createDesc')}</p>

            <div className="space-y-2.5">
              <input
                type="text"
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder={t('members.namePlaceholder')}
                className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
              />
              <input
                type="email"
                required
                value={newEmail}
                onChange={(e) => setNewEmail(e.target.value)}
                placeholder={t('login.emailPlaceholder')}
                className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
              />
              <div className="grid grid-cols-2 gap-2">
                <select
                  value={newRole}
                  onChange={(e) => setNewRole(e.target.value as OperatorRole)}
                  className="rounded-xl border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                >
                  {assignableRoles.map((r) => (
                    <option key={r} value={r}>
                      {roleLabel(r)}
                    </option>
                  ))}
                </select>
                <input
                  type="text"
                  value={newPassword}
                  onChange={(e) => setNewPassword(e.target.value)}
                  placeholder={t('members.passwordOptionalPlaceholder')}
                  className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
                />
              </div>
              <button
                type="submit"
                disabled={creatingMember}
                className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-2 text-xs font-medium text-white hover:brightness-105 disabled:opacity-50"
              >
                <UserPlus className="h-3.5 w-3.5" />
                {creatingMember ? t('common.saving') : t('members.createSubmit')}
              </button>
            </div>
          </form>

          {/* Mode B: Shareable Invite Link */}
          <form onSubmit={(e) => void handleCreateInvitation(e)} className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-4 space-y-3">
            <div className="flex items-center gap-2">
              <Link2 className="h-4 w-4 text-[var(--foreground)]/85" />
              <h3 className="text-xs font-semibold text-[var(--foreground)]">{t('members.inviteTitle')}</h3>
            </div>
            <p className="text-[11px] text-[var(--muted-foreground)]">{t('members.inviteDesc')}</p>

            <div className="space-y-2.5">
              <div className="grid grid-cols-3 gap-2">
                <select
                  value={invRole}
                  onChange={(e) => setInvRole(e.target.value as OperatorRole)}
                  className="rounded-xl border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                >
                  {assignableRoles.map((r) => (
                    <option key={r} value={r}>
                      {roleLabel(r)}
                    </option>
                  ))}
                </select>
                <select
                  value={invMaxUses}
                  onChange={(e) => setInvMaxUses(Number(e.target.value))}
                  className="rounded-xl border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                >
                  <option value={1}>{t('members.inviteUsesOnce')}</option>
                  <option value={5}>{t('members.inviteUsesFive')}</option>
                  <option value={0}>{t('members.inviteUsesUnlimited')}</option>
                </select>
                <select
                  value={invHours}
                  onChange={(e) => setInvHours(Number(e.target.value))}
                  className="rounded-xl border border-[var(--border)] bg-[var(--card)] px-2.5 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                >
                  <option value={24}>{t('members.inviteExp24h')}</option>
                  <option value={72}>{t('members.inviteExp72h')}</option>
                  <option value={168}>{t('members.inviteExp7d')}</option>
                </select>
              </div>
              <input
                type="text"
                value={invNote}
                onChange={(e) => setInvNote(e.target.value)}
                placeholder={t('members.inviteNotePlaceholder')}
                className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
              />
              <button
                type="submit"
                disabled={creatingInv}
                className="inline-flex w-full items-center justify-center gap-1.5 rounded-xl border border-[var(--primary)] bg-[var(--card)] px-3 py-2 text-xs font-medium text-[var(--foreground)] hover:bg-zinc-900 hover:text-white transition-colors disabled:opacity-50"
              >
                <Link2 className="h-3.5 w-3.5" />
                {creatingInv ? t('common.saving') : t('members.inviteSubmit')}
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Existing Invitation Links */}
      {isAdmin && invitations.length > 0 && (
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)]">
          <div className="border-b border-[var(--border)] px-4 py-3 text-xs font-semibold text-[var(--foreground)]">
            {t('members.inviteListTitle')}
          </div>
          <div className="divide-y divide-[var(--border)]">
            {invitations.map((inv) => (
              <div key={inv.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className={cn('rounded-full px-2 py-0.5 text-[10px] font-medium', roleBadgeClass(inv.role))}>
                      {roleLabel(inv.role)}
                    </span>
                    <span className="truncate font-medium text-[var(--foreground)]">{inv.note || t('members.inviteDefaultNote')}</span>
                    <span
                      className={cn(
                        'rounded px-1.5 py-0.5 text-[10px] font-medium',
                        inv.status === 'active'
                          ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                          : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                      )}
                    >
                      {inv.status}
                    </span>
                  </div>
                  <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                    {t('members.inviteMeta', {
                      used: inv.used_count,
                      max: inv.max_uses === 0 ? '∞' : inv.max_uses,
                      time: formatTime(inv.expires_at),
                    })}
                  </div>
                </div>
                {inv.status === 'active' && (
                  <button
                    type="button"
                    onClick={() => void handleRevokeInvitation(inv)}
                    className="rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] text-[var(--error-foreground)] hover:border-[var(--error-border)] hover:bg-[var(--error-surface)]"
                  >
                    {t('members.revokeBtn')}
                  </button>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
