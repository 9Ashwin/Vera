import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ArrowUpRight, Camera, Plus, Save, Send, Sliders, Trash2 } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { EmbedChannelsPanel } from '@/components/EmbedChannelsPanel'
import { FeishuApprovalNotifyFields } from '@/components/settings/FeishuApprovalNotifyFields'
import { SettingsSkillGroupsPanel } from '@/components/settings/SettingsSkillGroupsPanel'
import { useI18n } from '@/i18n'
import { Input, PRESET_AVATARS, Switch, UserAvatar, cn, formatTime } from '@vera/ui'
import type { ChannelRecord, SkillGroup, WorkspaceSettings } from '@/lib/types'

const COLOR_SWATCHES = ['#4355E8', '#0F172A', '#0284C7', '#7C3AED', '#E11D48', '#D97706']

interface SettingsChannelsPanelProps {
  token: string
  isAdmin: boolean
  settings: WorkspaceSettings
  onChangeSettings: (next: WorkspaceSettings) => void
  promptsText: string
  onChangePromptsText: (val: string) => void
  channels: ChannelRecord[]
  skillGroups: SkillGroup[]
  onRefresh: () => Promise<void>
  onNotice: (msg: string | null) => void
  onError: (msg: string | null) => void
}

export function SettingsChannelsPanel({
  token,
  isAdmin,
  settings,
  onChangeSettings,
  promptsText,
  onChangePromptsText,
  channels,
  skillGroups,
  onRefresh,
  onNotice,
  onError,
}: SettingsChannelsPanelProps) {
  const { t } = useI18n()

  const [newChKind, setNewChKind] = useState<ChannelRecord['kind']>('feishu')
  const [newChName, setNewChName] = useState('')
  const [simResult, setSimResult] = useState<{ channelId: string; reply: string } | null>(null)
  const [simulatingId, setSimulatingId] = useState<string | null>(null)
  const [editingChannelId, setEditingChannelId] = useState<string | null>(null)
  const [chCfgDraft, setChCfgDraft] = useState<Record<string, string>>({})
  const [savingChId, setSavingChId] = useState<string | null>(null)

  const channelLabel = (kind: ChannelRecord['kind']): string => {
    switch (kind) {
      case 'web_widget':
        return t('settings.chWebWidget')
      case 'wecom':
        return t('settings.chWecom')
      case 'wecom_kf':
        return t('settings.chWecomKf')
      case 'feishu':
        return t('settings.chFeishu')
      case 'lark':
        return t('settings.chLark')
      case 'qiyu':
        return t('settings.chQiyu')
      case 'wechat_mp':
        return t('settings.chWechatMp')
      default:
        return t('settings.chWebhook')
    }
  }

  const channelKindOptions: Array<{ value: ChannelRecord['kind']; label: string }> = [
    { value: 'wecom', label: t('settings.chWecom') },
    { value: 'wecom_kf', label: t('settings.chWecomKf') },
    { value: 'feishu', label: t('settings.chFeishu') },
    { value: 'lark', label: t('settings.chLark') },
    { value: 'qiyu', label: t('settings.chQiyu') },
    { value: 'wechat_mp', label: t('settings.chWechatMp') },
    { value: 'webhook', label: t('settings.chWebhook') },
  ]

  const channelRuntimeBadge = (ch: ChannelRecord) => {
    const state = ch.runtime_status?.state ?? (ch.status === 'active' ? 'webhook' : 'stopped')
    switch (state) {
      case 'connected':
        return { label: t('settings.chStatusConnected'), dot: 'bg-[var(--success)]' }
      case 'connecting':
        return { label: t('settings.chStatusConnecting'), dot: 'bg-[var(--warning)]' }
      case 'standby':
        return { label: t('settings.chStatusStandby'), dot: 'bg-[var(--primary)]' }
      case 'error':
        return { label: t('settings.chStatusError'), dot: 'bg-[var(--error)]' }
      case 'stopped':
        return { label: t('settings.chStatusStopped'), dot: 'bg-[var(--muted-foreground)]' }
      default:
        return { label: t('settings.chStatusWebhook'), dot: 'bg-[var(--success)]' }
    }
  }

  const apiOrigin =
    typeof window !== 'undefined' ? window.location.origin.replace(':5174', ':8088') : 'http://127.0.0.1:8088'

  const handleCreateChannel = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !newChName.trim()) return
    await deskApi.createChannel(token, { kind: newChKind, name: newChName.trim() })
    setNewChName('')
    onNotice(t('settings.chAddedNotice'))
    await onRefresh()
  }

  const openChannelEditor = (ch: ChannelRecord) => {
    if (editingChannelId === ch.id) {
      setEditingChannelId(null)
      return
    }
    const raw = (ch.config ?? {}) as Record<string, unknown>
    const str = (k: string) => (raw[k] !== undefined && raw[k] !== null ? String(raw[k]) : '')
    const strList = (k: string) =>
      Array.isArray(raw[k]) ? raw[k].map((item) => String(item).trim()).filter(Boolean).join(', ') : str(k)
    setChCfgDraft({
      mode: str('mode') || (ch.kind === 'feishu' || ch.kind === 'lark' ? 'websocket' : 'webhook'),
      output_mode: str('output_mode') || 'stream',
      session_mode: str('session_mode') || 'user',
      webhook_url: str('webhook_url'),
      app_id: str('app_id'),
      app_secret: str('app_secret'),
      encrypt_key: str('encrypt_key'),
      verification_token: str('verification_token'),
      approval_notify_open_ids: strList('approval_notify_open_ids'),
      approval_chat_id: str('approval_chat_id'),
      approval_webhook_url: str('approval_webhook_url'),
      approval_webhook_secret: str('approval_webhook_secret'),
      approval_mention_open_ids: strList('approval_mention_open_ids'),
      corp_id: str('corp_id'),
      agent_id: str('agent_id'),
      open_kf_id: str('open_kf_id'),
      bot_id: str('bot_id'),
      bot_secret: str('bot_secret'),
      bot_name: str('bot_name'),
      token: str('token'),
      encoding_aes_key: str('encoding_aes_key'),
    })
    setEditingChannelId(ch.id)
  }

  const saveChannelConfig = async (ch: ChannelRecord, closeEditor = true): Promise<boolean> => {
    if (!token || savingChId) return false
    setSavingChId(ch.id)
    try {
      const merged: Record<string, unknown> = { ...(ch.config ?? {}) }
      const keys = ch.kind === 'qiyu' ? ['verification_token', 'app_secret', 'webhook_url'] : [
        'mode',
        'output_mode',
        'session_mode',
        'app_id',
        'app_secret',
        'encrypt_key',
        'verification_token',
        'approval_notify_open_ids',
        'approval_chat_id',
        'approval_webhook_url',
        'approval_webhook_secret',
        'approval_mention_open_ids',
        'corp_id',
        'agent_id',
        'open_kf_id',
        'bot_id',
        'bot_secret',
        'bot_name',
        'token',
        'encoding_aes_key',
      ]
      for (const k of keys) {
        const val = (chCfgDraft[k] ?? '').trim()
        if (val) {
          merged[k] = val
        } else {
          delete merged[k]
        }
      }
      await deskApi.updateChannel(token, ch.id, {
        name: ch.name,
        status: ch.status,
        config: merged,
      })
      if (closeEditor) {
        setEditingChannelId(null)
        onNotice(t('settings.chConfigSaved'))
      }
      await onRefresh()
      return true
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.chSimFailed'))
      return false
    } finally {
      setSavingChId(null)
    }
  }

  const handleSimulateInbound = async (ch: ChannelRecord) => {
    setSimulatingId(ch.id)
    setSimResult(null)
    try {
      const res = await deskApi.simulateChannelMessage(ch.id, ch.webhook_secret, {
        user_id: `${ch.kind}-demo-01`,
        user_name: t('settings.chSimVisitor', { channel: channelLabel(ch.kind) }),
        text: t('settings.chSimPrompt'),
      })
      setSimResult({ channelId: ch.id, reply: res.reply || t('settings.chSimFallbackReply') })
      onNotice(t('settings.chSimNotice', { name: ch.name }))
      await onRefresh()
    } catch (err: unknown) {
      onError(err instanceof Error ? err.message : t('settings.chSimFailed'))
    } finally {
      setSimulatingId(null)
    }
  }

  return (
    <>
      <section className="py-6">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.widgetTitle')}</h2>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.widgetDesc')}</p>
          </div>
          <div className="inline-flex items-center gap-2 text-xs text-[var(--muted-foreground)]">
            <span>{settings.widget_enabled ? t('common.enabled') : t('common.disabled')}</span>
            <Switch
              checked={settings.widget_enabled}
              onCheckedChange={(checked) => onChangeSettings({ ...settings, widget_enabled: checked })}
              ariaLabel={t('settings.widgetAria')}
            />
          </div>
        </div>

        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <div>
            <label className="mb-1.5 block text-xs font-medium text-[var(--muted-foreground)]">
              {t('settings.widgetColor')}
            </label>
            <div className="flex items-center gap-2">
              {COLOR_SWATCHES.map((c) => (
                <button
                  key={c}
                  type="button"
                  onClick={() => onChangeSettings({ ...settings, primary_color: c })}
                  className={cn(
                    'h-7 w-7 rounded-full border-2 transition',
                    settings.primary_color === c ? 'scale-110 border-[var(--primary)]' : 'border-transparent',
                  )}
                  style={{ backgroundColor: c }}
                />
              ))}
            </div>
          </div>
          <div>
            <label className="mb-1.5 block text-xs font-medium text-[var(--muted-foreground)]">
              {t('settings.widgetPosition')}
            </label>
            <div className="flex gap-2">
              {[
                { id: 'bottom-right' as const, label: t('settings.posRight') },
                { id: 'bottom-left' as const, label: t('settings.posLeft') },
              ].map((pos) => (
                <button
                  key={pos.id}
                  type="button"
                  onClick={() => onChangeSettings({ ...settings, widget_position: pos.id })}
                  className={cn(
                    'cursor-pointer rounded-xl border px-3 py-1.5 text-xs font-medium transition-colors',
                    settings.widget_position === pos.id
                      ? 'border-[var(--primary)]/25 bg-[var(--primary)]/10 text-[var(--primary)]'
                      : 'border-[var(--border)] text-[var(--muted-foreground)] hover:bg-[var(--secondary)]',
                  )}
                >
                  {pos.label}
                </button>
              ))}
            </div>
          </div>
        </div>

        {/* Bot Avatar Selector */}
        <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-3">
          <div className="flex items-center gap-3">
            <UserAvatar
              src={settings.bot_avatar_url || 'preset:bot-indigo'}
              name={settings.brand_name}
              size="lg"
            />
            <div>
              <div className="text-xs font-semibold text-[var(--foreground)]">
                {t('settings.botAvatarTitle')}
              </div>
              <div className="text-[11px] text-[var(--muted-foreground)]">{t('settings.botAvatarDesc')}</div>
            </div>
          </div>
          <div className="flex items-center gap-2">
            {PRESET_AVATARS.filter((p) => p.kind === 'bot').map((p) => (
              <button
                key={p.id}
                type="button"
                onClick={() => onChangeSettings({ ...settings, bot_avatar_url: p.id })}
                className={cn(
                  'cursor-pointer rounded-full p-0.5 transition-opacity',
                  (settings.bot_avatar_url || 'preset:bot-indigo') === p.id
                    ? 'ring-2 ring-[var(--primary)]'
                    : 'opacity-80 hover:opacity-100',
                )}
                title={p.label}
              >
                <UserAvatar src={p.id} size="sm" />
              </button>
            ))}
            <label className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-[11px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--secondary)]">
              <Camera className="h-3 w-3 text-[var(--primary)]" />
              {t('settings.uploadAvatar')}
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp"
                className="hidden"
                onChange={async (e) => {
                  const file = e.target.files?.[0]
                  if (!file) return
                  const res = await deskApi.uploadAvatar(token, file)
                  onChangeSettings({ ...settings, bot_avatar_url: res.url })
                  e.target.value = ''
                }}
              />
            </label>
          </div>
        </div>

        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <div>
            <label className="mb-1 block text-xs font-medium text-[var(--muted-foreground)]">
              {t('settings.welcomeMsg')}
            </label>
            <textarea
              rows={3}
              value={settings.welcome_message}
              onChange={(e) => onChangeSettings({ ...settings, welcome_message: e.target.value })}
              className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs font-medium text-[var(--muted-foreground)]">
              {t('settings.quickPrompts')}
            </label>
            <textarea
              rows={3}
              value={promptsText}
              onChange={(e) => onChangePromptsText(e.target.value)}
              className="w-full rounded-xl border border-[var(--border)] bg-[var(--secondary)] p-2.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
            />
          </div>
        </div>
      </section>

      {/* Multi-Channel Production Embed Channels (Dual Token & Origin Allowlist) */}
      <EmbedChannelsPanel
        token={token}
        isAdmin={isAdmin}
        onToast={(msg, tone) => {
          if (tone === 'error') {
            onError(msg)
            onNotice(null)
          } else {
            onNotice(msg)
            onError(null)
          }
        }}
      />

      {/* Multi-Channel Adapter Manager */}
      <section className="py-6">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.channelsTitle')}</h2>
            <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.channelsDesc')}</p>
          </div>
          {isAdmin && (
            <Link
              to="/desk/runtime?tab=outbox"
              className="inline-flex shrink-0 items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition-colors hover:bg-[var(--secondary)]"
            >
              {t('settings.openOutbox')}
              <ArrowUpRight className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
            </Link>
          )}
        </div>

        {isAdmin && (
          <form onSubmit={(e) => void handleCreateChannel(e)} className="mt-4 flex flex-wrap gap-2">
            <select
              value={newChKind}
              onChange={(e) => setNewChKind(e.target.value as ChannelRecord['kind'])}
              className="rounded-xl border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
            >
              {channelKindOptions.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
            <input
              value={newChName}
              onChange={(e) => setNewChName(e.target.value)}
              placeholder={t('settings.chNamePlaceholder')}
              className="min-w-[200px] flex-1 rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:bg-[var(--card)] focus:outline-none"
            />
            <button
              type="submit"
              disabled={!newChName.trim()}
              className="inline-flex cursor-pointer items-center gap-1 rounded-xl bg-[var(--btn-primary)] px-3.5 py-2 text-xs font-medium text-[var(--btn-primary-foreground)] shadow-2xs transition-colors hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('settings.chAdd')}
            </button>
          </form>
        )}

        <div className="mt-4 divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
          {channels.map((ch) => {
            const badge = channelRuntimeBadge(ch)
            const isIMPlatform =
              ch.kind === 'feishu' ||
              ch.kind === 'lark' ||
              ch.kind === 'wecom' ||
              ch.kind === 'wecom_kf'
            const cfgObj = (ch.config ?? {}) as Record<string, unknown>
            const hasApprovalNotify =
              (ch.kind === 'feishu' || ch.kind === 'lark') &&
              ['approval_notify_open_ids', 'approval_chat_id', 'approval_webhook_url'].some((k) => {
                const v = cfgObj[k]
                return Array.isArray(v) ? v.length > 0 : Boolean(typeof v === 'string' && v.trim())
              })
            const isEditing = editingChannelId === ch.id
            return (
              <div key={ch.id} className="p-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="rounded-md bg-[var(--primary)]/10 px-2.5 py-0.5 text-[11px] font-medium text-[var(--primary)]">
                      {channelLabel(ch.kind)}
                    </span>
                    <span className="text-xs font-semibold text-[var(--foreground)]">{ch.name}</span>
                    <span
                      title={ch.runtime_status?.last_error || ''}
                      className="inline-flex items-center gap-1.5 text-[11px] font-medium text-[var(--muted-foreground)]"
                    >
                      <span className={cn('h-1.5 w-1.5 rounded-full', badge.dot)} />
                      {badge.label}
                    </span>
                    {hasApprovalNotify && (
                      <span className="rounded-md bg-[var(--success-surface)] px-2 py-0.5 text-[10px] font-medium text-[var(--success-foreground)]">
                        {t('settings.chApprovalEnabledBadge')}
                      </span>
                    )}
                  </div>
                  <div className="flex items-center gap-1.5">
                    {isAdmin && (isIMPlatform || ch.kind === 'qiyu') && (
                      <button
                        type="button"
                        onClick={() => openChannelEditor(ch)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                      >
                        <Sliders className="h-3 w-3" />
                        {t('settings.chConfigure')}
                      </button>
                    )}
                    {ch.kind !== 'qiyu' && <button
                      type="button"
                      disabled={simulatingId === ch.id}
                      onClick={() => void handleSimulateInbound(ch)}
                      className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                    >
                      <Send className="h-3 w-3" />
                      {simulatingId === ch.id ? t('settings.chSimulating') : t('settings.chSimulate')}
                    </button>}
                    {isAdmin && (
                      <button
                        type="button"
                        onClick={async () => {
                          await deskApi.deleteChannel(token, ch.id)
                          await onRefresh()
                        }}
                        className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    )}
                  </div>
                </div>
                <div className="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-[var(--muted-foreground)]">
                  <span className="font-mono">
                    {t('settings.chWebhookUrl', {
                      url: `${apiOrigin}/api/v1/channels/${ch.id}/webhook`,
                    })}
                  </span>
                  {ch.last_event_at && (
                    <span>
                      {t('settings.chLastEvent', { time: formatTime(ch.last_event_at) })}
                    </span>
                  )}
                  {ch.runtime_status?.last_error && (
                    <span className="text-[var(--error-foreground)]">{ch.runtime_status.last_error}</span>
                  )}
                </div>
                {isEditing && (
                  <div className="mt-3 space-y-3 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-3">
                    {ch.kind === 'qiyu' ? (
                      <>
                        <p className="text-xs text-[var(--muted-foreground)]">{t('settings.chQiyuHelp')}</p>
                        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                          {([
                            ['verification_token', t('settings.chVerifyToken')],
                            ['app_secret', t('settings.chAppSecret')],
                            ['webhook_url', t('settings.chQiyuReply')],
                          ] as const).map(([key, label]) => (
                            <label key={key} className="text-xs text-[var(--muted-foreground)]">
                              {label}
                              <Input
                                className="mt-1"
                                type={key === 'webhook_url' ? 'url' : 'password'}
                                autoComplete="off"
                                value={chCfgDraft[key] ?? ''}
                                onChange={(e) => setChCfgDraft((p) => ({ ...p, [key]: e.target.value }))}
                              />
                            </label>
                          ))}
                        </div>
                      </>
                    ) : (
                      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                        {ch.kind !== 'wecom_kf' && (
                          <label className="text-[11px] font-medium text-[var(--muted-foreground)]">
                            {t('settings.chModeLabel')}
                            <select
                              value={chCfgDraft.mode ?? 'webhook'}
                              onChange={(e) => setChCfgDraft((p) => ({ ...p, mode: e.target.value }))}
                              className="mt-1 h-8 w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 text-xs text-[var(--foreground)]"
                            >
                              <option value="websocket">{t('settings.chModeWebsocket')}</option>
                              <option value="webhook">{t('settings.chModeWebhook')}</option>
                            </select>
                          </label>
                        )}
                        <label className="text-[11px] font-medium text-[var(--muted-foreground)]">
                          {t('settings.chOutputModeLabel')}
                          <select
                            value={chCfgDraft.output_mode ?? 'stream'}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, output_mode: e.target.value }))}
                            className="mt-1 h-8 w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 text-xs text-[var(--foreground)]"
                          >
                            <option value="stream">{t('settings.chOutputStream')}</option>
                            <option value="full">{t('settings.chOutputFull')}</option>
                          </select>
                        </label>
                        <label className="text-[11px] font-medium text-[var(--muted-foreground)]">
                          {t('settings.chSessionModeLabel')}
                          <select
                            value={chCfgDraft.session_mode ?? 'user'}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, session_mode: e.target.value }))}
                            className="mt-1 h-8 w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 text-xs text-[var(--foreground)]"
                          >
                            <option value="user">{t('settings.chSessionUser')}</option>
                            <option value="thread">{t('settings.chSessionThread')}</option>
                          </select>
                        </label>
                      </div>
                    )}

                    {(ch.kind === 'feishu' || ch.kind === 'lark') && (
                      <div className="space-y-3">
                        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                          <input
                            autoComplete="off"
                            value={chCfgDraft.app_id ?? ''}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, app_id: e.target.value }))}
                            placeholder={t('settings.chAppId')}
                            className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                          />
                          <input
                            type="password"
                            autoComplete="new-password"
                            value={chCfgDraft.app_secret ?? ''}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, app_secret: e.target.value }))}
                            placeholder={t('settings.chAppSecret')}
                            className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                          />
                          <input
                            type="password"
                            autoComplete="new-password"
                            value={chCfgDraft.encrypt_key ?? ''}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, encrypt_key: e.target.value }))}
                            placeholder={t('settings.chEncryptKey')}
                            className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                          />
                          <input
                            autoComplete="off"
                            value={chCfgDraft.verification_token ?? ''}
                            onChange={(e) =>
                              setChCfgDraft((p) => ({ ...p, verification_token: e.target.value }))
                            }
                            placeholder={t('settings.chVerifyToken')}
                            className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                          />
                        </div>
                        <FeishuApprovalNotifyFields
                          channelId={ch.id}
                          token={token}
                          draft={chCfgDraft}
                          onChangeField={(k, v) => setChCfgDraft((p) => ({ ...p, [k]: v }))}
                          onSaveBeforeTest={() => saveChannelConfig(ch, false)}
                          onNotice={onNotice}
                          onError={onError}
                          saving={savingChId === ch.id}
                        />
                      </div>
                    )}

                    {(ch.kind === 'wecom' || ch.kind === 'wecom_kf') && (
                      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                        <input
                          autoComplete="off"
                          value={chCfgDraft.corp_id ?? ''}
                          onChange={(e) => setChCfgDraft((p) => ({ ...p, corp_id: e.target.value }))}
                          placeholder={t('settings.chCorpId')}
                          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                        />
                        <input
                          type="password"
                          autoComplete="new-password"
                          value={chCfgDraft.app_secret ?? ''}
                          onChange={(e) => setChCfgDraft((p) => ({ ...p, app_secret: e.target.value }))}
                          placeholder={t('settings.chAppSecret')}
                          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                        />
                        {ch.kind === 'wecom' ? (
                          <>
                            <input
                              autoComplete="off"
                              value={chCfgDraft.agent_id ?? ''}
                              onChange={(e) => setChCfgDraft((p) => ({ ...p, agent_id: e.target.value }))}
                              placeholder={t('settings.chAgentId')}
                              className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                            />
                            <input
                              autoComplete="off"
                              value={chCfgDraft.bot_id ?? ''}
                              onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_id: e.target.value }))}
                              placeholder={t('settings.chBotId')}
                              className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                            />
                            <input
                              type="password"
                              autoComplete="new-password"
                              value={chCfgDraft.bot_secret ?? ''}
                              onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_secret: e.target.value }))}
                              placeholder={t('settings.chBotSecret')}
                              className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                            />
                            <input
                              autoComplete="off"
                              value={chCfgDraft.bot_name ?? ''}
                              onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_name: e.target.value }))}
                              placeholder={t('settings.chBotName')}
                              className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                            />
                          </>
                        ) : (
                          <input
                            autoComplete="off"
                            value={chCfgDraft.open_kf_id ?? ''}
                            onChange={(e) => setChCfgDraft((p) => ({ ...p, open_kf_id: e.target.value }))}
                            placeholder={t('settings.chOpenKfId')}
                            className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                          />
                        )}
                        <input
                          autoComplete="off"
                          value={chCfgDraft.token ?? ''}
                          onChange={(e) => setChCfgDraft((p) => ({ ...p, token: e.target.value }))}
                          placeholder={t('settings.chToken')}
                          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                        />
                        <input
                          type="password"
                          autoComplete="new-password"
                          value={chCfgDraft.encoding_aes_key ?? ''}
                          onChange={(e) => setChCfgDraft((p) => ({ ...p, encoding_aes_key: e.target.value }))}
                          placeholder={t('settings.chEncodingAesKey')}
                          className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                        />
                      </div>
                    )}

                    <div className="flex justify-end gap-2">
                      <button
                        type="button"
                        onClick={() => setEditingChannelId(null)}
                        className="cursor-pointer rounded-lg border border-[var(--border)] px-3 py-1.5 text-xs text-[var(--muted-foreground)] hover:bg-[var(--card)]"
                      >
                        {t('common.cancel')}
                      </button>
                      <button
                        type="button"
                        disabled={savingChId === ch.id || (ch.kind === 'qiyu' && !chCfgDraft.app_secret?.trim() && !chCfgDraft.verification_token?.trim())}
                        onClick={() => void saveChannelConfig(ch, true)}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[var(--btn-primary)] px-3 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
                      >
                        <Save className="h-3 w-3" />
                        {t('settings.chSaveConfig')}
                      </button>
                    </div>
                  </div>
                )}
                {simResult?.channelId === ch.id && (
                  <div className="mt-2 rounded-lg bg-[var(--secondary)] p-2.5 text-xs text-[var(--muted-foreground)]">
                    <span className="font-medium text-[var(--primary)]">
                      {t('settings.chSimReplyLabel')}
                    </span>
                    {simResult.reply}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      </section>

      {/* Skill-Group Routing & WeCom/Feishu Auto-Dispatch */}
      <SettingsSkillGroupsPanel
        token={token}
        isAdmin={isAdmin}
        skillGroups={skillGroups}
        onRefresh={onRefresh}
        onNotice={onNotice}
      />
    </>
  )
}
