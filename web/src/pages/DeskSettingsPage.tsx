import { useCallback, useEffect, useState } from 'react'
import { Link, useOutletContext, useSearchParams } from 'react-router-dom'
import {
  Activity,
  ArrowUpRight,
  Bot,
  Camera,
  Compass,
  Globe,
  MessageCircle,
  Play,
  Plug,
  Plus,
  Save,
  Search,
  Send,
  Settings2,
  ShieldCheck,
  Sliders,
  Sparkles,
  Trash2,
  Users,
  Zap,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { AgentProfilesPanel } from '@/components/AgentProfilesPanel'
import { TeamMembersPanel } from '@/components/TeamMembersPanel'
import { SecurityAuditPanel } from '@/components/SecurityAuditPanel'
import { EmbedChannelsPanel } from '@/components/EmbedChannelsPanel'
import { useI18n } from '@/i18n'
import { useDeskPreferences } from '@/lib/prefs'
import {
  FloatingToast,
  Kbd,
  PRESET_AVATARS,
  SettingsGroup,
  SettingsRow,
  Switch,
  UserAvatar,
  cn,
  formatTime,
} from '@vera/ui'
import type {
  APIToolGroup,
  APIToolTestResult,
  AutomationRule,
  ChannelRecord,
  MCPServerConfig,
  OperatorLoginResponse,
  Principal,
  SensitiveWordRule,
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

const COLOR_SWATCHES = ['#4355E8', '#0F172A', '#0284C7', '#7C3AED', '#E11D48', '#D97706']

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
    { value: 'wechat_mp', label: t('settings.chWechatMp') },
    { value: 'webhook', label: t('settings.chWebhook') },
  ]

  const validTabs: SettingsTab[] = ['general', 'members', 'security', 'policy', 'agents', 'channels', 'tools', 'automations']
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
  const [newWordInput, setNewWordInput] = useState('')
  const [newWordAction, setNewWordAction] = useState<SensitiveWordRule['action']>('mask')

  const [channels, setChannels] = useState<ChannelRecord[]>([])
  const [automations, setAutomations] = useState<AutomationRule[]>([])
  const [apiToolGroups, setApiToolGroups] = useState<APIToolGroup[]>([])
  const [settingsSearch, setSettingsSearch] = useState('')
  const [tgName, setTgName] = useState('')
  const [tgBaseURL, setTgBaseURL] = useState('')
  const [tgAuthKind, setTgAuthKind] = useState<'none' | 'bearer' | 'hmac_sha256'>('hmac_sha256')
  const [tgSecret, setTgSecret] = useState('')
  const [tgPath, setTgPath] = useState('/healthz')
  const [tgMethod, setTgMethod] = useState<'GET' | 'POST'>('GET')
  const [tgDebugResult, setTgDebugResult] = useState<Record<string, APIToolTestResult>>({})
  const [tgTestingId, setTgTestingId] = useState<string | null>(null)

  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<string | null>(null)
  const [errorMsg, setErrorMsg] = useState<string | null>(null)
  const [modelProbe, setModelProbe] = useState<{ ok: boolean; message: string } | null>(null)
  const [testingModel, setTestingModel] = useState(false)

  // New Channel Form
  const [newChKind, setNewChKind] = useState<ChannelRecord['kind']>('feishu')
  const [newChName, setNewChName] = useState('')
  const [simResult, setSimResult] = useState<{ channelId: string; reply: string } | null>(null)
  const [simulatingId, setSimulatingId] = useState<string | null>(null)
  const [editingChannelId, setEditingChannelId] = useState<string | null>(null)
  const [chCfgDraft, setChCfgDraft] = useState<Record<string, string>>({})
  const [savingChId, setSavingChId] = useState<string | null>(null)

  // Skill Group Routing & IM Dispatch
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [editingSgSlug, setEditingSgSlug] = useState<string | null>(null)
  const [sgDraft, setSgDraft] = useState<{
    name: string
    description: string
    priority_weight: number
    keywords: string
    default_wecom_userid: string
    default_feishu_open_id: string
  }>({
    name: '',
    description: '',
    priority_weight: 10,
    keywords: '',
    default_wecom_userid: '',
    default_feishu_open_id: '',
  })
  const [savingSg, setSavingSg] = useState(false)

  // New External Tool Form
  const [newToolName, setNewToolName] = useState('')
  const [newToolEndpoint, setNewToolEndpoint] = useState('')
  const [newToolDesc, setNewToolDesc] = useState('')
  const [toolProbeMap, setToolProbeMap] = useState<Record<string, { ok: boolean; message: string }>>({})

  // Automation running state
  const [runningRuleId, setRunningRuleId] = useState<string | null>(null)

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

  const handleTestModel = async () => {
    if (!token || !settings) return
    setTestingModel(true)
    setModelProbe(null)
    try {
      const res = await deskApi.testModelConnection(token, {
        llm_base_url: settings.llm_base_url,
        llm_api_key: apiKeyInput.trim() || undefined,
        primary_model: settings.primary_model,
      })
      setModelProbe({ ok: res.ok, message: res.message })
    } catch (err: unknown) {
      setModelProbe({
        ok: false,
        message: err instanceof Error ? err.message : t('settings.testConnFailed'),
      })
    } finally {
      setTestingModel(false)
    }
  }

  const handleCreateChannel = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !newChName.trim()) return
    await deskApi.createChannel(token, { kind: newChKind, name: newChName.trim() })
    setNewChName('')
    setNotice(t('settings.chAddedNotice'))
    await refreshAll()
  }

  const openChannelEditor = (ch: ChannelRecord) => {
    if (editingChannelId === ch.id) {
      setEditingChannelId(null)
      return
    }
    const raw = (ch.config ?? {}) as Record<string, unknown>
    const str = (k: string) => (raw[k] !== undefined && raw[k] !== null ? String(raw[k]) : '')
    setChCfgDraft({
      mode: str('mode') || (ch.kind === 'feishu' || ch.kind === 'lark' ? 'websocket' : 'webhook'),
      output_mode: str('output_mode') || 'stream',
      session_mode: str('session_mode') || 'user',
      app_id: str('app_id'),
      app_secret: str('app_secret'),
      encrypt_key: str('encrypt_key'),
      verification_token: str('verification_token'),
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

  const handleSaveChannelConfig = async (ch: ChannelRecord) => {
    if (!token || savingChId) return
    setSavingChId(ch.id)
    try {
      const merged: Record<string, unknown> = { ...(ch.config ?? {}) }
      const keys = [
        'mode',
        'output_mode',
        'session_mode',
        'app_id',
        'app_secret',
        'encrypt_key',
        'verification_token',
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
      setEditingChannelId(null)
      setNotice(t('settings.chConfigSaved'))
      await refreshAll()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('settings.chSimFailed'))
    } finally {
      setSavingChId(null)
    }
  }

  const openSkillGroupEditor = (sg: SkillGroup) => {
    if (editingSgSlug === sg.slug) {
      setEditingSgSlug(null)
      return
    }
    setSgDraft({
      name: sg.name,
      description: sg.description,
      priority_weight: sg.priority_weight,
      keywords: (sg.auto_route_keywords ?? []).join(', '),
      default_wecom_userid: sg.default_wecom_userid ?? '',
      default_feishu_open_id: sg.default_feishu_open_id ?? '',
    })
    setEditingSgSlug(sg.slug)
  }

  const handleSaveSkillGroup = async (slug: string) => {
    if (!token || savingSg) return
    setSavingSg(true)
    try {
      const kws = sgDraft.keywords
        .split(/[,，\n]/)
        .map((s) => s.trim())
        .filter(Boolean)
      await deskApi.upsertSkillGroup(token, slug, {
        name: sgDraft.name.trim() || slug,
        description: sgDraft.description.trim(),
        priority_weight: Number(sgDraft.priority_weight) || 10,
        auto_route_keywords: kws,
        default_wecom_userid: sgDraft.default_wecom_userid.trim(),
        default_feishu_open_id: sgDraft.default_feishu_open_id.trim(),
      })
      setEditingSgSlug(null)
      setNotice(t('settings.sgSavedNotice'))
      await refreshAll()
    } finally {
      setSavingSg(false)
    }
  }

  const channelRuntimeBadge = (ch: ChannelRecord) => {
    const state = ch.runtime_status?.state ?? (ch.status === 'active' ? 'webhook' : 'stopped')
    switch (state) {
      case 'connected':
        return { label: t('settings.chStatusConnected'), dot: 'bg-emerald-500' }
      case 'connecting':
        return { label: t('settings.chStatusConnecting'), dot: 'bg-amber-500' }
      case 'standby':
        return { label: t('settings.chStatusStandby'), dot: 'bg-sky-500' }
      case 'error':
        return { label: t('settings.chStatusError'), dot: 'bg-rose-500' }
      case 'stopped':
        return { label: t('settings.chStatusStopped'), dot: 'bg-slate-400' }
      default:
        return { label: t('settings.chStatusWebhook'), dot: 'bg-emerald-500' }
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
      setNotice(t('settings.chSimNotice', { name: ch.name }))
      await refreshAll()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('settings.chSimFailed'))
    } finally {
      setSimulatingId(null)
    }
  }

  const handleAddExternalTool = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!settings || !newToolName.trim() || !newToolEndpoint.trim()) return
    const next: MCPServerConfig[] = [
      ...(settings.mcp_servers ?? []),
      {
        id: `tool-${Date.now().toString(36)}`,
        name: newToolName.trim(),
        endpoint: newToolEndpoint.trim(),
        description: newToolDesc.trim() || t('settings.mcpDefaultDesc'),
        enabled: true,
      },
    ]
    setNewToolName('')
    setNewToolEndpoint('')
    setNewToolDesc('')
    await handleSaveSettings(next)
  }

  const handleTestTool = async (tool: MCPServerConfig) => {
    if (!token) return
    const res = await deskApi.testToolServer(token, tool.endpoint)
    setToolProbeMap((prev) => ({ ...prev, [tool.id]: { ok: res.ok, message: res.message } }))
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

  const apiOrigin =
    typeof window !== 'undefined' ? window.location.origin.replace(':5174', ':8088') : 'http://127.0.0.1:8088'

  const handleCreateAPIToolGroup = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !tgName.trim() || !tgBaseURL.trim()) return
    try {
      await deskApi.upsertAPIToolGroup(token, {
        name: tgName.trim(),
        base_url: tgBaseURL.trim(),
        auth_kind: tgAuthKind,
        auth_header: 'Authorization',
        auth_secret: tgSecret.trim(),
        description: t('settings.apiGroupDefaultDesc'),
        tools: [
          {
            name: 'default_query',
            method: tgMethod,
            path: tgPath.trim() || '/',
            description: t('settings.apiGroupDefaultToolDesc'),
            read_only: true,
          },
        ],
      })
      setTgName('')
      setTgBaseURL('')
      setTgSecret('')
      setNotice(t('settings.apiGroupCreatedNotice'))
      await refreshAll()
    } catch (err: unknown) {
      setErrorMsg(err instanceof Error ? err.message : t('settings.apiGroupCreateFailed'))
    }
  }

  const handleTestAPIToolGroup = async (g: APIToolGroup) => {
    if (!token) return
    setTgTestingId(g.id)
    try {
      const firstTool = g.tools[0] ?? { method: 'GET' as const, path: '/' }
      const res = await deskApi.testAPITool(token, g.id, {
        method: firstTool.method,
        path: firstTool.path,
        params: {},
      })
      setTgDebugResult((prev) => ({ ...prev, [g.id]: res }))
    } finally {
      setTgTestingId(null)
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
                { id: 'agents' as const, label: t('settings.tabAgents'), icon: Bot, kw: 'agent profile persona tools handoff 智能体 人设 工具白名单' },
                { id: 'channels' as const, label: t('settings.tabChannels'), icon: Globe, kw: 'channel widget wecom feishu 渠道 挂件 飞书 企微' },
                { id: 'tools' as const, label: t('settings.tabTools'), icon: Plug, kw: 'api mcp tool hmac webhook 外部工具 调试' },
                { id: 'automations' as const, label: t('settings.tabAutomations'), icon: Zap, kw: 'automation cron sla 巡检 定时' },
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
                                : t('settings.headingAutomations')}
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
                <>

                  <section className="py-6">
                    <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-3">
                      <div className="min-w-0">
                        <div className="text-[13px] font-semibold text-[var(--foreground)]">
                          {t('settings.runtimeModelsTitle')}
                        </div>
                        <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('settings.runtimeModelsDesc')}</p>
                      </div>
                      <Link
                        to="/desk/runtime?tab=models"
                        className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[#0F172A] px-3 py-1.5 text-[12px] font-medium text-white shadow-2xs transition-colors hover:brightness-105"
                      >
                        {t('settings.openRuntime')}
                        <ArrowUpRight className="h-3.5 w-3.5" />
                      </Link>
                    </div>

                    <div className="flex items-center justify-between">
                      <div>
                        <h3 className="text-sm font-medium text-[var(--foreground)]">
                          {t('settings.modelSectionTitle')}
                        </h3>
                        <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                          {t('settings.modelSectionDesc')}
                        </p>
                      </div>
                      <button
                        type="button"
                        disabled={testingModel}
                        onClick={() => void handleTestModel()}
                        className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] shadow-2xs transition-colors hover:bg-[var(--secondary)]"
                      >
                        <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
                        {testingModel ? t('settings.testing') : t('settings.testConn')}
                      </button>
                    </div>

                    {modelProbe && (
                      <div
                        className={cn(
                          'mt-3 rounded-lg px-3 py-2 text-xs',
                          modelProbe.ok ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-800',
                        )}
                      >
                        {modelProbe.message}
                      </div>
                    )}

                    <div className="mt-5 grid gap-4 sm:grid-cols-2">
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.baseUrl')}
                        </label>
                        <input
                          value={settings.llm_base_url}
                          onChange={(e) => setSettings({ ...settings, llm_base_url: e.target.value })}
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.apiKey', {
                            status: settings.has_api_key
                              ? t('settings.apiKeyConfigured')
                              : t('settings.apiKeyUnset'),
                          })}
                        </label>
                        <input
                          type="password"
                          value={apiKeyInput}
                          onChange={(e) => setApiKeyInput(e.target.value)}
                          placeholder={t('settings.apiKeyPlaceholder')}
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.primaryModel')}
                        </label>
                        <input
                          value={settings.primary_model}
                          onChange={(e) => setSettings({ ...settings, primary_model: e.target.value })}
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.visionModel')}
                        </label>
                        <input
                          value={settings.vision_model}
                          onChange={(e) => setSettings({ ...settings, vision_model: e.target.value })}
                          placeholder={t('settings.visionPlaceholder')}
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                    </div>
                  </section>

                  <section className="py-6">
                    <h3 className="text-sm font-medium text-[var(--foreground)]">
                      {t('settings.riskSectionTitle')}
                    </h3>
                    <div className="mt-4 grid gap-4 sm:grid-cols-2">
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.brandName')}
                        </label>
                        <input
                          value={settings.brand_name}
                          onChange={(e) => setSettings({ ...settings, brand_name: e.target.value })}
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.refundLimit')}
                        </label>
                        <input
                          type="number"
                          min={1}
                          value={settings.refund_auto_limit_cny}
                          onChange={(e) =>
                            setSettings({ ...settings, refund_auto_limit_cny: Number(e.target.value) || 500 })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                    </div>
                    <div className="mt-4">
                      <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                        {t('settings.systemPromptLabel')}
                      </label>
                      <textarea
                        rows={4}
                        value={settings.system_prompt}
                        onChange={(e) => setSettings({ ...settings, system_prompt: e.target.value })}
                        placeholder={t('settings.systemPromptPlaceholder')}
                        className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs leading-relaxed focus:border-[var(--ring)] focus:outline-none"
                      />
                    </div>
                  </section>

                  <section className="py-6">
                    <h3 className="text-sm font-medium text-[var(--foreground)]">
                      {t('settings.memorySectionTitle')}
                    </h3>
                    <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                      {t('settings.memorySectionDesc')}
                    </p>
                    <div className="mt-4 grid gap-4 sm:grid-cols-2">
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.memoryModeLabel')}
                        </label>
                        <select
                          value={settings.memory_mode ?? 'auto'}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              memory_mode: e.target.value as WorkspaceSettings['memory_mode'],
                            })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        >
                          <option value="auto">{t('settings.memoryModeAuto')}</option>
                          <option value="rules_only">{t('settings.memoryModeRules')}</option>
                          <option value="off">{t('settings.memoryModeOff')}</option>
                        </select>
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.memoryDelayLabel')}
                        </label>
                        <input
                          type="number"
                          min={0}
                          max={3600}
                          value={settings.memory_extract_delay_seconds ?? 60}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              memory_extract_delay_seconds: Math.max(0, Math.min(3600, Number(e.target.value) || 0)),
                            })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                    </div>
                    <div className="mt-4 flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
                      <div>
                        <div className="text-xs font-medium text-[var(--foreground)]">
                          {t('settings.memoryVectorRecallLabel')}
                        </div>
                        <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                          {t('settings.memoryVectorRecallDesc')}
                        </div>
                      </div>
                      <Switch
                        checked={settings.memory_vector_recall ?? true}
                        onCheckedChange={(checked) =>
                          setSettings({ ...settings, memory_vector_recall: checked })
                        }
                        ariaLabel={t('settings.memoryVectorRecallLabel')}
                      />
                    </div>
                    <div className="mt-4">
                      <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                        {t('settings.memoryInstructionsLabel')}
                      </label>
                      <textarea
                        rows={3}
                        value={settings.memory_instructions ?? ''}
                        onChange={(e) => setSettings({ ...settings, memory_instructions: e.target.value })}
                        placeholder={t('settings.memoryInstructionsPlaceholder')}
                        className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] p-3 text-xs leading-relaxed focus:border-[var(--ring)] focus:outline-none"
                      />
                    </div>
                  </section>

                  <section className="border-t border-[var(--border)] py-6">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div>
                        <h3 className="text-sm font-medium text-[var(--foreground)]">
                          {t('settings.guardrailsTitle')}
                        </h3>
                        <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">
                          {t('settings.guardrailsDesc')}
                        </p>
                      </div>
                      <span className="rounded-full bg-[var(--accent)] px-2.5 py-0.5 text-[11px] font-medium text-[var(--muted-foreground)] tabular-nums">
                        {t('settings.kbGenerationBadge', { gen: settings.kb_generation ?? 1 })}
                      </span>
                    </div>

                    <div className="mt-4 space-y-3">
                      <div className="flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
                        <div>
                          <div className="text-xs font-medium text-[var(--foreground)]">
                            {t('settings.piiMaskingLabel')}
                          </div>
                          <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                            {t('settings.piiMaskingDesc')}
                          </div>
                        </div>
                        <Switch
                          checked={settings.pii_masking_enabled ?? true}
                          onCheckedChange={(checked) =>
                            setSettings({ ...settings, pii_masking_enabled: checked })
                          }
                          ariaLabel={t('settings.piiMaskingLabel')}
                        />
                      </div>

                      <div className="flex items-center justify-between gap-4 rounded-xl border border-[var(--border)] bg-[var(--card)] px-3.5 py-2.5">
                        <div>
                          <div className="text-xs font-medium text-[var(--foreground)]">
                            {t('settings.semanticCacheLabel')}
                          </div>
                          <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">
                            {t('settings.semanticCacheDesc')}
                          </div>
                        </div>
                        <Switch
                          checked={settings.semantic_cache_enabled ?? false}
                          onCheckedChange={(checked) =>
                            setSettings({ ...settings, semantic_cache_enabled: checked })
                          }
                          ariaLabel={t('settings.semanticCacheLabel')}
                        />
                      </div>
                    </div>

                    <div className="mt-4 grid gap-4 sm:grid-cols-3">
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.approvalTimeoutLabel')}
                        </label>
                        <input
                          type="number"
                          min={0}
                          max={10080}
                          value={settings.approval_timeout_minutes ?? 60}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              approval_timeout_minutes: Math.max(0, Math.min(10080, Number(e.target.value) || 0)),
                            })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.dailyTokenQuotaLabel')}
                        </label>
                        <input
                          type="number"
                          min={0}
                          value={settings.daily_token_quota ?? 0}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              daily_token_quota: Math.max(0, Number(e.target.value) || 0),
                            })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                      <div>
                        <label className="mb-1.5 block text-xs text-[var(--muted-foreground)]">
                          {t('settings.visitorDailyTurnQuotaLabel')}
                        </label>
                        <input
                          type="number"
                          min={0}
                          value={settings.visitor_daily_turn_quota ?? 0}
                          onChange={(e) =>
                            setSettings({
                              ...settings,
                              visitor_daily_turn_quota: Math.max(0, Number(e.target.value) || 0),
                            })
                          }
                          className="w-full rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-2 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                      </div>
                    </div>

                    <div className="mt-4 rounded-xl border border-[var(--border)] bg-[var(--card)] p-3.5">
                      <div className="text-xs font-medium text-[var(--foreground)]">
                        {t('settings.sensitiveWordsLabel')}
                      </div>
                      <div className="mt-2 flex flex-wrap gap-2">
                        <input
                          value={newWordInput}
                          onChange={(e) => setNewWordInput(e.target.value)}
                          placeholder={t('settings.sensitiveWordPlaceholder')}
                          className="min-w-[180px] flex-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
                        />
                        <select
                          value={newWordAction}
                          onChange={(e) =>
                            setNewWordAction(e.target.value as SensitiveWordRule['action'])
                          }
                          className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs focus:border-[var(--ring)] focus:outline-none"
                        >
                          <option value="block">{t('settings.wordActionBlock')}</option>
                          <option value="mask">{t('settings.wordActionMask')}</option>
                          <option value="review">{t('settings.wordActionReview')}</option>
                        </select>
                        <button
                          type="button"
                          onClick={() => {
                            const w = newWordInput.trim()
                            if (!w) return
                            const curr = settings.sensitive_words ?? []
                            if (curr.some((r) => r.word.toLowerCase() === w.toLowerCase())) return
                            setSettings({
                              ...settings,
                              sensitive_words: [...curr, { word: w, action: newWordAction }],
                            })
                            setNewWordInput('')
                          }}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--secondary)] px-3 py-1.5 text-xs font-medium text-[var(--foreground)] hover:brightness-95"
                        >
                          <Plus className="h-3.5 w-3.5" />
                          {t('settings.addSensitiveWord')}
                        </button>
                      </div>
                      {(settings.sensitive_words ?? []).length > 0 && (
                        <div className="mt-2.5 flex flex-wrap gap-1.5">
                          {(settings.sensitive_words ?? []).map((rule, idx) => (
                            <span
                              key={`${rule.word}-${idx}`}
                              className="inline-flex items-center gap-1.5 rounded-full border border-[var(--border)] bg-[var(--background)] px-2.5 py-1 text-[11px]"
                            >
                              <span className="font-medium text-[var(--foreground)]">{rule.word}</span>
                              <span className="text-[var(--muted-foreground)]">({rule.action})</span>
                              <button
                                type="button"
                                onClick={() =>
                                  setSettings({
                                    ...settings,
                                    sensitive_words: (settings.sensitive_words ?? []).filter(
                                      (_, i) => i !== idx,
                                    ),
                                  })
                                }
                                className="cursor-pointer text-[var(--muted-foreground)] hover:text-rose-600"
                              >
                                <Trash2 className="h-3 w-3" />
                              </button>
                            </span>
                          ))}
                        </div>
                      )}
                    </div>
                  </section>
                </>
              )}

              {/* TAB 2: Embed Widget & Multi-Channel */}
              {tab === 'channels' && settings && (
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
                        onCheckedChange={(checked) => setSettings({ ...settings, widget_enabled: checked })}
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
                          onClick={() => setSettings({ ...settings, primary_color: c })}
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
                          onClick={() => setSettings({ ...settings, widget_position: pos.id })}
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
                        onClick={() => setSettings({ ...settings, bot_avatar_url: p.id })}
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
                          setSettings({ ...settings, bot_avatar_url: res.url })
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
                      onChange={(e) => setSettings({ ...settings, welcome_message: e.target.value })}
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
                      onChange={(e) => setPromptsText(e.target.value)}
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
                    setErrorMsg(msg)
                    setNotice(null)
                  } else {
                    setNotice(msg)
                    setErrorMsg(null)
                  }
                }}
              />

              {/* Multi-Channel Adapter Manager */}
              <section className="py-6">
                <div className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-4 py-3">
                  <div className="min-w-0">
                    <div className="text-[13px] font-semibold text-[var(--foreground)]">
                      {t('settings.runtimeOutboxTitle')}
                    </div>
                    <p className="mt-0.5 text-[12px] text-[var(--muted-foreground)]">{t('settings.runtimeOutboxDesc')}</p>
                  </div>
                  <Link
                    to="/desk/runtime?tab=outbox"
                    className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-[#0F172A] px-3 py-1.5 text-[12px] font-medium text-white shadow-2xs transition-colors hover:brightness-105"
                  >
                    {t('settings.openRuntime')}
                    <ArrowUpRight className="h-3.5 w-3.5" />
                  </Link>
                </div>

                <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.channelsTitle')}</h2>
                <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.channelsDesc')}</p>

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
                      className="inline-flex cursor-pointer items-center gap-1 rounded-xl bg-[#0F172A] px-3.5 py-2 text-xs font-medium text-white shadow-2xs transition-colors hover:brightness-105 disabled:opacity-40"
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
                          </div>
                          <div className="flex items-center gap-1.5">
                            {isAdmin && isIMPlatform && (
                              <button
                                type="button"
                                onClick={() => openChannelEditor(ch)}
                                className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                              >
                                <Sliders className="h-3 w-3" />
                                {t('settings.chConfigure')}
                              </button>
                            )}
                            <button
                              type="button"
                              disabled={simulatingId === ch.id}
                              onClick={() => void handleSimulateInbound(ch)}
                              className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--primary)]/25 bg-[var(--primary)]/10 px-2.5 py-1 text-[11px] font-medium text-[var(--primary)] transition-colors hover:bg-[#DBEAFE]"
                            >
                              <Send className="h-3 w-3" />
                              {simulatingId === ch.id ? t('settings.chSimulating') : t('settings.chSimulate')}
                            </button>
                            {isAdmin && (
                              <button
                                type="button"
                                onClick={async () => {
                                  await deskApi.deleteChannel(token, ch.id)
                                  await refreshAll()
                                }}
                                className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] transition-colors hover:bg-rose-50 hover:text-[var(--error-foreground)]"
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

                            {(ch.kind === 'feishu' || ch.kind === 'lark') && (
                              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                                <input
                                  value={chCfgDraft.app_id ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, app_id: e.target.value }))}
                                  placeholder={t('settings.chAppId')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                <input
                                  type="password"
                                  value={chCfgDraft.app_secret ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, app_secret: e.target.value }))}
                                  placeholder={t('settings.chAppSecret')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                <input
                                  type="password"
                                  value={chCfgDraft.encrypt_key ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, encrypt_key: e.target.value }))}
                                  placeholder={t('settings.chEncryptKey')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                <input
                                  value={chCfgDraft.verification_token ?? ''}
                                  onChange={(e) =>
                                    setChCfgDraft((p) => ({ ...p, verification_token: e.target.value }))
                                  }
                                  placeholder={t('settings.chVerifyToken')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                              </div>
                            )}

                            {(ch.kind === 'wecom' || ch.kind === 'wecom_kf') && (
                              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                                <input
                                  value={chCfgDraft.corp_id ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, corp_id: e.target.value }))}
                                  placeholder={t('settings.chCorpId')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                <input
                                  type="password"
                                  value={chCfgDraft.app_secret ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, app_secret: e.target.value }))}
                                  placeholder={t('settings.chAppSecret')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                {ch.kind === 'wecom' ? (
                                  <>
                                    <input
                                      value={chCfgDraft.agent_id ?? ''}
                                      onChange={(e) => setChCfgDraft((p) => ({ ...p, agent_id: e.target.value }))}
                                      placeholder={t('settings.chAgentId')}
                                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                    />
                                    <input
                                      value={chCfgDraft.bot_id ?? ''}
                                      onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_id: e.target.value }))}
                                      placeholder={t('settings.chBotId')}
                                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                    />
                                    <input
                                      type="password"
                                      value={chCfgDraft.bot_secret ?? ''}
                                      onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_secret: e.target.value }))}
                                      placeholder={t('settings.chBotSecret')}
                                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                    />
                                    <input
                                      value={chCfgDraft.bot_name ?? ''}
                                      onChange={(e) => setChCfgDraft((p) => ({ ...p, bot_name: e.target.value }))}
                                      placeholder={t('settings.chBotName')}
                                      className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                    />
                                  </>
                                ) : (
                                  <input
                                    value={chCfgDraft.open_kf_id ?? ''}
                                    onChange={(e) => setChCfgDraft((p) => ({ ...p, open_kf_id: e.target.value }))}
                                    placeholder={t('settings.chOpenKfId')}
                                    className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                  />
                                )}
                                <input
                                  value={chCfgDraft.token ?? ''}
                                  onChange={(e) => setChCfgDraft((p) => ({ ...p, token: e.target.value }))}
                                  placeholder={t('settings.chToken')}
                                  className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                                />
                                <input
                                  type="password"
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
                                disabled={savingChId === ch.id}
                                onClick={() => void handleSaveChannelConfig(ch)}
                                className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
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
              <section className="py-6">
                <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.sgTitle')}</h2>
                <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.sgDesc')}</p>

                <div className="mt-4 divide-y divide-[var(--border)] rounded-xl border border-[var(--border)]">
                  {skillGroups.map((sg) => {
                    const isEditing = editingSgSlug === sg.slug
                    return (
                      <div key={sg.slug} className="p-3.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="rounded-md bg-[var(--secondary)] px-2 py-0.5 font-mono text-[11px] font-medium text-[var(--foreground)]">
                              {sg.slug}
                            </span>
                            <span className="text-xs font-semibold text-[var(--foreground)]">{sg.name}</span>
                            <span className="text-[11px] text-[var(--muted-foreground)]">
                              {t('settings.sgPriority')}: {sg.priority_weight}
                            </span>
                          </div>
                          {isAdmin && (
                            <button
                              type="button"
                              onClick={() => openSkillGroupEditor(sg)}
                              className="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)] hover:bg-[var(--accent)]"
                            >
                              <Sliders className="h-3 w-3" />
                              {t('settings.sgEditBtn')}
                            </button>
                          )}
                        </div>
                        <div className="mt-1.5 flex flex-wrap items-center gap-3 text-[11px] text-[var(--muted-foreground)]">
                          {(sg.auto_route_keywords ?? []).length > 0 && (
                            <span>{(sg.auto_route_keywords ?? []).join(', ')}</span>
                          )}
                          {sg.default_wecom_userid && <span>WeCom: {sg.default_wecom_userid}</span>}
                          {sg.default_feishu_open_id && <span>Feishu: {sg.default_feishu_open_id}</span>}
                        </div>
                        {isEditing && (
                          <div className="mt-3 space-y-2.5 rounded-xl border border-[var(--border)] bg-[var(--secondary)]/60 p-3">
                            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                              <input
                                value={sgDraft.name}
                                onChange={(e) => setSgDraft((p) => ({ ...p, name: e.target.value }))}
                                className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                              />
                              <input
                                type="number"
                                value={sgDraft.priority_weight}
                                onChange={(e) =>
                                  setSgDraft((p) => ({ ...p, priority_weight: Number(e.target.value) || 0 }))
                                }
                                placeholder={t('settings.sgPriority')}
                                className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                              />
                              <input
                                value={sgDraft.keywords}
                                onChange={(e) => setSgDraft((p) => ({ ...p, keywords: e.target.value }))}
                                placeholder={t('settings.sgKeywordsPlaceholder')}
                                className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                              />
                            </div>
                            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
                              <input
                                value={sgDraft.default_wecom_userid}
                                onChange={(e) =>
                                  setSgDraft((p) => ({ ...p, default_wecom_userid: e.target.value }))
                                }
                                placeholder={t('settings.sgDefaultWecom')}
                                className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                              />
                              <input
                                value={sgDraft.default_feishu_open_id}
                                onChange={(e) =>
                                  setSgDraft((p) => ({ ...p, default_feishu_open_id: e.target.value }))
                                }
                                placeholder={t('settings.sgDefaultFeishu')}
                                className="h-8 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 text-xs text-[var(--foreground)]"
                              />
                            </div>
                            <div className="flex justify-end gap-2">
                              <button
                                type="button"
                                onClick={() => setEditingSgSlug(null)}
                                className="cursor-pointer rounded-lg border border-[var(--border)] px-3 py-1.5 text-xs text-[var(--muted-foreground)] hover:bg-[var(--card)]"
                              >
                                {t('common.cancel')}
                              </button>
                              <button
                                type="button"
                                disabled={savingSg}
                                onClick={() => void handleSaveSkillGroup(sg.slug)}
                                className="inline-flex cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40"
                              >
                                <Save className="h-3 w-3" />
                                {t('settings.sgSaveBtn')}
                              </button>
                            </div>
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              </section>
            </>
          )}

          {/* TAB 3: External Business Tool Connectors */}
          {tab === 'tools' && settings && (
            <>
            <section className="py-6">
              <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.mcpTitle')}</h2>
              <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.mcpDesc')}</p>

              {isAdmin && (
                <form onSubmit={(e) => void handleAddExternalTool(e)} className="mt-4 grid gap-2 sm:grid-cols-12">
                  <input
                    value={newToolName}
                    onChange={(e) => setNewToolName(e.target.value)}
                    placeholder={t('settings.mcpNamePlaceholder')}
                    className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-3"
                  />
                  <input
                    value={newToolEndpoint}
                    onChange={(e) => setNewToolEndpoint(e.target.value)}
                    placeholder={t('settings.mcpEndpointPlaceholder')}
                    className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-4"
                  />
                  <input
                    value={newToolDesc}
                    onChange={(e) => setNewToolDesc(e.target.value)}
                    placeholder={t('settings.mcpDescPlaceholder')}
                    className="rounded-xl border border-[var(--border)] bg-[var(--secondary)] px-3 py-2 text-xs sm:col-span-3"
                  />
                  <button
                    type="submit"
                    disabled={!newToolName.trim() || !newToolEndpoint.trim()}
                    className="inline-flex items-center justify-center gap-1 rounded-xl bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-2 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40 sm:col-span-2"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    {t('settings.mcpAdd')}
                  </button>
                </form>
              )}

              <div className="mt-4 space-y-2.5">
                {(settings.mcp_servers ?? []).length === 0 ? (
                  <div className="rounded-xl border border-dashed border-[var(--border)] py-8 text-center text-xs text-[var(--muted-foreground)]">
                    {t('settings.mcpEmpty')}
                  </div>
                ) : (
                  settings.mcp_servers.map((srv) => (
                    <div
                      key={srv.id}
                      className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--border)] p-3.5"
                    >
                      <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2">
                          <span className="text-xs font-semibold text-[var(--foreground)]">{srv.name}</span>
                          <span
                            className={cn(
                              'rounded-full px-2 py-0.5 text-[10px] font-medium',
                              srv.enabled ? 'bg-[var(--success-surface)] text-[var(--success-foreground)]' : 'bg-[var(--accent)] text-[var(--muted-foreground)]',
                            )}
                          >
                            {srv.enabled ? t('common.enabled') : t('common.disabled')}
                          </span>
                        </div>
                        <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                          {srv.endpoint}
                        </div>
                        <div className="mt-0.5 text-[11px] text-[var(--muted-foreground)]">{srv.description}</div>
                        {toolProbeMap[srv.id] && (
                          <div
                            className={cn(
                              'mt-1.5 text-[11px]',
                              toolProbeMap[srv.id].ok ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]',
                            )}
                          >
                            {toolProbeMap[srv.id].message}
                          </div>
                        )}
                      </div>
                      <div className="flex items-center gap-2">
                        <button
                          type="button"
                          onClick={() => void handleTestTool(srv)}
                          className="rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                        >
                          {t('settings.mcpProbe')}
                        </button>
                        {isAdmin && (
                          <>
                            <button
                              type="button"
                              onClick={() => {
                                const updated = settings.mcp_servers.map((x) =>
                                  x.id === srv.id ? { ...x, enabled: !x.enabled } : x,
                                )
                                void handleSaveSettings(updated)
                              }}
                              className="rounded-lg border border-[var(--border)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                            >
                              {srv.enabled ? t('common.disable') : t('common.enable')}
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                const updated = settings.mcp_servers.filter((x) => x.id !== srv.id)
                                void handleSaveSettings(updated)
                              }}
                              className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-rose-50 hover:text-[var(--error-foreground)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                  ))
                )}
              </div>
            </section>

            {/* Declarative No-Code HTTP API Tool Groups + Inline Debugger */}
            <section className="py-6">
              <h2 className="text-sm font-semibold text-[var(--foreground)]">{t('settings.apiGroupTitle')}</h2>
              <p className="mt-0.5 text-xs text-[var(--muted-foreground)]">{t('settings.apiGroupDesc')}</p>

              {isAdmin && (
                <form
                  onSubmit={(e) => void handleCreateAPIToolGroup(e)}
                  className="mt-4 grid gap-2 rounded-xl border border-[var(--border)] bg-[#FAFAFA]/60 p-3.5 sm:grid-cols-12"
                >
                  <input
                    value={tgName}
                    onChange={(e) => setTgName(e.target.value)}
                    placeholder={t('settings.apiGroupNamePlaceholder')}
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-4"
                  />
                  <input
                    value={tgBaseURL}
                    onChange={(e) => setTgBaseURL(e.target.value)}
                    placeholder={t('settings.apiGroupBasePlaceholder')}
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-5"
                  />
                  <select
                    value={tgAuthKind}
                    onChange={(e) =>
                      setTgAuthKind(e.target.value as 'none' | 'bearer' | 'hmac_sha256')
                    }
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs sm:col-span-3"
                  >
                    <option value="hmac_sha256">{t('settings.apiGroupAuthHmac')}</option>
                    <option value="bearer">{t('settings.apiGroupAuthBearer')}</option>
                    <option value="none">{t('settings.apiGroupAuthNone')}</option>
                  </select>
                  <select
                    value={tgMethod}
                    onChange={(e) => setTgMethod(e.target.value as 'GET' | 'POST')}
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1.5 text-xs sm:col-span-2"
                  >
                    <option value="GET">GET</option>
                    <option value="POST">POST</option>
                  </select>
                  <input
                    value={tgPath}
                    onChange={(e) => setTgPath(e.target.value)}
                    placeholder={t('settings.apiGroupPathPlaceholder')}
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 font-mono text-xs sm:col-span-4"
                  />
                  <input
                    type="password"
                    value={tgSecret}
                    onChange={(e) => setTgSecret(e.target.value)}
                    placeholder={t('settings.apiGroupSecretPlaceholder')}
                    className="rounded-lg border border-[var(--border)] bg-[var(--card)] px-3 py-1.5 text-xs sm:col-span-4"
                  />
                  <button
                    type="submit"
                    disabled={!tgName.trim() || !tgBaseURL.trim()}
                    className="inline-flex items-center justify-center gap-1 rounded-lg bg-[var(--primary)] text-[var(--primary-foreground)] px-3 py-1.5 text-xs font-medium text-white hover:brightness-105 disabled:opacity-40 sm:col-span-2"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    {t('common.add')}
                  </button>
                </form>
              )}

              <div className="mt-4 space-y-2.5">
                {apiToolGroups.length === 0 ? (
                  <div className="rounded-xl border border-dashed border-[var(--border)] py-7 text-center text-xs text-[var(--muted-foreground)]">
                    {t('settings.apiGroupEmpty')}
                  </div>
                ) : (
                  apiToolGroups.map((g) => {
                    const dbg = tgDebugResult[g.id]
                    return (
                      <div key={g.id} className="rounded-xl border border-[var(--border)] p-3.5">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="min-w-0">
                            <div className="flex items-center gap-2">
                              <span className="text-xs font-semibold text-[var(--foreground)]">{g.name}</span>
                              <span className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 font-mono text-[10px] text-[var(--muted-foreground)]">
                                {g.auth_kind === 'hmac_sha256'
                                  ? 'HMAC-SHA256'
                                  : g.auth_kind === 'bearer'
                                    ? 'Bearer'
                                    : 'No Auth'}
                              </span>
                            </div>
                            <div className="mt-0.5 truncate font-mono text-[11px] text-[var(--muted-foreground)]">
                              {g.base_url}
                              {g.tools[0] ? ` · ${g.tools[0].method} ${g.tools[0].path}` : ''}
                            </div>
                          </div>
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              disabled={tgTestingId === g.id}
                              onClick={() => void handleTestAPIToolGroup(g)}
                              className="inline-flex items-center gap-1 rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[11px] font-medium text-[var(--foreground)]/85 hover:bg-[var(--secondary)]"
                            >
                              <Play className="h-3 w-3" />
                              {tgTestingId === g.id
                                ? t('settings.apiGroupDebugging')
                                : t('settings.apiGroupDebug')}
                            </button>
                            {isAdmin && (
                              <button
                                type="button"
                                onClick={async () => {
                                  await deskApi.deleteAPIToolGroup(token, g.id)
                                  await refreshAll()
                                }}
                                className="rounded-lg p-1.5 text-[var(--muted-foreground)] hover:bg-rose-50 hover:text-[var(--error-foreground)]"
                              >
                                <Trash2 className="h-3.5 w-3.5" />
                              </button>
                            )}
                          </div>
                        </div>
                        {dbg && (
                          <div className="mt-2.5 rounded-lg bg-[var(--secondary)] p-2.5 font-mono text-[11px]">
                            <div className={dbg.ok ? 'text-[var(--success-foreground)]' : 'text-[var(--error-foreground)]'}>
                              {dbg.ok ? `HTTP ${dbg.status_code}` : t('settings.apiGroupCallFailed')} ·{' '}
                              {dbg.latency_ms}ms · {dbg.request_url}
                            </div>
                            <pre className="mt-1 max-h-24 overflow-auto whitespace-pre-wrap text-[var(--muted-foreground)]">
                              {dbg.error_detail || dbg.response || t('common.emptyResponse')}
                            </pre>
                          </div>
                        )}
                      </div>
                    )
                  })
                )}
              </div>
            </section>
            </>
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
          {tab === 'automations' && (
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
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
