import { useState } from 'react'
import { BellRing, Send } from 'lucide-react'
import { useI18n } from '@/i18n'

interface FeishuApprovalNotifyFieldsProps {
  channelId: string
  token: string
  draft: Record<string, string>
  onChangeField: (key: string, value: string) => void
  onSaveBeforeTest: () => Promise<boolean>
  onNotice: (msg: string | null) => void
  onError: (msg: string | null) => void
  saving: boolean
}

export function FeishuApprovalNotifyFields({
  channelId,
  token,
  draft,
  onChangeField,
  onSaveBeforeTest,
  onNotice,
  onError,
  saving,
}: FeishuApprovalNotifyFieldsProps) {
  const { t } = useI18n()
  const [testing, setTesting] = useState(false)

  const handleSendTest = async () => {
    if (!token || testing || saving) return
    setTesting(true)
    onError(null)
    onNotice(null)
    try {
      const saved = await onSaveBeforeTest()
      if (!saved) return

      const res = await fetch(`/api/v1/desk/channels/${channelId}/test-approval-notify`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      })
      if (!res.ok) {
        let msg = `${t('settings.chApprovalTestFailed')} (HTTP ${res.status})`
        try {
          const body = (await res.json()) as { error?: { message?: string } }
          if (body.error?.message) msg = body.error.message
        } catch {
          // ignore non-json error response
        }
        onError(msg)
        return
      }
      onNotice(t('settings.chApprovalTestSuccess'))
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.chApprovalTestFailed'))
    } finally {
      setTesting(false)
    }
  }

  return (
    <div className="space-y-2.5 rounded-lg border border-dashed border-[var(--border)] bg-[var(--card)]/70 p-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="space-y-0.5">
          <div className="flex items-center gap-1.5 text-xs font-semibold text-[var(--foreground)]">
            <BellRing className="h-3.5 w-3.5 text-amber-500" />
            <span>{t('settings.chApprovalTitle')}</span>
          </div>
          <p className="text-[11px] text-[var(--muted-foreground)]">{t('settings.chApprovalDesc')}</p>
        </div>
        <button
          type="button"
          disabled={testing || saving}
          onClick={() => void handleSendTest()}
          className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-[11px] font-medium text-amber-700 transition-colors hover:bg-amber-500/20 disabled:opacity-40 dark:text-amber-300"
        >
          <Send className="h-3 w-3" />
          {testing ? t('settings.chApprovalTesting') : t('settings.chApprovalTestBtn')}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
        <input
          autoComplete="off"
          value={draft.approval_notify_open_ids ?? ''}
          onChange={(e) => onChangeField('approval_notify_open_ids', e.target.value)}
          placeholder={t('settings.chApprovalOpenIds')}
          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
        />
        <input
          autoComplete="off"
          value={draft.approval_chat_id ?? ''}
          onChange={(e) => onChangeField('approval_chat_id', e.target.value)}
          placeholder={t('settings.chApprovalChatId')}
          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
        />
        <input
          autoComplete="off"
          value={draft.approval_webhook_url ?? ''}
          onChange={(e) => onChangeField('approval_webhook_url', e.target.value)}
          placeholder={t('settings.chApprovalWebhookUrl')}
          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
        />
        <input
          type="password"
          autoComplete="new-password"
          value={draft.approval_webhook_secret ?? ''}
          onChange={(e) => onChangeField('approval_webhook_secret', e.target.value)}
          placeholder={t('settings.chApprovalWebhookSecret')}
          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
        />
        <input
          autoComplete="off"
          value={draft.approval_mention_open_ids ?? ''}
          onChange={(e) => onChangeField('approval_mention_open_ids', e.target.value)}
          placeholder={t('settings.chApprovalMentionIds')}
          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)] sm:col-span-2"
        />
      </div>
    </div>
  )
}
