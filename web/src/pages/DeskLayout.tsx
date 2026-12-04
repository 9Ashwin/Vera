import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, NavLink, Outlet, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import {
  Activity,
  BarChart3,
  BookOpen,
  Building2,
  Camera,
  Check,
  ChevronsUpDown,
  ClipboardList,
  Compass,
  ExternalLink,
  FlaskConical,
  Globe,
  Inbox,
  KeyRound,
  LogOut,
  Menu,
  MessageCircle,
  Moon,
  PanelLeft,
  PanelLeftClose,
  Plus,
  Search,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Sun,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useTheme } from '@/lib/theme'
import { useDeskPreferences } from '@/lib/prefs'
import { getVisitorEmbedUrl, getVisitorPortalUrl } from '@/lib/portal'
import type { OperatorLoginResponse, OperatorProfile, Principal, WorkspaceMembership } from '@/lib/types'
import {
  CommandPalette,
  PRESET_AVATARS,
  PopoverPanel,
  UserAvatar,
  type CommandPaletteItem,
} from '@vera/ui'
import { cn } from '@/components/ui'
import { OnboardingWizard } from '@/components/OnboardingWizard'

export function DeskLayout() {
  const navigate = useNavigate()
  const location = useLocation()
  const [searchParams, setSearchParams] = useSearchParams()
  const { locale, setLocale, toggleLocale, t } = useI18n()
  const { theme, toggleTheme } = useTheme()
  const { prefs, updatePref } = useDeskPreferences()

  const embedParam = searchParams.get('embed')
  const [deskEmbed, setDeskEmbed] = useState<boolean>(() => {
    if (embedParam === '1') {
      sessionStorage.setItem('vera_desk_embed', '1')
      return true
    }
    if (embedParam === '0') {
      sessionStorage.removeItem('vera_desk_embed')
      return false
    }
    return sessionStorage.getItem('vera_desk_embed') === '1'
  })
  const ssoTicket = searchParams.get('ticket')?.trim() ?? ''
  const [ssoPending, setSsoPending] = useState(() => Boolean(ssoTicket))
  const [ssoError, setSsoError] = useState<string | null>(null)
  const pinnedHostOriginRef = useRef<string | null>(null)

  useEffect(() => {
    if (embedParam === '1') {
      sessionStorage.setItem('vera_desk_embed', '1')
      setDeskEmbed(true)
    } else if (embedParam === '0') {
      sessionStorage.removeItem('vera_desk_embed')
      setDeskEmbed(false)
    }
  }, [embedParam])

  const [cmdOpen, setCmdOpen] = useState(false)
  const [mobileNavOpen, setMobileNavOpen] = useState(false)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const [onboardingOpen, setOnboardingOpen] = useState(() => {
    if (sessionStorage.getItem('vera_open_onboarding') === '1') {
      sessionStorage.removeItem('vera_open_onboarding')
      return true
    }
    return false
  })
  const [token, setToken] = useState(() => localStorage.getItem('vera_token') ?? '')
  const [operator, setOperator] = useState<Principal | null>(null)
  const [profile, setProfile] = useState<OperatorProfile | null>(null)
  const [pendingApprovals, setPendingApprovals] = useState(0)
  const [workspaces, setWorkspaces] = useState<WorkspaceMembership[]>([])
  const [wsPopoverOpen, setWsPopoverOpen] = useState(false)
  const [profileOpen, setProfileOpen] = useState(false)
  const [profileName, setProfileName] = useState('')
  const [profileAvatar, setProfileAvatar] = useState('preset:agent-luna')
  const [profileStatus, setProfileStatus] = useState<'online' | 'busy' | 'away'>('online')
  const [profileWecomUserId, setProfileWecomUserId] = useState('')
  const [profileFeishuOpenId, setProfileFeishuOpenId] = useState('')
  const [savingProfile, setSavingProfile] = useState(false)
  const [creatingWs, setCreatingWs] = useState(false)
  const [newWsName, setNewWsName] = useState('')
  const [wsNotice, setWsNotice] = useState<string | null>(null)
  const [visitorPreviewOpen, setVisitorPreviewOpen] = useState(false)
  const avatarInputRef = useRef<HTMLInputElement>(null)

  const handleTokenRotated = useCallback((pair: OperatorLoginResponse) => {
    setToken(pair.access_token)
    setOperator(pair.operator)
  }, [])

  const loadWorkspaceMeta = useCallback(
    async (tok: string) => {
      try {
        const me = await deskApi.me(tok)
        setOperator(me)
      } catch {
        localStorage.removeItem('vera_token')
        navigate('/desk/login', { replace: true })
        return
      }
      deskApi
        .getProfile(tok)
        .then((pf) => {
          setProfile(pf)
          setProfileName(pf.name)
          setProfileAvatar(pf.avatar_url || 'preset:agent-luna')
          setProfileStatus(pf.status || 'online')
          setProfileWecomUserId(pf.wecom_userid || '')
          setProfileFeishuOpenId(pf.feishu_open_id || '')
        })
        .catch(() => {})
      deskApi
        .listApprovals(tok, 'pending')
        .then((list) => setPendingApprovals(list.length))
        .catch(() => {})
      deskApi
        .listWorkspaces(tok)
        .then((res) => setWorkspaces(res.workspaces ?? []))
        .catch(() => {})
    },
    [navigate],
  )

  useEffect(() => {
    if (!ssoTicket) return
    let active = true
    deskApi
      .exchangeSSOTicket(ssoTicket)
      .then((pair) => {
        if (!active) return
        localStorage.setItem('vera_token', pair.access_token)
        localStorage.setItem('vera_operator', JSON.stringify(pair.operator))
        setToken(pair.access_token)
        setOperator(pair.operator)
        setSsoError(null)
        setSsoPending(false)
        const next = new URLSearchParams(searchParams)
        next.delete('ticket')
        setSearchParams(next, { replace: true })
      })
      .catch((err: unknown) => {
        if (!active) return
        setSsoError(err instanceof Error ? err.message : t('layout.ssoFailed'))
        setSsoPending(false)
      })
    return () => {
      active = false
    }
  }, [ssoTicket, searchParams, setSearchParams, t])

  useEffect(() => {
    if (ssoTicket) return
    if (!token) {
      navigate('/desk/login', { replace: true })
      return
    }
    void loadWorkspaceMeta(token)
  }, [token, ssoTicket, navigate, loadWorkspaceMeta])

  // Host postMessage bridge when Desk runs embedded inside another admin portal
  useEffect(() => {
    if (!deskEmbed) return
    const targetOrigin = (): string => pinnedHostOriginRef.current || window.location.origin
    const postToHost = (event: string, payload?: unknown) => {
      if (!window.parent || window.parent === window) return
      try {
        window.parent.postMessage({ source: 'vera-desk-embed', event, payload }, targetOrigin())
      } catch {
        // Ignore cross-origin target mismatch before host handshake
      }
    }

    const onMsg = (ev: MessageEvent) => {
      if (!ev.origin || ev.origin === 'null') return
      const data = ev.data as { target?: string; action?: string; path?: string; locale?: string } | null
      if (!data || data.target !== 'vera-desk-embed') return
      if (!pinnedHostOriginRef.current) {
        pinnedHostOriginRef.current = ev.origin
      } else if (ev.origin !== pinnedHostOriginRef.current && ev.origin !== window.location.origin) {
        return
      }
      if (data.action === 'navigate' && typeof data.path === 'string' && data.path.startsWith('/desk') && !data.path.startsWith('//')) {
        navigate(data.path)
      } else if (data.action === 'setLocale' && (data.locale === 'zh' || data.locale === 'en')) {
        setLocale(data.locale)
      }
    }

    window.addEventListener('message', onMsg)
    postToHost('ready', { path: location.pathname + location.search })
    return () => window.removeEventListener('message', onMsg)
  }, [deskEmbed, navigate, setLocale, location.pathname, location.search])

  useEffect(() => {
    if (!deskEmbed || !window.parent || window.parent === window) return
    const origin = pinnedHostOriginRef.current || window.location.origin
    try {
      window.parent.postMessage(
        { source: 'vera-desk-embed', event: 'route_changed', payload: { path: location.pathname + location.search } },
        origin,
      )
    } catch {
      // Ignore before handshake
    }
  }, [deskEmbed, location.pathname, location.search])

  const navGroups = useMemo(
    () => [
      {
        id: 'operations',
        label: t('nav.groupOperations'),
        items: [
          { to: '/desk', label: t('nav.inbox'), icon: Inbox, end: true, tour: 'nav-inbox' },
          { to: '/desk/tickets', label: t('nav.tickets'), icon: ClipboardList, tour: 'nav-tickets' },
          {
            to: '/desk/approvals',
            label: t('nav.approvals'),
            icon: ShieldCheck,
            badge: pendingApprovals,
            tour: 'nav-approvals',
          },
        ],
      },
      {
        id: 'intelligence',
        label: t('nav.groupIntelligence'),
        items: [
          { to: '/desk/knowledge', label: t('nav.knowledge'), icon: BookOpen, tour: 'nav-knowledge' },
          { to: '/desk/evals', label: t('nav.evalStudio'), icon: FlaskConical, tour: 'nav-evals' },
          { to: '/desk/metrics', label: t('nav.metricsQa'), icon: BarChart3, tour: 'nav-metrics' },
        ],
      },
      {
        id: 'platform',
        label: t('nav.groupPlatform'),
        items: [
          { to: '/desk/runtime', label: t('nav.runtime'), icon: Activity, tour: 'nav-runtime' },
          { to: '/desk/settings', label: t('nav.settings'), icon: Settings, tour: 'nav-settings' },
        ],
      },
    ],
    [pendingApprovals, t],
  )

  const currentWs =
    workspaces.find((w) => w.id === operator?.workspace_id) ?? workspaces[0] ?? null

  const currentWsLabel =
    currentWs?.name ||
    (currentWs?.slug === 'global-flagship' ? 'Global Flagship' : t('layout.defaultStoreName'))

  const handleSwitchWorkspace = async (workspaceId: string) => {
    if (!token || workspaceId === operator?.workspace_id) {
      setWsPopoverOpen(false)
      return
    }
    try {
      const pair = await deskApi.switchWorkspace(token, workspaceId)
      localStorage.setItem('vera_token', pair.access_token)
      localStorage.setItem('vera_operator', JSON.stringify(pair.operator))
      setToken(pair.access_token)
      setOperator(pair.operator)
      const targetWs = workspaces.find((w) => w.id === workspaceId)
      if (targetWs?.slug === 'global-flagship') {
        setLocale('en')
      } else if (targetWs?.slug === 'default') {
        setLocale('zh')
      }
      setWsPopoverOpen(false)
      setMobileNavOpen(false)
      setWsNotice(null)
    } catch (err: unknown) {
      setWsNotice(err instanceof Error ? err.message : t('layout.switchStoreFailed'))
    }
  }

  const handleCreateWorkspace = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || !newWsName.trim() || creatingWs) return
    setCreatingWs(true)
    setWsNotice(null)
    try {
      const created = await deskApi.createWorkspace(token, newWsName.trim())
      setNewWsName('')
      await handleSwitchWorkspace(created.id)
    } catch (err: unknown) {
      setWsNotice(err instanceof Error ? err.message : t('layout.createStoreFailed'))
    } finally {
      setCreatingWs(false)
    }
  }

  const handleSaveProfile = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!token || savingProfile) return
    setSavingProfile(true)
    try {
      const updated = await deskApi.updateProfile(token, {
        name: profileName.trim() || profile?.name || t('layout.defaultAgentName'),
        avatar_url: profileAvatar,
        status: profileStatus,
        wecom_userid: profileWecomUserId.trim(),
        feishu_open_id: profileFeishuOpenId.trim(),
      })
      setProfile(updated)
      setProfileOpen(false)
    } finally {
      setSavingProfile(false)
    }
  }

  const handleAvatarUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file || !token) return
    try {
      const res = await deskApi.uploadAvatar(token, file)
      setProfileAvatar(res.url)
    } finally {
      e.target.value = ''
    }
  }

  const handleLogout = () => {
    localStorage.removeItem('vera_token')
    localStorage.removeItem('vera_operator')
    navigate('/desk/login')
  }

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        setCmdOpen((v) => !v)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  const commandItems = useMemo<CommandPaletteItem[]>(
    () => [
      {
        id: 'nav-inbox',
        label: t('nav.inbox'),
        hint: t('layout.cmdHintInbox'),
        group: t('layout.cmdGroupNav'),
        keywords: 'inbox chat conversations 会话',
        icon: <Inbox className="h-4 w-4" />,
        onSelect: () => navigate('/desk'),
      },
      {
        id: 'nav-tickets',
        label: t('nav.tickets'),
        hint: t('layout.cmdHintTickets'),
        group: t('layout.cmdGroupNav'),
        keywords: 'tickets sla 工单',
        icon: <ClipboardList className="h-4 w-4" />,
        onSelect: () => navigate('/desk/tickets'),
      },
      {
        id: 'nav-approvals',
        label: t('nav.approvals'),
        hint: t('layout.cmdHintApprovals'),
        group: t('layout.cmdGroupNav'),
        keywords: 'approvals refund 审批',
        icon: <ShieldCheck className="h-4 w-4" />,
        onSelect: () => navigate('/desk/approvals'),
      },
      {
        id: 'nav-knowledge',
        label: t('nav.knowledge'),
        hint: t('layout.cmdHintKnowledge'),
        group: t('layout.cmdGroupNav'),
        keywords: 'knowledge rag faq mining 知识库 挖掘',
        icon: <BookOpen className="h-4 w-4" />,
        onSelect: () => navigate('/desk/knowledge'),
      },
      {
        id: 'nav-evals',
        label: t('nav.evalStudio'),
        hint: t('layout.cmdHintEvals'),
        group: t('layout.cmdGroupQuality'),
        keywords: 'evals benchmark 评测',
        icon: <FlaskConical className="h-4 w-4" />,
        onSelect: () => navigate('/desk/evals'),
      },
      {
        id: 'nav-metrics',
        label: t('layout.cmdMetricsLabel'),
        hint: t('layout.cmdHintMetrics'),
        group: t('layout.cmdGroupQuality'),
        keywords: 'metrics qa inspection 指标 质检',
        icon: <BarChart3 className="h-4 w-4" />,
        onSelect: () => navigate('/desk/metrics'),
      },
      {
        id: 'nav-runtime',
        label: t('nav.runtime'),
        hint: t('layout.cmdHintRuntime'),
        group: t('layout.cmdGroupSystem'),
        keywords: 'runtime models catalog outbox adk a2a channels 运行态 模型 投递 渠道',
        icon: <Activity className="h-4 w-4" />,
        onSelect: () => navigate('/desk/runtime'),
      },
      {
        id: 'nav-settings',
        label: t('nav.settings'),
        hint: t('layout.cmdHintSettings'),
        group: t('layout.cmdGroupSystem'),
        keywords: 'settings preferences language 设置',
        icon: <Settings className="h-4 w-4" />,
        onSelect: () => navigate('/desk/settings'),
      },
      {
        id: 'nav-onboarding',
        label: t('onboarding.title'),
        hint: t('nav.guide'),
        group: t('layout.cmdGroupSystem'),
        keywords: 'onboarding guide quickstart 新手 引导',
        icon: <Compass className="h-4 w-4" />,
        onSelect: () => setOnboardingOpen(true),
      },
      {
        id: 'act-visitor',
        label: t('nav.switchToVisitor'),
        hint: t('layout.cmdHintVisitor'),
        group: t('layout.cmdGroupPortal'),
        keywords: 'visitor portal h5 widget 访客端',
        icon: <MessageCircle className="h-4 w-4" />,
        onSelect: () => {
          window.location.href = getVisitorPortalUrl(locale)
        },
      },
      {
        id: 'act-theme',
        label: theme === 'dark' ? t('common.themeLight') : t('common.themeDark'),
        hint: t('common.toggleTheme'),
        group: t('layout.cmdGroupPrefs'),
        keywords: 'theme dark light appearance 主题 深色 浅色',
        icon: theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />,
        onSelect: () => toggleTheme(),
      },
      {
        id: 'act-lang',
        label: t('layout.cmdSwitchLang'),
        hint: t('layout.cmdHintLang'),
        group: t('layout.cmdGroupPrefs'),
        keywords: 'language locale i18n english 中文',
        icon: <Globe className="h-4 w-4" />,
        onSelect: () => toggleLocale(),
      },
      {
        id: 'act-minimap',
        label: prefs.showTimelineMinimap ? t('layout.cmdMinimapOff') : t('layout.cmdMinimapOn'),
        hint: t('layout.cmdHintMinimap'),
        group: t('layout.cmdGroupPrefs'),
        keywords: 'timeline minimap 时间线',
        icon: <SlidersHorizontal className="h-4 w-4" />,
        onSelect: () => updatePref('showTimelineMinimap', !prefs.showTimelineMinimap),
      },
      {
        id: 'act-density',
        label:
          prefs.density === 'compact'
            ? t('layout.cmdDensityComfortable')
            : t('layout.cmdDensityCompact'),
        hint: t('layout.cmdHintDensity'),
        group: t('layout.cmdGroupPrefs'),
        keywords: 'density compact comfortable 密度',
        icon: <SlidersHorizontal className="h-4 w-4" />,
        onSelect: () =>
          updatePref('density', prefs.density === 'compact' ? 'comfortable' : 'compact'),
      },
    ],
    [
      locale,
      navigate,
      prefs.density,
      prefs.showTimelineMinimap,
      t,
      theme,
      toggleLocale,
      toggleTheme,
      updatePref,
    ],
  )

  const renderRoleLabel = (role?: string) => {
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

  const renderSidebarLinks = (collapsed: boolean, onItemClick?: () => void) => (
    <div className={cn('flex-1 space-y-4 overflow-y-auto py-3', collapsed ? 'px-2' : 'px-2.5')}>
      {navGroups.map((group) => (
        <div key={group.id}>
          {!collapsed && (
            <div className="mb-1 px-2.5 text-[11px] font-medium text-[var(--sidebar-muted-foreground)]">
              {group.label}
            </div>
          )}
          <div className="space-y-0.5">
            {group.items.map((item) => {
              const Icon = item.icon
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  title={collapsed ? item.label : undefined}
                  data-tour={item.tour}
                  onClick={onItemClick}
                  className={({ isActive }) =>
                    cn(
                      'group relative flex h-8 items-center rounded-lg text-[13px] transition-[background-color,color,box-shadow] duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/30',
                      collapsed ? 'justify-center px-0' : 'justify-between gap-2 px-2.5',
                      isActive
                        ? 'bg-[var(--sidebar-row-selected)] font-medium text-[var(--sidebar-foreground)] shadow-2xs ring-1 ring-[var(--border)]/70 dark:shadow-none dark:ring-white/[0.06]'
                        : 'font-normal text-[var(--sidebar-muted-foreground)] hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--sidebar-foreground)]',
                    )
                  }
                >
                  {({ isActive }) => (
                    <>
                      <span className="flex min-w-0 items-center gap-2.5">
                        <Icon
                          className={cn(
                            'h-4 w-4 shrink-0 transition-colors duration-150',
                            isActive
                              ? 'text-[var(--sidebar-foreground)]'
                              : 'text-[var(--sidebar-muted-foreground)] group-hover:text-[var(--sidebar-foreground)]',
                          )}
                        />
                        {!collapsed && <span className="truncate">{item.label}</span>}
                      </span>
                      {!collapsed && item.badge ? (
                        <span className="inline-flex h-4.5 min-w-4.5 shrink-0 items-center justify-center rounded-md bg-[var(--accent)] px-1.5 text-[11px] font-medium text-[var(--muted-foreground)] tabular-nums">
                          {item.badge > 99 ? '99+' : item.badge}
                        </span>
                      ) : null}
                      {collapsed && item.badge ? (
                        <span className="absolute top-1 right-1 h-1.5 w-1.5 rounded-full bg-[var(--primary)]" />
                      ) : null}
                    </>
                  )}
                </NavLink>
              )
            })}
          </div>
        </div>
      ))}
    </div>
  )

  const popoverOffsetClass = sidebarCollapsed ? 'left-[68px]' : 'left-[248px]'

  if (ssoPending || ssoError) {
    return (
      <div className="flex h-screen flex-col items-center justify-center bg-[var(--background)] px-6 text-center text-[var(--foreground)]">
        <img src="/icons/vera-icon.png" alt="Vera" className="mb-3 h-10 w-10 object-contain" />
        {ssoPending ? (
          <p className="text-sm text-[var(--muted-foreground)]">{t('layout.ssoSigningIn')}</p>
        ) : (
          <div className="max-w-sm space-y-3">
            <p className="rounded-xl border border-[var(--error)]/25 bg-[var(--error-surface)] px-4 py-3 text-sm text-[var(--error-foreground)]">
              {ssoError || t('layout.ssoFailed')}
            </p>
            <button
              type="button"
              onClick={() => navigate('/desk/login', { replace: true })}
              className="inline-flex h-9 cursor-pointer items-center justify-center rounded-lg bg-[var(--primary)] px-4 text-xs font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              {t('layout.ssoRetryLogin')}
            </button>
          </div>
        )}
      </div>
    )
  }

  return (
    <div className="flex h-screen flex-col bg-[var(--background)] text-[var(--foreground)] md:flex-row">
      <CommandPalette
        open={cmdOpen}
        onClose={() => setCmdOpen(false)}
        items={commandItems}
        placeholder={t('layout.cmdPlaceholder')}
        emptyText={t('layout.cmdEmpty')}
        ariaLabel={t('layout.cmdAria')}
        footerNavHint={t('layout.cmdFooterNav')}
        footerShortcutHint={t('layout.cmdFooterShortcut')}
      />

      {/* Mobile Top Header (< md) — hidden in embedded mode */}
      {!deskEmbed && (
      <header className="flex h-[52px] shrink-0 items-center justify-between border-b border-[var(--sidebar-border)] bg-[var(--sidebar)] px-3.5 text-[var(--sidebar-foreground)] md:hidden">
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setMobileNavOpen(true)}
            aria-label={t('layout.openNavMenu')}
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <Menu className="h-4.5 w-4.5" />
          </button>
          <Link to="/desk" className="flex items-center gap-2">
            <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 object-contain" />
            <span className="text-[15.5px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
              Vera
            </span>
          </Link>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={toggleTheme}
            aria-label={t('common.toggleTheme')}
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>
          <button
            type="button"
            onClick={() => toggleLocale()}
            className="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <Globe className="h-3.5 w-3.5" />
            <span>{t('layout.switchLangShort')}</span>
          </button>
          <button
            type="button"
            onClick={() => setVisitorPreviewOpen((v) => !v)}
            title={t('layout.visitorPreviewBtn')}
            aria-label={t('layout.visitorPreviewBtn')}
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <MessageCircle className="h-4 w-4" />
          </button>
        </div>
      </header>
      )}

      {/* Mobile Slide-Over Sidebar Drawer (< md) */}
      {!deskEmbed && mobileNavOpen && (
        <div className="fixed inset-0 z-50 flex md:hidden">
          <div
            className="vera-backdrop fixed inset-0"
            onClick={() => setMobileNavOpen(false)}
          />
          <aside className="vera-drawer-left relative z-10 flex h-full w-[264px] max-w-[84vw] flex-col border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] text-[var(--sidebar-foreground)] shadow-2xl">
            <div className="flex h-[52px] items-center justify-between border-b border-[var(--sidebar-border)] px-3.5">
              <Link
                to="/desk"
                onClick={() => setMobileNavOpen(false)}
                className="flex items-center gap-2.5"
              >
                <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 object-contain" />
                <span className="text-[15.5px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                  Vera
                </span>
              </Link>
              <button
                type="button"
                onClick={() => setMobileNavOpen(false)}
                aria-label={t('layout.closeNavMenu')}
                className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {workspaces.length > 0 && (
              <div className="border-b border-[var(--sidebar-border)] px-2.5 py-2.5">
                <div className="mb-1 px-2 text-[11px] font-medium text-[var(--sidebar-muted-foreground)]">
                  {t('nav.switchStore')}
                </div>
                <div className="space-y-0.5">
                  {workspaces.map((w) => {
                    const active = w.id === operator?.workspace_id
                    return (
                      <button
                        key={w.id}
                        type="button"
                        onClick={() => void handleSwitchWorkspace(w.id)}
                        className={cn(
                          'flex h-8 w-full cursor-pointer items-center justify-between rounded-lg px-2.5 text-left text-[13px] transition-colors',
                          active
                            ? 'bg-[var(--sidebar-row-selected)] font-medium text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/70'
                            : 'text-[var(--sidebar-muted-foreground)] hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]',
                        )}
                      >
                        <span className="truncate">{w.name}</span>
                        {active && <Check className="h-3.5 w-3.5 shrink-0 text-[var(--primary)]" />}
                      </button>
                    )
                  })}
                </div>
              </div>
            )}

            {renderSidebarLinks(false, () => setMobileNavOpen(false))}

            <div className="border-t border-[var(--sidebar-border)] p-2.5">
              <div className="flex items-center justify-between gap-2 px-2 py-1.5">
                <div className="flex min-w-0 items-center gap-2.5">
                  <UserAvatar
                    src={profile?.avatar_url || 'preset:agent-luna'}
                    name={profile?.name || operator?.name || 'Admin'}
                    status={profile?.status || 'online'}
                    size="sm"
                  />
                  <div className="min-w-0">
                    <div className="truncate text-[13px] font-medium text-[var(--foreground)]">
                      {profile?.name ?? operator?.name ?? t('layout.defaultAgentName')}
                    </div>
                    <div className="truncate text-[11.5px] text-[var(--muted-foreground)]">
                      {renderRoleLabel(operator?.role)}
                    </div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={handleLogout}
                  title={t('nav.logout')}
                  className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
                >
                  <LogOut className="h-4 w-4" />
                </button>
              </div>
            </div>
          </aside>
        </div>
      )}

      {/* Desktop Collapsible Sidebar (240px <-> 60px) — hidden in embedded mode */}
      {!deskEmbed && (
      <nav
        className={cn(
          'relative hidden shrink-0 flex-col border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] text-[var(--sidebar-foreground)] transition-[width] duration-150 ease-out md:flex',
          sidebarCollapsed ? 'w-[60px]' : 'w-[240px]',
        )}
      >
        {/* Brand Masthead + Collapse Toggle */}
        <div
          className={cn(
            'flex h-[52px] shrink-0 items-center',
            sidebarCollapsed ? 'justify-center px-2' : 'justify-between px-3.5',
          )}
        >
          {!sidebarCollapsed && (
            <Link
              to="/desk"
              title="Vera"
              className="flex min-w-0 items-center gap-2.5 transition-opacity duration-150 hover:opacity-85"
            >
              <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 shrink-0 object-contain" />
              <span className="text-[15.5px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">
                Vera
              </span>
            </Link>
          )}
          <button
            type="button"
            onClick={() => setSidebarCollapsed((v) => !v)}
            title={sidebarCollapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
            aria-label={sidebarCollapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
            className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--sidebar-muted-foreground)] transition-colors hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]"
          >
            {sidebarCollapsed ? (
              <PanelLeft className="h-4 w-4" />
            ) : (
              <PanelLeftClose className="h-4 w-4" />
            )}
          </button>
        </div>

        {/* Compact Workspace Switcher Row */}
        <div className={cn('pb-1.5', sidebarCollapsed ? 'px-2' : 'px-2.5')}>
          <button
            type="button"
            onClick={() => {
              setWsPopoverOpen((v) => !v)
              setProfileOpen(false)
            }}
            title={t('layout.currentStoreTitle', { name: currentWsLabel })}
            className={cn(
              'flex h-8 w-full cursor-pointer items-center rounded-lg border border-[var(--border)] bg-[var(--card)] text-left transition-colors duration-150 hover:bg-[var(--accent)]',
              sidebarCollapsed ? 'justify-center px-0' : 'justify-between gap-2 px-2.5',
            )}
          >
            <span className="flex min-w-0 items-center gap-2">
              <Building2 className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
              {!sidebarCollapsed && (
                <span className="truncate text-[12.5px] font-medium text-[var(--foreground)]">
                  {currentWsLabel}
                </span>
              )}
            </span>
            {!sidebarCollapsed && (
              <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)]" />
            )}
          </button>
        </div>

        {/* Workspace Switcher Popover */}
        <PopoverPanel
          open={wsPopoverOpen}
          onClose={() => setWsPopoverOpen(false)}
          className={cn('absolute top-14 w-72 text-[var(--foreground)]', popoverOffsetClass)}
        >
          <div className="flex items-center justify-between border-b border-[var(--border)] pb-2.5">
            <span className="text-[13px] font-semibold text-[var(--foreground)]">
              {t('nav.switchStore')}
            </span>
            <button
              type="button"
              onClick={() => setWsPopoverOpen(false)}
              className="cursor-pointer rounded-md p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
          {wsNotice && (
            <p className="mt-2 rounded-lg bg-[var(--error-surface)] px-2.5 py-1.5 text-[12.5px] text-[var(--error-foreground)]">
              {wsNotice}
            </p>
          )}
          <div className="mt-2 max-h-52 space-y-0.5 overflow-y-auto">
            {workspaces.map((w) => {
              const active = w.id === operator?.workspace_id
              return (
                <button
                  key={w.id}
                  type="button"
                  onClick={() => void handleSwitchWorkspace(w.id)}
                  className={cn(
                    'flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-left text-[13px] transition-colors',
                    active
                      ? 'bg-[var(--accent)] font-medium text-[var(--foreground)]'
                      : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
                  )}
                >
                  <div className="min-w-0">
                    <div className="truncate text-[var(--foreground)]">{w.name}</div>
                    <div className="text-[11.5px] text-[var(--muted-foreground)]">
                      {renderRoleLabel(w.role)}
                    </div>
                  </div>
                  {active && <Check className="h-4 w-4 shrink-0 text-[var(--primary)]" />}
                </button>
              )
            })}
          </div>

          {(operator?.role === 'owner' || operator?.role === 'admin') && (
            <form
              onSubmit={(e) => void handleCreateWorkspace(e)}
              className="mt-3 border-t border-[var(--border)] pt-3"
            >
              <div className="mb-1.5 text-[12px] font-medium text-[var(--muted-foreground)]">
                {t('layout.createStoreTitle')}
              </div>
              <div className="flex gap-1.5">
                <input
                  value={newWsName}
                  onChange={(e) => setNewWsName(e.target.value)}
                  placeholder={t('layout.createStorePlaceholder')}
                  className="h-8 min-w-0 flex-1 rounded-lg border border-[var(--input)] bg-[var(--background)] px-2.5 text-[12.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
                />
                <button
                  type="submit"
                  disabled={creatingWs || !newWsName.trim()}
                  className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1 rounded-lg bg-[var(--primary)] px-2.5 text-[12.5px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105 disabled:opacity-40"
                >
                  <Plus className="h-3.5 w-3.5" />
                  {t('common.create')}
                </button>
              </div>
            </form>
          )}
        </PopoverPanel>

        {/* Primary Grouped Navigation */}
        {renderSidebarLinks(sidebarCollapsed)}

        {/* Bottom Utility Strip: Search, Visitor Preview, Theme, Language, Operator Profile */}
        <div
          className={cn(
            'shrink-0 space-y-1 border-t border-[var(--sidebar-border)]',
            sidebarCollapsed ? 'p-2' : 'p-2.5',
          )}
        >
          <button
            type="button"
            onClick={() => setCmdOpen(true)}
            title={t('layout.cmdButtonTitle')}
            className={cn(
              'flex h-8 w-full cursor-pointer items-center rounded-lg text-[12.5px] text-[var(--sidebar-muted-foreground)] transition-colors hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]',
              sidebarCollapsed ? 'justify-center px-0' : 'justify-between px-2.5',
            )}
          >
            <span className="flex items-center gap-2">
              <Search className="h-3.5 w-3.5" />
              {!sidebarCollapsed && <span>{t('layout.quickSearchBtn')}</span>}
            </span>
            {!sidebarCollapsed && (
              <kbd className="rounded border border-[var(--border)] bg-[var(--card)] px-1.5 py-0.5 font-sans text-[10.5px] font-medium text-[var(--muted-foreground)]">
                ⌘K
              </kbd>
            )}
          </button>

          {!sidebarCollapsed ? (
            <div className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => setVisitorPreviewOpen((v) => !v)}
                title={t('nav.switchToVisitor')}
                className={cn(
                  'flex h-7.5 min-w-0 flex-1 cursor-pointer items-center justify-start gap-1.5 rounded-lg border px-2 text-[12px] font-medium transition-colors',
                  visitorPreviewOpen
                    ? 'border-[var(--primary)]/30 bg-[var(--primary)]/10 text-[var(--primary)]'
                    : 'border-transparent text-[var(--sidebar-muted-foreground)] hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]',
                )}
              >
                <MessageCircle className="h-3.5 w-3.5 shrink-0" />
                <span className="truncate">{t('nav.visitorPortal')}</span>
              </button>

              <button
                type="button"
                onClick={toggleTheme}
                aria-label={t('common.toggleTheme')}
                title={theme === 'dark' ? t('common.themeLight') : t('common.themeDark')}
                className="inline-flex h-7.5 w-7.5 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--sidebar-muted-foreground)] transition-colors hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]"
              >
                {theme === 'dark' ? <Sun className="h-3.5 w-3.5" /> : <Moon className="h-3.5 w-3.5" />}
              </button>

              <button
                type="button"
                onClick={() => toggleLocale()}
                title={t('layout.cmdSwitchLang')}
                className="inline-flex h-7.5 shrink-0 cursor-pointer items-center justify-center gap-1 rounded-lg px-2 text-[12px] font-medium text-[var(--sidebar-muted-foreground)] transition-colors hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]"
              >
                <Globe className="h-3.5 w-3.5 shrink-0" />
                <span>{t('layout.switchLangShort')}</span>
              </button>
            </div>
          ) : (
            <div className="flex flex-col items-center gap-1">
              <button
                type="button"
                onClick={() => setVisitorPreviewOpen((v) => !v)}
                title={t('layout.visitorPreviewBtn')}
                className={cn(
                  'inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg transition-colors',
                  visitorPreviewOpen
                    ? 'bg-[var(--primary)]/12 text-[var(--primary)]'
                    : 'text-[var(--sidebar-muted-foreground)] hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]',
                )}
              >
                <MessageCircle className="h-4 w-4" />
              </button>
              <button
                type="button"
                onClick={toggleTheme}
                aria-label={t('common.toggleTheme')}
                title={theme === 'dark' ? t('common.themeLight') : t('common.themeDark')}
                className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[var(--sidebar-muted-foreground)] transition-colors hover:bg-[var(--sidebar-row-hover)] hover:text-[var(--foreground)]"
              >
                {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
              </button>
            </div>
          )}

          <button
            type="button"
            onClick={() => {
              setProfileOpen((v) => !v)
              setWsPopoverOpen(false)
            }}
            title={t('layout.profileTriggerTitle', {
              name: profile?.name ?? operator?.name ?? t('layout.defaultAgentName'),
            })}
            className={cn(
              'flex w-full cursor-pointer items-center rounded-lg text-left transition-colors hover:bg-[var(--sidebar-row-hover)]',
              sidebarCollapsed ? 'justify-center p-1.5' : 'gap-2.5 px-2 py-1.5',
            )}
          >
            <UserAvatar
              src={profile?.avatar_url || 'preset:agent-luna'}
              name={profile?.name || operator?.name || 'Admin'}
              status={profile?.status || 'online'}
              size="sm"
            />
            {!sidebarCollapsed && (
              <div className="min-w-0 flex-1">
                <div className="truncate text-[12.5px] font-medium text-[var(--foreground)]">
                  {profile?.name ?? operator?.name ?? t('layout.defaultAgentName')}
                </div>
                <div className="truncate text-[11px] text-[var(--muted-foreground)]">
                  {renderRoleLabel(operator?.role)}
                </div>
              </div>
            )}
          </button>
        </div>

        {/* Operator Profile & Avatar Popover */}
        <PopoverPanel
          open={profileOpen}
          onClose={() => setProfileOpen(false)}
          className={cn('absolute bottom-4 w-80 p-4 text-[var(--foreground)]', popoverOffsetClass)}
        >
          <div className="flex items-center justify-between border-b border-[var(--border)] pb-3">
            <div className="flex items-center gap-2.5">
              <UserAvatar src={profileAvatar} name={profileName} status={profileStatus} size="lg" />
              <div className="min-w-0">
                <div className="truncate text-[13px] font-semibold text-[var(--foreground)]">
                  {profile?.name ?? operator?.name}
                </div>
                <div className="truncate text-[12px] text-[var(--muted-foreground)]">
                  {operator?.email}
                </div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setProfileOpen(false)}
              className="cursor-pointer rounded-md p-1 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          <form onSubmit={(e) => void handleSaveProfile(e)} className="mt-3 space-y-3">
            <div>
              <label className="mb-1 block text-[12.5px] font-medium text-[var(--muted-foreground)]">
                {t('layout.profileNickname')}
              </label>
              <input
                value={profileName}
                onChange={(e) => setProfileName(e.target.value)}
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
                    onClick={() => setProfileStatus(st.id)}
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
                <span className="text-[12.5px] font-medium text-[var(--muted-foreground)]">
                  {t('layout.profileAvatar')}
                </span>
                <input
                  ref={avatarInputRef}
                  type="file"
                  accept="image/png,image/jpeg,image/webp"
                  onChange={(e) => void handleAvatarUpload(e)}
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
                    onClick={() => setProfileAvatar(p.id)}
                    className={cn(
                      'cursor-pointer rounded-full p-0.5 transition-opacity',
                      profileAvatar === p.id
                        ? 'ring-2 ring-[var(--primary)]'
                        : 'opacity-80 hover:opacity-100',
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
                onChange={(e) => setProfileWecomUserId(e.target.value)}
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
                onChange={(e) => setProfileFeishuOpenId(e.target.value)}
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
              onClick={handleLogout}
              className="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg py-1.5 text-[12.5px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
            >
              <LogOut className="h-4 w-4" />
              {t('nav.logout')}
            </button>
          </div>
        </PopoverPanel>
      </nav>
      )}

      {/* Main Workspace Stage */}
      <div
        key={operator?.workspace_id ?? 'ws'}
        className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-[var(--background)]"
      >
        {operator?.must_change_password && (
          <div className="flex items-center justify-between gap-3 border-b border-[var(--warning)]/25 bg-[var(--warning-surface)] px-5 py-2 text-[12.5px] text-[var(--warning-foreground)]">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4 w-4 shrink-0" />
              <span>{t('layout.mustChangePasswordBanner')}</span>
            </div>
            <Link
              to="/desk/settings?tab=security"
              className="shrink-0 rounded-lg bg-[var(--primary)] px-3 py-1 text-[12px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              {t('layout.mustChangePasswordCta')}
            </Link>
          </div>
        )}

        <div className="min-h-0 flex-1 overflow-hidden">
          <Outlet
            context={{
              token,
              operator,
              profile,
              openOnboarding: () => setOnboardingOpen(true),
              openVisitorPreview: () => setVisitorPreviewOpen(true),
              onTokenRotated: handleTokenRotated,
            }}
          />
        </div>

        {/* Slide-Over Visitor Chat Preview Drawer */}
        {visitorPreviewOpen && (
          <div className="vera-drawer-right fixed inset-y-0 right-0 z-40 flex w-[410px] max-w-[94vw] flex-col border-l border-[var(--border)] bg-[var(--card)] shadow-2xl">
            <div className="flex items-center justify-between border-b border-[var(--border)] bg-[var(--sidebar)] px-4 py-3">
              <div className="flex items-center gap-2.5">
                <MessageCircle className="h-4 w-4 text-[var(--primary)]" />
                <div>
                  <div className="text-[13px] font-semibold text-[var(--foreground)]">
                    {t('layout.visitorPreviewTitle')}
                  </div>
                  <div className="text-[11.5px] text-[var(--muted-foreground)]">
                    {currentWsLabel}
                  </div>
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <a
                  href={getVisitorPortalUrl(locale, currentWs?.slug)}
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
                  onClick={() => setVisitorPreviewOpen(false)}
                  aria-label={t('common.close')}
                  className="cursor-pointer rounded-lg p-1.5 text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>
            <iframe
              src={getVisitorEmbedUrl(locale, currentWs?.slug)}
              title={t('layout.visitorPreviewTitle')}
              className="h-full w-full flex-1 border-0 bg-[var(--background)]"
            />
          </div>
        )}
      </div>

      <OnboardingWizard
        open={onboardingOpen}
        onClose={() => setOnboardingOpen(false)}
        visitorPortalUrl={getVisitorPortalUrl(locale, currentWs?.slug)}
      />
    </div>
  )
}
