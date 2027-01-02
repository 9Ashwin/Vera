import { useCallback, useEffect, useState } from 'react'
import { Check, Copy, Eye, Plus, RefreshCw, Shield, Trash2, X } from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { formatSkillGroupLabel } from '@/lib/labels'
import type {
  AgentProfile,
  EmbedChannelRecord,
  EmbedWidgetPosition,
  SkillGroup,
} from '@/lib/types'
import { cn } from '@/components/ui'

interface Props {
  token: string
  isAdmin: boolean
  visitorAppUrl?: string
  onToast?: (message: string, tone?: 'default' | 'error') => void
}

export function EmbedChannelsPanel({ token, isAdmin, visitorAppUrl, onToast }: Props) {
  const { locale, t } = useI18n()
  const [channels, setChannels] = useState<EmbedChannelRecord[]>([])
  const [profiles, setProfiles] = useState<AgentProfile[]>([])
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [creating, setCreating] = useState(false)
  const [copiedId, setCopiedId] = useState<string | null>(null)
  const [previewCh, setPreviewCh] = useState<{ channel: EmbedChannelRecord; sessionToken: string } | null>(null)

  const [name, setName] = useState('')
  const [originsText, setOriginsText] = useState(() =>
    typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:5173',
  )
  const [agentProfileId, setAgentProfileId] = useState('')
  const [skillGroupSlug, setSkillGroupSlug] = useState('general')
  const [position, setPosition] = useState<EmbedWidgetPosition>('bottom-right')
  const [rateMin, setRateMin] = useState(30)
  const [rateDay, setRateDay] = useState(10000)
  const [welcomeMsg, setWelcomeMsg] = useState('')
  const [webhookUrl, setWebhookUrl] = useState('')
  const [webhookSecret, setWebhookSecret] = useState('')

  const loadAll = useCallback(async () => {
    if (!token) return
    const [chs, profs, groups] = await Promise.all([
      deskApi.listEmbedChannels(token).catch(() => [] as EmbedChannelRecord[]),
      deskApi.listAgentProfiles(token).then((r) => r.profiles).catch(() => [] as AgentProfile[]),
      deskApi.listSkillGroups(token).catch(() => [] as SkillGroup[]),
    ])
    setChannels(chs)
    setProfiles(profs)
    setSkillGroups(groups)
  }, [token])

  useEffect(() => {
    void loadAll()
  }, [loadAll])

  const appOrigin =
    visitorAppUrl ||
    (typeof window !== 'undefined' ? window.location.origin : 'https://vera.example.com')

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    const allowedOrigins = originsText
      .split(/[\n,]+/)
      .map((s) => s.trim())
      .filter(Boolean)
    setCreating(true)
    try {
      await deskApi.createEmbedChannel(token, {
        name: name.trim(),
        allowed_origins: allowedOrigins,
        agent_profile_id: agentProfileId || undefined,
        default_skill_group_slug: skillGroupSlug || 'general',
        widget_position: position,
        rate_limit_per_minute: rateMin,
        rate_limit_per_day: rateDay,
        welcome_message: welcomeMsg.trim(),
        webhook_url: webhookUrl.trim(),
        webhook_secret: webhookSecret.trim(),
      })
      setName('')
      setWelcomeMsg('')
      setWebhookUrl('')
      setWebhookSecret('')
      await loadAll()
    } catch (err: unknown) {
      onToast?.(err instanceof Error ? err.message : t('common.save'), 'error')
    } finally {
      setCreating(false)
    }
  }

  const handleCopySnippet = async (ch: EmbedChannelRecord, mode: 'secure' | 'static') => {
    const snippet =
      mode === 'secure'
        ? `<script\n  src="${appOrigin}/vera-widget.js"\n  data-channel="${ch.id}"\n  data-token-endpoint="https://YOUR_BACKEND/vera/embed-token"\n  data-position="${ch.widget_position}"\n  data-primary-color="${ch.primary_color}"\n  defer\n></script>`
        : `<script\n  src="${appOrigin}/vera-widget.js"\n  data-channel="${ch.id}"\n  data-token="${ch.publish_token}"\n  data-position="${ch.widget_position}"\n  data-primary-color="${ch.primary_color}"\n  defer\n></script>`
    try {
      await navigator.clipboard.writeText(snippet)
      setCopiedId(`${ch.id}:${mode}`)
      setTimeout(() => setCopiedId(null), 1800)
      onToast?.(t('embed.snippetCopied'))
    } catch {
      // ignore clipboard errors
    }
  }

  const handleRotateToken = async (ch: EmbedChannelRecord) => {
    try {
      await deskApi.rotateEmbedChannelToken(token, ch.id)
      onToast?.(t('embed.rotateConfirmHint'))
      await loadAll()
    } catch (err: unknown) {
      onToast?.(err instanceof Error ? err.message : t('common.save'), 'error')
    }
  }

  const handlePreview = async (ch: EmbedChannelRecord) => {
    try {
      const res = await deskApi.issueEmbedPreviewToken(token, ch.id)
      setPreviewCh({ channel: ch, sessionToken: res.session_token })
    } catch (err: unknown) {
      onToast?.(err instanceof Error ? err.message : t('embed.loadFailed'), 'error')
    }
  }

  return (
    <section className="py-6">
      <div className="flex items-start gap-2.5">
        <Shield className="mt-0.5 h-4 w-4 shrink-0 text-[var(--primary)]" />
        <div>
          <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('embed.title')}</h2>
          <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('embed.desc')}</p>
        </div>
      </div>

      {isAdmin && (
        <form onSubmit={(e) => void handleCreate(e)} className="mt-4 space-y-3 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-4">
          <div className="grid gap-3 sm:grid-cols-3">
            <div>
              <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldName')}
              </label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={t('embed.fieldNamePlaceholder')}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldProfile')}
              </label>
              <select
                value={agentProfileId}
                onChange={(e) => setAgentProfileId(e.target.value)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              >
                <option value="">{t('embed.profileAuto')}</option>
                {profiles.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name} ({formatSkillGroupLabel(p.skill_group_slug, locale)})
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldSkillGroup')}
              </label>
              <select
                value={skillGroupSlug}
                onChange={(e) => setSkillGroupSlug(e.target.value)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              >
                {skillGroups.length === 0 ? (
                  <option value="general">{formatSkillGroupLabel('general', locale)}</option>
                ) : (
                  skillGroups.map((g) => (
                    <option key={g.slug} value={g.slug}>
                      {g.name}
                    </option>
                  ))
                )}
              </select>
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldOrigins')}
              </label>
              <textarea
                rows={2}
                value={originsText}
                onChange={(e) => setOriginsText(e.target.value)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 font-mono text-[11.5px] text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              />
              <p className="mt-1 text-[11px] text-[var(--muted-foreground)]">{t('embed.fieldOriginsHint')}</p>
            </div>
            <div>
              <label className="mb-1 block text-[11.5px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldWelcome')}
              </label>
              <textarea
                rows={2}
                value={welcomeMsg}
                onChange={(e) => setWelcomeMsg(e.target.value)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs text-[var(--foreground)] focus:border-[var(--ring)] focus:outline-none"
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-5">
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldPosition')}
              </label>
              <select
                value={position}
                onChange={(e) => setPosition(e.target.value as EmbedWidgetPosition)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2 py-1.5 text-xs text-[var(--foreground)]"
              >
                <option value="bottom-right">bottom-right</option>
                <option value="bottom-left">bottom-left</option>
                <option value="top-right">top-right</option>
                <option value="top-left">top-left</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldRateMin')}
              </label>
              <input
                type="number"
                min={1}
                max={1000}
                value={rateMin}
                onChange={(e) => setRateMin(Number(e.target.value) || 30)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)]"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldRateDay')}
              </label>
              <input
                type="number"
                min={10}
                max={1000000}
                value={rateDay}
                onChange={(e) => setRateDay(Number(e.target.value) || 10000)}
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)]"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldWebhookUrl')}
              </label>
              <input
                value={webhookUrl}
                onChange={(e) => setWebhookUrl(e.target.value)}
                placeholder="https://..."
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)]"
              />
            </div>
            <div>
              <label className="mb-1 block text-[11px] font-medium text-[var(--muted-foreground)]">
                {t('embed.fieldWebhookSecret')}
              </label>
              <input
                type="password"
                value={webhookSecret}
                onChange={(e) => setWebhookSecret(e.target.value)}
                placeholder="whsec_..."
                className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs text-[var(--foreground)]"
              />
            </div>
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={creating || !name.trim()}
              className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--btn-primary)] px-3.5 py-1.5 text-xs font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)] disabled:opacity-40"
            >
              <Plus className="h-3.5 w-3.5" />
              {t('embed.saveChannel')}
            </button>
          </div>
        </form>
      )}

      <div className="mt-4 divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
        {channels.length === 0 ? (
          <div className="py-8 text-center text-xs text-[var(--muted-foreground)]">{t('embed.empty')}</div>
        ) : (
          channels.map((ch) => (
            <div key={ch.id} className="space-y-2 p-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-xs font-semibold text-[var(--foreground)]">{ch.name}</span>
                  <span className="rounded-md bg-[var(--primary)]/10 px-2 py-0.5 text-[10.5px] font-medium text-[var(--primary)]">
                    {formatSkillGroupLabel(ch.default_skill_group_slug, locale)}
                  </span>
                  <span
                    className={cn(
                      'rounded-full px-2 py-0.5 text-[10.5px] font-medium',
                      ch.enabled
                        ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]'
                        : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                    )}
                  >
                    {ch.enabled ? t('common.enabled') : t('common.disabled')}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => void handlePreview(ch)}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 py-1 text-[11px] font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
                  >
                    <Eye className="h-3 w-3" />
                    {t('embed.previewBtn')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleCopySnippet(ch, 'secure')}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--primary)]/30 bg-[var(--primary)]/10 px-2 py-1 text-[11px] font-medium text-[var(--primary)] hover:bg-[var(--primary)]/15"
                  >
                    {copiedId === `${ch.id}:secure` ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                    {t('embed.copySecure')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleCopySnippet(ch, 'static')}
                    className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 py-1 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
                  >
                    {copiedId === `${ch.id}:static` ? <Check className="h-3 w-3" /> : <Copy className="h-3 w-3" />}
                    {t('embed.copyStatic')}
                  </button>
                  {isAdmin && (
                    <>
                      <button
                        type="button"
                        onClick={() => void handleRotateToken(ch)}
                        title={t('embed.rotateToken')}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] px-2 py-1 text-[11px] text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                      >
                        <RefreshCw className="h-3 w-3" />
                        {t('embed.rotateToken')}
                      </button>
                      <button
                        type="button"
                        onClick={async () => {
                          await deskApi.deleteEmbedChannel(token, ch.id)
                          await loadAll()
                        }}
                        className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </>
                  )}
                </div>
              </div>
              <div className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-[var(--muted-foreground)]">
                <span className="font-mono">
                  {t('embed.publishTokenLabel')}: {ch.publish_token.slice(0, 14)}...
                </span>
                <span>
                  {t('embed.originsLabel')}: {ch.allowed_origins.join(', ')}
                </span>
                <span>{t('embed.rateLabel', { perMin: ch.rate_limit_per_minute, perDay: ch.rate_limit_per_day })}</span>
              </div>
            </div>
          ))
        )}
      </div>

      {previewCh && (
        <div className="fixed right-5 bottom-5 z-50 flex h-[540px] w-[380px] max-w-[calc(100vw-2rem)] flex-col overflow-hidden rounded-2xl border border-[var(--border)] bg-[var(--card)] shadow-2xl">
          <div className="flex items-center justify-between border-b border-[var(--border)] px-3.5 py-2.5">
            <span className="truncate text-xs font-semibold text-[var(--foreground)]">
              {previewCh.channel.name} · {t('embed.previewBtn')}
            </span>
            <button
              type="button"
              onClick={() => setPreviewCh(null)}
              aria-label={t('embed.closePreview')}
              className="cursor-pointer rounded-lg p-1 text-[var(--muted-foreground)] hover:bg-[var(--accent)]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
          <iframe
            src={`/embed/${encodeURIComponent(previewCh.channel.id)}?token=${encodeURIComponent(previewCh.sessionToken)}`}
            title={previewCh.channel.name}
            className="h-full w-full flex-1 border-0"
          />
        </div>
      )}
    </section>
  )
}
