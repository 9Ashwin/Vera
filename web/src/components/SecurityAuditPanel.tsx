import { useCallback, useEffect, useState } from 'react'
import { Check, Copy, Key, Lock, ShieldAlert, Trash2 } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type {
  APIKeyRecord,
  AuditLogRow,
  OperatorLoginResponse,
  Principal,
} from '@/lib/types'
import { formatTime } from '@vera/ui'

interface Props {
  token: string
  operator: Principal | null
  onNotice: (msg: string) => void
  onError: (msg: string) => void
  onTokenRotated?: (pair: OperatorLoginResponse) => void
}

export function SecurityAuditPanel({
  token,
  operator,
  onNotice,
  onError,
  onTokenRotated,
}: Props) {
  const { t } = useI18n()
  const isOwner = operator?.role === 'owner'
  const isAdmin = operator?.role === 'owner' || operator?.role === 'admin'

  // Change own password
  const [curPw, setCurPw] = useState('')
  const [newPw, setNewPw] = useState('')
  const [confirmPw, setConfirmPw] = useState('')
  const [changingPw, setChangingPw] = useState(false)

  // API keys (owner only)
  const [apiKeys, setApiKeys] = useState<APIKeyRecord[]>([])
  const [newKeyName, setNewKeyName] = useState('')
  const [creatingKey, setCreatingKey] = useState(false)
  const [plainKey, setPlainKey] = useState<string | null>(null)
  const [copiedKey, setCopiedKey] = useState(false)

  // Audit logs (admin+)
  const [auditLogs, setAuditLogs] = useState<AuditLogRow[]>([])
  const [loadingLogs, setLoadingLogs] = useState(false)

  const refresh = useCallback(async () => {
    if (!token) return
    setLoadingLogs(true)
    try {
      const [keys, logs] = await Promise.all([
        isOwner ? deskApi.listAPIKeys(token).catch(() => [] as APIKeyRecord[]) : Promise.resolve([] as APIKeyRecord[]),
        isAdmin ? deskApi.listAuditLogs(token, 50).catch(() => [] as AuditLogRow[]) : Promise.resolve([] as AuditLogRow[]),
      ])
      setApiKeys(keys)
      setAuditLogs(logs)
    } finally {
      setLoadingLogs(false)
    }
  }, [token, isOwner, isAdmin])

  useEffect(() => {
    void refresh()
  }, [refresh])

  const handleChangePassword = async (e: React.FormEvent) => {
    e.preventDefault()
    if (newPw.length < 8) {
      onError(t('security.passwordMinError'))
      return
    }
    if (newPw !== confirmPw) {
      onError(t('security.passwordMismatch'))
      return
    }
    setChangingPw(true)
    try {
      const pair = await deskApi.changeOwnPassword(token, curPw, newPw)
      localStorage.setItem('vera_token', pair.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(pair.operator))
      onTokenRotated?.(pair)
      setCurPw('')
      setNewPw('')
      setConfirmPw('')
      onNotice(t('security.passwordChangedNotice'))
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('security.passwordChangeFailed'))
    } finally {
      setChangingPw(false)
    }
  }

  const handleCreateAPIKey = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newKeyName.trim()) return
    setCreatingKey(true)
    try {
      const created = await deskApi.createAPIKey(token, {
        name: newKeyName.trim(),
        scopes: ['read', 'write'],
      })
      setPlainKey(created.key)
      setNewKeyName('')
      onNotice(t('security.apiKeyCreatedNotice'))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('security.apiKeyFailed'))
    } finally {
      setCreatingKey(false)
    }
  }

  const handleRevokeAPIKey = async (id: string) => {
    if (!window.confirm(t('security.apiKeyRevokeConfirm'))) return
    try {
      await deskApi.revokeAPIKey(token, id)
      onNotice(t('security.apiKeyRevokedNotice'))
      await refresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('security.apiKeyFailed'))
    }
  }

  const copyPlainKey = async () => {
    if (!plainKey) return
    try {
      await navigator.clipboard.writeText(plainKey)
      setCopiedKey(true)
      setTimeout(() => setCopiedKey(false), 1800)
    } catch {
      // ignore
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-base font-semibold tracking-tight text-[var(--foreground)]">{t('security.title')}</h2>
        <p className="mt-1 text-xs text-[var(--muted-foreground)]">{t('security.subtitle')}</p>
      </div>

      {/* Personal Password Change (all roles) */}
      <form onSubmit={(e) => void handleChangePassword(e)} className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 space-y-3.5">
        <div className="flex items-center gap-2">
          <Lock className="h-4 w-4 text-[var(--foreground)]/85" />
          <h3 className="text-xs font-semibold text-[var(--foreground)]">{t('security.changePasswordTitle')}</h3>
        </div>
        <p className="text-[11px] text-[var(--muted-foreground)]">{t('security.changePasswordDesc')}</p>
        <div className="grid gap-3 sm:grid-cols-3">
          <input
            type="password"
            required
            autoComplete="current-password"
            value={curPw}
            onChange={(e) => setCurPw(e.target.value)}
            placeholder={t('security.currentPasswordPlaceholder')}
            className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          />
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={newPw}
            onChange={(e) => setNewPw(e.target.value)}
            placeholder={t('security.newPasswordPlaceholder')}
            className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          />
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={confirmPw}
            onChange={(e) => setConfirmPw(e.target.value)}
            placeholder={t('security.confirmPasswordPlaceholder')}
            className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
          />
        </div>
        <button
          type="submit"
          disabled={changingPw}
          className="inline-flex items-center gap-1.5 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] px-4 py-2 text-xs font-medium text-white hover:brightness-105 disabled:opacity-50"
        >
          <Lock className="h-3.5 w-3.5" />
          {changingPw ? t('common.saving') : t('security.changePasswordSubmit')}
        </button>
      </form>

      {/* Owner-Only Workspace API Keys */}
      {isOwner && (
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)] p-5 space-y-4">
          <div className="flex items-center justify-between">
            <div>
              <div className="flex items-center gap-2">
                <Key className="h-4 w-4 text-[var(--foreground)]/85" />
                <h3 className="text-xs font-semibold text-[var(--foreground)]">{t('security.apiKeysTitle')}</h3>
              </div>
              <p className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{t('security.apiKeysDesc')}</p>
            </div>
          </div>

          {plainKey && (
            <div className="rounded-xl border border-[var(--success-border)] bg-[var(--success-surface)] p-3">
              <div className="text-[11px] font-medium text-[var(--success-foreground)]">{t('security.apiKeyOnceHint')}</div>
              <div className="mt-2 flex items-center gap-2">
                <code className="flex-1 overflow-x-auto rounded-lg border border-[var(--success-border)] bg-[var(--card)] px-2.5 py-1.5 font-mono text-xs text-[var(--foreground)] select-all">
                  {plainKey}
                </code>
                <button
                  type="button"
                  onClick={() => void copyPlainKey()}
                  className="inline-flex items-center gap-1 rounded-lg bg-[var(--btn-primary)] px-2.5 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)]"
                >
                  {copiedKey ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
                  {copiedKey ? t('common.copied') : t('common.copy')}
                </button>
              </div>
            </div>
          )}

          <form onSubmit={(e) => void handleCreateAPIKey(e)} className="flex gap-2">
            <input
              type="text"
              required
              value={newKeyName}
              onChange={(e) => setNewKeyName(e.target.value)}
              placeholder={t('security.apiKeyNamePlaceholder')}
              className="flex-1 rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
            />
            <button
              type="submit"
              disabled={creatingKey}
              className="rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] px-4 py-2 text-xs font-medium text-white hover:brightness-105 disabled:opacity-50"
            >
              {t('security.apiKeyCreateBtn')}
            </button>
          </form>

          {apiKeys.length > 0 && (
            <div className="divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
              {apiKeys.map((k) => (
                <div key={k.id} className="flex items-center justify-between gap-2 px-3 py-2.5 text-xs">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="font-medium text-[var(--foreground)]">{k.name}</span>
                      <code className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--muted-foreground)]">
                        {k.key_prefix}…
                      </code>
                      {k.revoked_at && (
                        <span className="rounded bg-[var(--error-surface)] px-1.5 py-0.5 text-[10px] text-[var(--error-foreground)]">
                          {t('security.revokedBadge')}
                        </span>
                      )}
                    </div>
                    <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                      {formatTime(k.created_at)}
                    </div>
                  </div>
                  {!k.revoked_at && (
                    <button
                      type="button"
                      onClick={() => void handleRevokeAPIKey(k.id)}
                      className="rounded-lg border border-[var(--border)] p-1.5 text-[var(--muted-foreground)] hover:border-[var(--error-border)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Admin+ Audit Logs */}
      {isAdmin && (
        <div className="rounded-2xl border border-[var(--border)] bg-[var(--card)]">
          <div className="flex items-center justify-between border-b border-[var(--border)] px-5 py-3.5">
            <div className="flex items-center gap-2">
              <ShieldAlert className="h-4 w-4 text-[var(--foreground)]/85" />
              <h3 className="text-xs font-semibold text-[var(--foreground)]">{t('security.auditTitle')}</h3>
            </div>
            <span className="text-[11px] text-[var(--muted-foreground)]">{t('security.auditCount', { count: auditLogs.length })}</span>
          </div>
          {loadingLogs ? (
            <div className="px-4 py-8 text-center text-xs text-[var(--muted-foreground)]">{t('common.loading')}</div>
          ) : auditLogs.length === 0 ? (
            <div className="px-4 py-8 text-center text-xs text-[var(--muted-foreground)]">{t('security.auditEmpty')}</div>
          ) : (
            <div className="max-h-96 divide-y divide-[var(--border)] overflow-y-auto">
              {auditLogs.map((log) => (
                <div key={log.id} className="flex flex-wrap items-center justify-between gap-2 px-5 py-2.5 text-xs">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <code className="rounded bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[11px] font-medium text-[var(--foreground)]">
                        {log.action}
                      </code>
                      <span className="truncate text-[11px] text-[var(--muted-foreground)]">
                        {log.resource_type} · {log.resource_id.slice(0, 12)}
                      </span>
                    </div>
                  </div>
                  <div className="text-[11px] text-[var(--muted-foreground)] tabular-nums">
                    {formatTime(log.created_at)}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
