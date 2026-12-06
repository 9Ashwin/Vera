import { useCallback, useEffect, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router-dom'
import {
  Activity,
  ArrowUpRight,
  Bot,
  ChevronDown,
  ChevronRight,
  Compass,
  Globe,
  MessageCircle,
  Play,
  Plug,
  Save,
  Search,
  Settings2,
  ShieldCheck,
  Sliders,
  Terminal,
  Users,
  Zap,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { AgentProfilesPanel } from '@/components/AgentProfilesPanel'
import { TeamMembersPanel } from '@/components/TeamMembersPanel'
import { SecurityAuditPanel } from '@/components/SecurityAuditPanel'
import { SettingsPolicyPanel } from '@/components/settings/SettingsPolicyPanel'
import { SettingsChannelsPanel } from '@/components/settings/SettingsChannelsPanel'
import { SettingsToolsPanel } from '@/components/settings/SettingsToolsPanel'
import { SettingsDeveloperPanel } from '@/components/settings/SettingsDeveloperPanel'
import { useI18n } from '@/i18n'
import { useDeskPreferences } from '@/lib/prefs'
import {
  FloatingToast,
  Kbd,
  SettingsGroup,
  SettingsRow,
  Switch,
  cn,
  formatTime,
} from '@vera/ui'
import type {
  APIToolGroup,
  AutomationRule,
  ChannelRecord,
  MCPServerConfig,
  OperatorLoginResponse,
  Principal,
  SkillGroup,
  WorkspaceSettings,
} from '@/lib/types'

type SettingsTab =
  | 'general'
  | 'members'
  | 'security'
  | 'policy'
  | 'agents'
  | 'channels'
  | 'tools'
  | 'automations'
  | 'developer'

export function DeskSettingsPage() {
  const { token, operator, openOnboarding, openVisitorPreview, onTokenRotated } = useOutletContext<{
    token: string
    operator: Principal | null
    openOnboarding?: () => void
    openVisitorPreview?: () => void
    onTokenRotated?: (pair: OperatorLoginResponse) => void
  }>()
  const [searchParams, setSearchParams] = useSearchParams()
  const { locale, setLocale, t } = useI18n()
  const { prefs, updatePref } = useDeskPreferences()
  const isAdmin = operator?.role === 'owner' || operator?.role === 'admin'

  const validTabs: SettingsTab[] = ['general', 'members', 'security', 'policy', 'agents', 'channels', 'tools', 'automations', 'developer']
  const queryTab = searchParams.get('tab') as SettingsTab | null
  const [tab, setTabState] = useState<SettingsTab>(() =>
    queryTab && validTabs.includes(queryTab) ? queryTab : 'general',
  )
  const setTab = (next: SettingsTab) => {
    setTabState(next)
    setSearchParams(next === 'general' ? {} : { tab: next }, { replace: true })
  }
  useEffect(() => {
    if (queryTab && validTabs.includes(queryTab) && queryTab !== tab) {
      setTabState(queryTab)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [queryTab])

  const [settings, setSettings] = useState<WorkspaceSettings | null>(null)
  const [apiKeyInput, setApiKeyInput] = useState('')
  const [promptsText, setPromptsText] = useState('')
  const [channels, setChannels] = useState<ChannelRecord[]>([])
  const [automations, setAutomations] = useState<AutomationRule[]>([])
  const [apiToolGroups, setApiToolGroups] = useState<APIToolGroup[]>([])
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [settingsSearch, setSettingsSearch] = useState('')
  const [devGroupOpen, setDevGroupOpen] = useState(false)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [runningRuleId, setRunningRuleId] = useState<string | null>(null)
  const showDevGroup =
    devGroupOpen ||
    Boolean(settingsSearch.trim()) ||
    tab === 'tools' ||
    tab === 'automations' ||
    tab === 'developer'

  const refreshAll = useCallback(async () => {
    if (!token) return
    const [setRes, chList, autoList, tgList, sgList] = await Promise.all([
      deskApi.getSettings(token),
      deskApi.listChannels(token),
      deskApi.listAutomations(token),
      deskApi.listAPIToolGroups(token).catch(() => [] as APIToolGroup[]),
      deskApi.listSkillGroups(token).catch(() => [] as SkillGroup[]),
    ])
    setSettings(setRes.settings)
    setPromptsText((setRes.settings.quick_prompts ?? []).join('\n'))
    setChannels(chList)
    setAutomations(autoList)
    setApiToolGroups(tgList)
    setSkillGroups(sgList)
  }, [token])

  useEffect(() => {
    void refreshAll()
  }, [refreshAll])

  const handleSaveSettings = async (overrideServers?: MCPServerConfig[]) => {
    if (!token || !settings || saving) return
    setSaving(true)
    setErrorMsg(null)
    try {
      const quickPrompts = promptsText
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean)
      const res = await deskApi.updateSettings(token, {
        brand_name: settings.brand_name,
        primary_color: settings.primary_color,
        welcome_message: settings.welcome_message,
        quick_prompts: quickPrompts,
        refund_auto_limit_cny: settings.refund_auto_limit_cny,
        system_prompt: settings.system_prompt,
        primary_model: settings.primary_model,
        vision_model: settings.vision_model,
        embedding_model: settings.embedding_model,
        llm_base_url: settings.llm_base_url,
        llm_api_key: apiKeyInput.trim() || undefined,
        widget_enabled: settings.widget_enabled,
        widget_position: settings.widget_position,
        bot_avatar_url: settings.bot_avatar_url || 'preset:bot-indigo',
        mcp_servers: overrideServers ?? settings.mcp_servers ?? [],
        memory_mode: settings.memory_mode ?? 'auto',
        memory_extract_delay_seconds: settings.memory_extract_delay_seconds ?? 60,
        memory_vector_recall: settings.memory_vector_recall ?? true,
        memory_instructions: settings.memory_instructions ?? '',
        pii_masking_enabled: settings.pii_masking_enabled ?? true,
        sensitive_words: settings.sensitive_words ?? [],
        approval_timeout_minutes: settings.approval_timeout_minutes ?? 60,
        semantic_cache_enabled: settings.semantic_cache_enabled ?? false,
        daily_token_quota: settings.daily_token_quota ?? 0,
        visitor_daily_turn_quota: settings.visitor_daily_turn_quota ?? 0,
      })
      setSettings(res.settings)
      setApiKeyInput('')
      setNotice(t('settings.savedNotice'))
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('settings.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  const handleToggleAutomation = async (rule: AutomationRule) => {
    if (!token) return
    await deskApi.toggleAutomation(token, rule.id, !rule.enabled)
    await refreshAll()
  }

  const handleRunAutomationNow = async (rule: AutomationRule) => {
    if (!token) return
    setRunningRuleId(rule.id)
    try {
      const updated = await deskApi.runAutomationNow(token, rule.id)
      setAutomations((prev) => prev.map((r) => (r.id === updated.id ? updated : r)))
      setNotice(t('settings.autoRunNotice', { name: rule.name, summary: updated.last_summary }))
    } finally {
      setRunningRuleId(null)
    }
  }

  const normalizedSettingsSearch = settingsSearch.trim().toLowerCase()
  const matchesSearch = (label: string, keywords: string) => {
    if (!normalizedSettingsSearch) return true
    return (
      label.toLowerCase().includes(normalizedSettingsSearch) ||
      keywords.toLowerCase().includes(normalizedSettingsSearch)
    )
  }

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--card)] md:flex-row">
      {/* Calm Left Settings Navigation (Categorized Sidebar + Live Search) */}
      <aside className="flex w-full shrink-0 flex-col border-b border-[var(--border)] bg-[var(--sidebar)] px-3 py-3 md:w-[236px] md:border-r md:border-b-0 md:py-5">
        <h1 className="px-3 text-[15px] font-semibold tracking-tight text-[var(--foreground)]">{t('settings.title')}</h1>

        <div className="relative mt-2.5 hidden px-1 md:block">
          <Search className="pointer-events-none absolute top-2 left-3.5 h-3.5 w-3.5 text-[var(--muted-foreground)]" />
          <input
            value={settingsSearch}
            onChange={(e) => setSettingsSearch(e.target.value)}
            placeholder={t('settings.searchPlaceholder')}
            className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] py-1.5 pr-2.5 pl-8 text-xs text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
          />
        </div>

        <div className="mt-2.5 flex gap-2 overflow-x-auto pb-1 md:mt-4 md:block md:space-y-5 md:overflow-visible md:pb-0">
          <div className="flex shrink-0 items-center gap-1 md:block">
            <div className="mb-1.5 hidden px-3 text-[11px] font-medium text-[var(--muted-foreground)] md:block">
              {t('settings.groupPrefs')}
            </div>
            <nav className="flex gap-1 md:block md:space-y-0.5">
              {[
                { id: 'general' as const, label: t('settings.tabGeneral'), icon: Settings2, kw: 'language locale minimap density shortcuts guide visitor 语言 密度 快捷键 引导 访客端' },
                { id: 'members' as const, label: t('settings.tabMembers'), icon: Users, kw: 'team members roles invite owner admin operator viewer 团队 成员 角色 权限 邀请' },
                { id: 'security' as const, label: t('settings.tabSecurity'), icon: ShieldCheck, kw: 'password api key audit log security 密码 密钥 审计 安全' },
              ]
                .filter((item) => matchesSearch(item.label, item.kw))
                .map((item) => {
                  const Icon = item.icon
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => setTab(item.id)}
                      className={cn(
                        'flex shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] whitespace-nowrap transition-[background-color,color,box-shadow] md:w-full',
                        tab === item.id
                          ? 'bg-[var(--card)] font-semibold text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]'
                          : 'font-medium text-[var(--muted-foreground)] hover:bg-slate-900/[0.04] hover:text-[var(--foreground)]',
                      )}
                    >
                      <Icon className={cn('h-4 w-4', tab === item.id ? 'text-[var(--primary)]' : 'text-[var(--muted-foreground)]')} />
                      {item.label}
                    </button>
                  )
                })}
            </nav>
          </div>

          <div className="flex shrink-0 items-center gap-1 md:block">
            <div className="mb-1.5 hidden px-3 text-[11px] font-medium text-[var(--muted-foreground)] md:block">
              {t('settings.groupWorkspace')}
            </div>
            <nav className="flex gap-1 md:block md:space-y-0.5">
              {[
                { id: 'policy' as const, label: t('settings.tabPolicy'), icon: Sliders, kw: 'model llm prompt refund 模型 退款 提示词' },
                { id: 'channels' as const, label: t('settings.tabChannels'), icon: Globe, kw: 'channel widget wecom feishu 渠道 挂件 飞书 企微' },
                ...(isAdmin
                  ? [{ id: 'agents' as const, label: t('settings.tabAgents'), icon: Bot, kw: 'agent profile persona tools handoff 智能体 人设 工具白名单' }]
                  : []),
              ]
                .filter((item) => matchesSearch(item.label, item.kw))
                .map((item) => {
                  const Icon = item.icon
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => setTab(item.id)}
                      className={cn(
                        'flex shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] whitespace-nowrap transition-[background-color,color,box-shadow] md:w-full',
                        tab === item.id
                          ? 'bg-[var(--card)] font-semibold text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]'
                          : 'font-medium text-[var(--muted-foreground)] hover:bg-slate-900/[0.04] hover:text-[var(--foreground)]',
                      )}
                    >
                      <Icon className={cn('h-4 w-4', tab === item.id ? 'text-[var(--primary)]' : 'text-[var(--muted-foreground)]')} />
                      {item.label}
                    </button>
                  )
                })}
            </nav>
          </div>

          {isAdmin && (
            <div className="flex shrink-0 items-center gap-1 md:block">
              <button
                type="button"
                aria-expanded={showDevGroup}
                onClick={() => setDevGroupOpen((v) => !v)}
                className="mb-1.5 flex w-full cursor-pointer items-center justify-between gap-1.5 rounded-md px-3 py-1 text-[11px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-slate-900/[0.04] hover:text-[var(--foreground)]"
              >
                <span className="flex items-center gap-1 whitespace-nowrap">
                  {showDevGroup ? (
                    <ChevronDown className="h-3 w-3 shrink-0" />
                  ) : (
                    <ChevronRight className="h-3 w-3 shrink-0" />
                  )}
                  {t('settings.groupDeveloper')}
                </span>
                <span className="font-mono text-[10px] opacity-75">3</span>
              </button>
              {showDevGroup && (
                <nav className="flex gap-1 md:block md:space-y-0.5">
                  {[
                    { id: 'tools' as const, label: t('settings.tabTools'), icon: Plug, kw: 'api mcp tool hmac webhook 外部工具 调试' },
                    { id: 'automations' as const, label: t('settings.tabAutomations'), icon: Zap, kw: 'automation care cron sla 巡检 定时' },
                    { id: 'developer' as const, label: t('settings.tabDeveloper'), icon: Terminal, kw: 'adk a2a agent card runtime outbox models protocol protocol dev 开发者 协议 运行态' },
                  ]
                    .filter((item) => matchesSearch(item.label, item.kw))
                    .map((item) => {
                      const Icon = item.icon
                      return (
                        <button
                          key={item.id}
                          type="button"
                          onClick={() => setTab(item.id)}
                          className={cn(
                            'flex shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] whitespace-nowrap transition-[background-color,color,box-shadow] md:w-full',
                            tab === item.id
                              ? 'bg-[var(--card)] font-semibold text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]'
                              : 'font-medium text-[var(--muted-foreground)] hover:bg-slate-900/[0.04] hover:text-[var(--foreground)]',
                          )}
                        >
                          <Icon className={cn('h-4 w-4', tab === item.id ? 'text-[var(--primary)]' : 'text-[var(--muted-foreground)]')} />
                          {item.label}
                        </button>
                      )
                    })}
                </nav>
              )}
            </div>
          )}
        </div>
      </aside>

      {/* Pure White Editorial Settings Canvas */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[var(--card)]">
        <FloatingToast
          message={errorMsg || notice}
          tone={errorMsg ? 'error' : 'default'}
          onClose={() => {
            setNotice(null)
            setErrorMsg(null)
          }}
        />

        <div className="flex-1 overflow-y-auto px-4 py-6 sm:px-10 sm:py-8">
          <div className="mx-auto max-w-[760px]">
            {/* Page Heading + Single Primary Action */}
            <div className="flex items-center justify-between border-b border-[var(--border)] pb-5">
              <div>
                <h2 className="text-lg font-semibold tracking-tight text-[var(--foreground)]">
                  {tab === 'general'
                    ? t('settings.tabGeneral')
                    : tab === 'members'
                      ? t('settings.tabMembers')
                      : tab === 'security'
                        ? t('settings.tabSecurity')
                        : tab === 'policy'
                          ? t('settings.headingPolicy')
                          : tab === 'agents'
                            ? t('settings.headingAgents')
                            : tab === 'channels'
                              ? t('settings.headingChannels')
                              : tab === 'tools'
                                ? t('settings.headingTools')
                                : tab === 'automations'
                                  ? t('settings.headingAutomations')
                                  : t('settings.headingDeveloper')}
                </h2>
              </div>
              {isAdmin && (tab === 'policy' || tab === 'channels') && (
                <button
                  type="button"
                  disabled={saving || !settings}
                  onClick={() => void handleSaveSettings()}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#0F172A] px-3.5 py-1.5 text-[13px] font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-40"
                >
                  <Save className="h-3.5 w-3.5" />
                  {saving ? t('settings.saving') : t('settings.save')}
                </button>
              )}
            </div>

            <div className="divide-y divide-[rgba(16,27,30,0.09)]">
              {/* TAB 0: General & UI Preferences */}
              {tab === 'general' && (
                <>
                  <section className="py-6">
                    <SettingsGroup>
                      <SettingsRow
                        title={t('settings.language')}
                        description={t('settings.languageDesc')}
                        control={
                          <div className="inline-flex items-center gap-0.5 rounded-lg bg-[#EEF1F4] p-0.5">
                            {(
                              [
                                { id: 'zh', label: '简体中文' },
                                { id: 'en', label: 'English' },
                              ] as const
                            ).map((opt) => (
                              <button
                                key={opt.id}
                                type="button"
                                onClick={() => setLocale(opt.id)}
                                className={cn(
                                  'rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors',
                                  locale === opt.id
                                    ? 'bg-[var(--card)] text-[#101B1E] shadow-2xs'
                                    : 'text-[#4A5A60] hover:text-[#101B1E]',
                                )}
                              >
                                {opt.label}
                              </button>
                            ))}
                          </div>
                        }
                      />
                      <SettingsRow
                        title={t('settings.minimap')}
                        description={t('settings.minimapDesc')}
                        control={
                          <Switch
                            checked={prefs.showTimelineMinimap}
                            onCheckedChange={(v) => updatePref('showTimelineMinimap', v)}
                            aria-label={t('settings.minimap')}
                          />
                        }
                      />
                      <SettingsRow
                        title={t('settings.defaultInspector')}
                        description={t('settings.defaultInspectorDesc')}
                        control={
                          <Switch
                            checked={prefs.defaultInspectorOpen}
                            onCheckedChange={(v) => updatePref('defaultInspectorOpen', v)}
                            ariaLabel={t('settings.defaultInspector')}
                          />
                        }
                      />
                      <SettingsRow
                        title={t('settings.density')}
                        description={t('settings.densityDesc')}
                        control={
                          <div className="inline-flex items-center gap-0.5 rounded-lg bg-[#EEF1F4] p-0.5">
                            {(
                              [
                                { id: 'comfortable', label: t('settings.densityComfortable') },
                                { id: 'compact', label: t('settings.densityCompact') },
                              ] as const
                            ).map((opt) => (
                              <button
                                key={opt.id}
                                type="button"
                                onClick={() => updatePref('density', opt.id)}
                                className={cn(
                                  'rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors',
                                  prefs.density === opt.id
                                    ? 'bg-[var(--card)] text-[#101B1E] shadow-2xs'
                                    : 'text-[#4A5A60] hover:text-[#101B1E]',
                                )}
                              >
                                {opt.label}
                              </button>
                            ))}
                          </div>
                        }
                      />
                    </SettingsGroup>
                  </section>

                  <section className="py-6">
                    <div className="mb-3">
                      <h3 className="text-xs font-semibold text-[var(--foreground)]">
                        {t('settings.shortcutsTitle')}
                      </h3>
                      <p className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                        {t('settings.shortcutsDesc')}
                      </p>
                    </div>
                    <SettingsGroup>
                      <SettingsRow
                        title={t('settings.shortcutCmdTitle')}
                        description={t('settings.shortcutCmdDesc')}
                        control={<Kbd>⌘K</Kbd>}
                      />
                      <SettingsRow
                        title={t('settings.shortcutInspectorTitle')}
                        description={t('settings.shortcutInspectorDesc')}
                        control={<Kbd>⌘.</Kbd>}
                      />
                      <SettingsRow
                        title={t('settings.shortcutSendTitle')}
                        description={t('settings.shortcutSendDesc')}
                        control={<Kbd>⌘↵</Kbd>}
                      />
                      <SettingsRow
                        title={t('settings.shortcutEscTitle')}
                        description={t('settings.shortcutEscDesc')}
                        control={<Kbd>Esc</Kbd>}
                      />
                    </SettingsGroup>
                  </section>

                  <section className="py-6">
                    <div className="mb-3">
                      <h3 className="text-xs font-semibold text-[var(--foreground)]">
                        {t('settings.quickActionsTitle')}
                      </h3>
                      <p className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                        {t('settings.quickActionsDesc')}
                      </p>
                    </div>
                    <SettingsGroup>
                      <SettingsRow
                        title={t('onboarding.title')}
                        description={t('settings.reopenGuideDesc')}
                        control={
                          <button
                            type="button"
                            onClick={() => openOnboarding?.()}
                            className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                          >
                            <Compass className="h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                            {t('settings.reopenGuideBtn')}
                          </button>
                        }
                      />
                      <SettingsRow
                        title={t('layout.visitorPreviewTitle')}
                        description={t('settings.openVisitorPreviewDesc')}
                        control={
                          <button
                            type="button"
                            onClick={() => openVisitorPreview?.()}
                            className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition-colors hover:bg-[var(--secondary)]"
                          >
                            <MessageCircle className="h-3.5 w-3.5 text-[var(--primary)]" />
                            {t('layout.visitorPreviewBtn')}
                          </button>
                        }
                      />
                      <SettingsRow
                        title={t('settings.runtimeModelsTitle')}
                        description={t('settings.runtimeModelsDesc')}
                        control={
                          <Link
                            to="/desk/runtime?tab=models"
                            className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-3 py-1.5 text-xs font-medium text-[var(--primary)] transition-colors hover:bg-[#DBEAFE]"
                          >
                            <Activity className="h-3.5 w-3.5" />
                            {t('settings.openRuntime')}
                            <ArrowUpRight className="h-3.5 w-3.5" />
                          </Link>
                        }
                      />
                    </SettingsGroup>
                  </section>
                </>
              )}

              {/* TAB: Team Members & Invitations */}
              {tab === 'members' && (
                <section className="py-6">
                  <TeamMembersPanel
                    token={token}
                    operator={operator}
                    onNotice={(msg) => {
                      setErrorMsg(null)
                      setNotice(msg)
                    }}
                    onError={(msg) => {
                      setNotice(null)
                      setErrorMsg(msg)
                    }}
                  />
                </section>
              )}

              {/* TAB: Security, Password, API Keys & Audit Logs */}
              {tab === 'security' && (
                <section className="py-6">
                  <SecurityAuditPanel
                    token={token}
                    operator={operator}
                    onTokenRotated={onTokenRotated}
                    onNotice={(msg) => {
                      setErrorMsg(null)
                      setNotice(msg)
                    }}
                    onError={(msg) => {
                      setNotice(null)
                      setErrorMsg(msg)
                    }}
                  />
                </section>
              )}

              {/* TAB 1: Model & Support Policy */}
              {tab === 'policy' && settings && (
                <SettingsPolicyPanel
                  token={token}
                  settings={settings}
                  onChange={setSettings}
                  apiKeyInput={apiKeyInput}
                  onChangeApiKeyInput={setApiKeyInput}
                />
              )}

              {/* TAB 2: Embed Widget & Multi-Channel */}
              {tab === 'channels' && settings && (
                <SettingsChannelsPanel
                  token={token}
                  isAdmin={isAdmin}
                  settings={settings}
                  onChangeSettings={setSettings}
                  promptsText={promptsText}
                  onChangePromptsText={setPromptsText}
                  channels={channels}
                  skillGroups={skillGroups}
                  onRefresh={refreshAll}
                  onNotice={setNotice}
                  onError={setErrorMsg}
                />
              )}

              {/* TAB 3: External Business Tool Connectors */}
              {tab === 'tools' && settings && (
                <SettingsToolsPanel
                  token={token}
                  isAdmin={isAdmin}
                  settings={settings}
                  apiToolGroups={apiToolGroups}
                  onSaveSettings={handleSaveSettings}
                  onRefresh={refreshAll}
                  onNotice={(msg) => {
                    setErrorMsg(null)
                    setNotice(msg)
                  }}
                  onError={(msg) => {
                    setNotice(null)
                    setErrorMsg(msg)
                  }}
                />
              )}

              {/* TAB 1.5: Declarative Agent Profiles */}
              {tab === 'agents' && (
                <AgentProfilesPanel
                  token={token}
                  isAdmin={isAdmin}
                  onNotice={(m) => {
                    setErrorMsg(null)
                    setNotice(m)
                  }}
                  onError={(m) => {
                    setNotice(null)
                    setErrorMsg(m)
                  }}
                />
              )}

              {/* TAB 4: Scheduled Automations */}
              {tab === 'automations' && isAdmin && (
                <section className="py-6">
                  <div className="mb-4">
                    <h3 className="text-sm font-medium text-[var(--foreground)]">{t('settings.autoTitle')}</h3>
                    <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.autoDesc')}</p>
                  </div>

                  <SettingsGroup>
                    {automations.map((rule) => (
                      <SettingsRow
                        key={rule.id}
                        title={rule.name}
                        description={
                          rule.last_summary
                            ? t('settings.autoLastRun', {
                                schedule: rule.schedule_label,
                                time: rule.last_run_at ? formatTime(rule.last_run_at) : t('common.justNow'),
                                summary: rule.last_summary,
                              })
                            : t('settings.autoNeverRun', { schedule: rule.schedule_label })
                        }
                        control={
                          <div className="flex items-center gap-3">
                            <button
                              type="button"
                              disabled={runningRuleId === rule.id}
                              onClick={() => void handleRunAutomationNow(rule)}
                              className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 shadow-2xs transition hover:bg-[var(--secondary)] active:scale-[0.97] disabled:opacity-40"
                            >
                              <Play className="h-3 w-3" />
                              {runningRuleId === rule.id
                                ? t('settings.autoRunning')
                                : t('settings.autoRunNow')}
                            </button>
                            {isAdmin && (
                              <Switch
                                checked={rule.enabled}
                                onCheckedChange={() => void handleToggleAutomation(rule)}
                                ariaLabel={t('settings.autoToggleAria', { name: rule.name })}
                              />
                            )}
                          </div>
                        }
                      />
                    ))}
                  </SettingsGroup>
                </section>
              )}

              {/* TAB 5: Developer & ADK Protocol */}
              {tab === 'developer' && isAdmin && <SettingsDeveloperPanel token={token} />}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
