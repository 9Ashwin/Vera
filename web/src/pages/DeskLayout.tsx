import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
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
  Plus,
  Search,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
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
  const { locale, setLocale, toggleLocale, t } = useI18n()
  const { prefs, updatePref } = useDeskPreferences()
  const [cmdOpen, setCmdOpen] = useState(false)
  const [mobileNavOpen, setMobileNavOpen] = useState(false)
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
    if (!token) {
      navigate('/desk/login', { replace: true })
      return
    }
    void loadWorkspaceMeta(token)
  }, [token, navigate, loadWorkspaceMeta])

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
    [locale, navigate, prefs.density, prefs.showTimelineMinimap, t, toggleLocale, updatePref],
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

  const renderSidebarLinks = (onItemClick?: () => void) => (
    <div className="flex-1 space-y-5 overflow-y-auto px-3 py-3.5">
      {navGroups.map((group) => (
        <div key={group.id}>
          <div className="mb-1.5 px-2.5 text-[12px] font-medium text-[#64748B]">
            {group.label}
          </div>
          <div className="space-y-0.5">
            {group.items.map((item) => {
              const Icon = item.icon
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  end={item.end}
                  data-tour={item.tour}
                  onClick={onItemClick}
                  className={({ isActive }) =>
                    cn(
                      'group relative flex items-center justify-between gap-2.5 rounded-lg px-2.5 py-2 text-[13.5px] transition-[background-color,color,box-shadow] duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#2563EB]/30',
                      isActive
                        ? 'bg-white font-semibold text-[#0F172A] shadow-[0_1px_2px_rgba(15,23,42,0.06)] ring-1 ring-slate-200/80'
                        : 'font-medium text-[#475569] hover:bg-slate-900/[0.04] hover:text-[#0F172A]',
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
                              ? 'text-[#2563EB]'
                              : 'text-[#64748B] group-hover:text-[#0F172A]',
                          )}
                        />
                        <span className="truncate">{item.label}</span>
                      </span>
                      {item.badge ? (
                        <span className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-rose-50 px-1.5 text-[11px] font-semibold text-rose-700 ring-1 ring-rose-200/80 tabular-nums">
                          {item.badge > 99 ? '99+' : item.badge}
                        </span>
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

  return (
    <div className="flex h-screen flex-col bg-white text-[#0F172A] md:flex-row">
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

      {/* Mobile Top Header (< md) */}
      <header className="flex h-14 shrink-0 items-center justify-between border-b border-slate-200/80 bg-[#F8F9FB] px-4 text-[#0F172A] md:hidden">
        <div className="flex items-center gap-2.5">
          <button
            type="button"
            onClick={() => setMobileNavOpen(true)}
            aria-label={t('layout.openNavMenu')}
            className="inline-flex h-9 w-9 cursor-pointer items-center justify-center rounded-lg text-[#475569] transition-colors duration-150 hover:bg-slate-900/[0.04] hover:text-[#0F172A]"
          >
            <Menu className="h-5 w-5" />
          </button>
          <Link to="/desk" className="flex items-center gap-2">
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-7 w-7" />
            <span className="text-[17px] font-bold tracking-[-0.02em] text-[#0F172A]">Vera</span>
          </Link>
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => toggleLocale()}
            className="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-slate-200/90 bg-white px-2.5 text-[13px] font-medium text-[#475569] shadow-2xs transition-colors duration-150 hover:bg-slate-50 hover:text-[#0F172A]"
          >
            <Globe className="h-3.5 w-3.5 text-[#64748B]" />
            <span>{t('layout.switchLangShort')}</span>
          </button>
          <button
            type="button"
            onClick={() => setVisitorPreviewOpen((v) => !v)}
            title={t('layout.visitorPreviewBtn')}
            aria-label={t('layout.visitorPreviewBtn')}
            className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-slate-200/90 bg-white text-[#475569] shadow-2xs transition-colors duration-150 hover:bg-slate-50 hover:text-[#0F172A]"
          >
            <MessageCircle className="h-4 w-4" />
          </button>
        </div>
      </header>

      {/* Mobile Slide-Over Sidebar Drawer (< md) */}
      {mobileNavOpen && (
        <div className="fixed inset-0 z-50 flex md:hidden">
          <div
            className="vera-backdrop fixed inset-0"
            onClick={() => setMobileNavOpen(false)}
          />
          <aside className="vera-drawer-left relative z-10 flex h-full w-[268px] max-w-[84vw] flex-col border-r border-slate-200/80 bg-[#F8F9FB] text-[#0F172A] shadow-2xl">
            <div className="flex h-14 items-center justify-between border-b border-slate-200/80 px-4">
              <Link
                to="/desk"
                onClick={() => setMobileNavOpen(false)}
                className="flex items-center gap-2.5"
              >
                <img src="/icons/vera-mascot.svg" alt="Vera" className="h-8 w-8" />
                <span className="text-[17px] font-bold tracking-[-0.02em] text-[#0F172A]">
                  Vera
                </span>
              </Link>
              <button
                type="button"
                onClick={() => setMobileNavOpen(false)}
                aria-label={t('layout.closeNavMenu')}
                className="inline-flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-[#64748B] transition-colors duration-150 hover:bg-slate-900/[0.04] hover:text-[#0F172A]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            {workspaces.length > 0 && (
              <div className="border-b border-slate-200/80 px-3 py-3">
                <div className="mb-1.5 px-2 text-[12px] font-medium text-[#64748B]">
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
                          'flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-left text-[13px] transition-colors duration-150',
                          active
                            ? 'bg-white font-semibold text-[#0F172A] shadow-2xs ring-1 ring-slate-200/80'
                            : 'text-[#475569] hover:bg-slate-900/[0.04] hover:text-[#0F172A]',
                        )}
                      >
                        <span className="truncate">{w.name}</span>
                        {active && <Check className="h-3.5 w-3.5 shrink-0 text-[#2563EB]" />}
                      </button>
                    )
                  })}
                </div>
              </div>
            )}

            {renderSidebarLinks(() => setMobileNavOpen(false))}

            <div className="border-t border-slate-200/80 p-3">
              <div className="flex items-center justify-between gap-2 px-2 py-1.5">
                <div className="flex min-w-0 items-center gap-2.5">
                  <UserAvatar
                    src={profile?.avatar_url || 'preset:agent-luna'}
                    name={profile?.name || operator?.name || 'Admin'}
                    status={profile?.status || 'online'}
                    size="sm"
                  />
                  <div className="min-w-0">
                    <div className="truncate text-[13px] font-medium text-[#0F172A]">
                      {profile?.name ?? operator?.name ?? t('layout.defaultAgentName')}
                    </div>
                    <div className="truncate text-[12px] text-[#64748B]">
                      {renderRoleLabel(operator?.role)}
                    </div>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={handleLogout}
                  title={t('nav.logout')}
                  className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[#64748B] transition-colors duration-150 hover:bg-rose-50 hover:text-rose-600"
                >
                  <LogOut className="h-4 w-4" />
                </button>
              </div>
            </div>
          </aside>
        </div>
      )}

      {/* Desktop Cool Alabaster Sidebar (220px) */}
      <nav className="relative hidden w-[220px] shrink-0 flex-col border-r border-slate-200/80 bg-[#F8F9FB] text-[#0F172A] md:flex">
        {/* Brand Masthead */}
        <div className="flex h-14 shrink-0 items-center justify-between px-4">
          <Link
            to="/desk"
            title="Vera"
            className="flex items-center gap-2.5 transition-opacity duration-150 hover:opacity-85"
          >
            <img src="/icons/vera-mascot.svg" alt="Vera" className="h-7 w-7" />
            <span className="text-[17px] font-bold tracking-[-0.02em] text-[#0F172A]">Vera</span>
          </Link>
        </div>

        {/* Workspace Switcher Trigger */}
        <div className="px-3 pb-2">
          <button
            type="button"
            onClick={() => {
              setWsPopoverOpen((v) => !v)
              setProfileOpen(false)
            }}
            title={t('layout.currentStoreTitle', { name: currentWsLabel })}
            className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg border border-slate-200/90 bg-white px-2.5 py-2 text-left shadow-2xs transition-colors duration-150 ease-out hover:border-slate-300 hover:bg-slate-50/70"
          >
            <span className="flex min-w-0 items-center gap-2">
              <Building2 className="h-4 w-4 shrink-0 text-[#2563EB]" />
              <span className="truncate text-[13px] font-medium text-[#0F172A]">
                {currentWsLabel}
              </span>
            </span>
            <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-[#64748B]" />
          </button>
        </div>

        {/* Workspace Switcher Popover */}
        <PopoverPanel
          open={wsPopoverOpen}
          onClose={() => setWsPopoverOpen(false)}
          className="absolute top-14 left-[228px] w-72 text-[#0F172A]"
        >
          <div className="flex items-center justify-between border-b border-[var(--vera-border-hairline)] pb-2.5">
            <span className="text-[13px] font-semibold text-[#0F172A]">{t('nav.switchStore')}</span>
            <button
              type="button"
              onClick={() => setWsPopoverOpen(false)}
              className="cursor-pointer rounded-md p-1 text-[#64748B] transition-colors duration-150 hover:bg-[#F1F5F9] hover:text-[#0F172A]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
          {wsNotice && (
            <p className="mt-2 rounded-lg bg-rose-50 px-2.5 py-1.5 text-[13px] text-rose-700">
              {wsNotice}
            </p>
          )}
          <div className="mt-2 max-h-52 space-y-1 overflow-y-auto">
            {workspaces.map((w) => {
              const active = w.id === operator?.workspace_id
              return (
                <button
                  key={w.id}
                  type="button"
                  onClick={() => void handleSwitchWorkspace(w.id)}
                  className={cn(
                    'flex w-full cursor-pointer items-center justify-between rounded-lg px-3 py-2 text-left text-[13px] transition-colors duration-150',
                    active
                      ? 'bg-[#EFF6FF] font-semibold text-[#1D4ED8]'
                      : 'text-[#0F172A] hover:bg-[#F8FAFC]',
                  )}
                >
                  <div className="min-w-0">
                    <div className="truncate">{w.name}</div>
                    <div className="text-[12px] text-[#64748B]">{renderRoleLabel(w.role)}</div>
                  </div>
                  {active && <Check className="h-4 w-4 shrink-0 text-[#2563EB]" />}
                </button>
              )
            })}
          </div>

          {(operator?.role === 'owner' || operator?.role === 'admin') && (
            <form
              onSubmit={(e) => void handleCreateWorkspace(e)}
              className="mt-3 border-t border-[var(--vera-border-hairline)] pt-3"
            >
              <div className="mb-1.5 text-[13px] font-medium text-[#475569]">
                {t('layout.createStoreTitle')}
              </div>
              <div className="flex gap-1.5">
                <input
                  value={newWsName}
                  onChange={(e) => setNewWsName(e.target.value)}
                  placeholder={t('layout.createStorePlaceholder')}
                  className="h-8 min-w-0 flex-1 rounded-lg border border-[var(--vera-border-control)] bg-white px-2.5 text-[13px] text-[#0F172A] placeholder:text-[#64748B] focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
                />
                <button
                  type="submit"
                  disabled={creatingWs || !newWsName.trim()}
                  className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1 rounded-lg bg-[#0F172A] px-2.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-[#1E293B] disabled:opacity-40"
                >
                  <Plus className="h-3.5 w-3.5" />
                  {t('common.create')}
                </button>
              </div>
            </form>
          )}
        </PopoverPanel>

        {/* Primary Grouped Navigation */}
        {renderSidebarLinks()}

        {/* Bottom Utility Zone: Quick Search, Language + Visitor Preview, Operator Profile */}
        <div className="shrink-0 space-y-1.5 border-t border-slate-200/80 p-3">
          <button
            type="button"
            onClick={() => setCmdOpen(true)}
            title={t('layout.cmdButtonTitle')}
            className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-[13px] font-medium text-[#475569] transition-colors duration-150 ease-out hover:bg-slate-900/[0.04] hover:text-[#0F172A]"
          >
            <span className="flex items-center gap-2">
              <Search className="h-4 w-4 text-[#64748B]" />
              <span>{t('layout.quickSearchBtn')}</span>
            </span>
            <kbd className="rounded border border-slate-200 bg-white px-1.5 py-0.5 font-sans text-[11px] font-medium text-[#64748B] shadow-2xs">
              ⌘K
            </kbd>
          </button>

          <div className="grid grid-cols-[minmax(0,1fr)_auto] gap-1.5">
            <button
              type="button"
              onClick={() => setVisitorPreviewOpen((v) => !v)}
              title={t('nav.switchToVisitor')}
              className={cn(
                'flex min-w-0 cursor-pointer items-center justify-center gap-1.5 rounded-lg border px-2 py-1.5 text-[13px] font-medium shadow-2xs transition-colors duration-150 ease-out',
                visitorPreviewOpen
                  ? 'border-[#BFDBFE] bg-[#EFF6FF] text-[#1D4ED8]'
                  : 'border-slate-200/90 bg-white text-[#475569] hover:border-slate-300 hover:text-[#0F172A]',
              )}
            >
              <MessageCircle className="h-3.5 w-3.5 shrink-0" />
              <span className="truncate">{t('layout.visitorPreviewBtn')}</span>
            </button>

            <button
              type="button"
              onClick={() => toggleLocale()}
              title={t('layout.cmdSwitchLang')}
              className="inline-flex shrink-0 cursor-pointer items-center justify-center gap-1 whitespace-nowrap rounded-lg border border-slate-200/90 bg-white px-2 py-1.5 text-[13px] font-medium text-[#475569] shadow-2xs transition-colors duration-150 ease-out hover:border-slate-300 hover:text-[#0F172A]"
            >
              <Globe className="h-3.5 w-3.5 shrink-0 text-[#64748B]" />
              <span>{t('layout.switchLangShort')}</span>
            </button>
          </div>

          <button
            type="button"
            onClick={() => {
              setProfileOpen((v) => !v)
              setWsPopoverOpen(false)
            }}
            title={t('layout.profileTriggerTitle', {
              name: profile?.name ?? operator?.name ?? t('layout.defaultAgentName'),
            })}
            className="flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-2 py-2 text-left transition-colors duration-150 ease-out hover:bg-slate-900/[0.04]"
          >
            <UserAvatar
              src={profile?.avatar_url || 'preset:agent-luna'}
              name={profile?.name || operator?.name || 'Admin'}
              status={profile?.status || 'online'}
              size="sm"
            />
            <div className="min-w-0 flex-1">
              <div className="truncate text-[13px] font-medium text-[#0F172A]">
                {profile?.name ?? operator?.name ?? t('layout.defaultAgentName')}
              </div>
              <div className="truncate text-[12px] text-[#64748B]">
                {renderRoleLabel(operator?.role)}
              </div>
            </div>
          </button>
        </div>

        {/* Operator Profile & Avatar Popover */}
        <PopoverPanel
          open={profileOpen}
          onClose={() => setProfileOpen(false)}
          className="absolute bottom-4 left-[228px] w-80 p-4 text-[#0F172A]"
        >
          <div className="flex items-center justify-between border-b border-[var(--vera-border-hairline)] pb-3">
            <div className="flex items-center gap-2.5">
              <UserAvatar src={profileAvatar} name={profileName} status={profileStatus} size="lg" />
              <div className="min-w-0">
                <div className="truncate text-[13px] font-semibold text-[#0F172A]">
                  {profile?.name ?? operator?.name}
                </div>
                <div className="truncate text-[12px] text-[#64748B]">{operator?.email}</div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setProfileOpen(false)}
              className="cursor-pointer rounded-md p-1 text-[#64748B] transition-colors duration-150 hover:bg-[#F1F5F9] hover:text-[#0F172A]"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          <form onSubmit={(e) => void handleSaveProfile(e)} className="mt-3 space-y-3">
            <div>
              <label className="mb-1 block text-[13px] font-medium text-[#475569]">
                {t('layout.profileNickname')}
              </label>
              <input
                value={profileName}
                onChange={(e) => setProfileName(e.target.value)}
                className="h-9 w-full rounded-lg border border-[var(--vera-border-control)] bg-white px-3 text-[13px] text-[#0F172A] focus:border-[#2563EB] focus:outline-none focus:ring-2 focus:ring-[#2563EB]/15"
              />
            </div>

            <div>
              <label className="mb-1 block text-[13px] font-medium text-[#475569]">
                {t('layout.profileStatus')}
              </label>
              <div className="grid grid-cols-3 gap-1.5">
                {[
                  { id: 'online' as const, label: t('layout.statusOnline'), dot: 'bg-emerald-500' },
                  { id: 'busy' as const, label: t('layout.statusBusy'), dot: 'bg-amber-500' },
                  { id: 'away' as const, label: t('layout.statusAway'), dot: 'bg-slate-400' },
                ].map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => setProfileStatus(st.id)}
                    className={cn(
                      'inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-lg border py-1.5 text-[13px] font-medium transition-colors duration-150',
                      profileStatus === st.id
                        ? 'border-[#BFDBFE] bg-[#EFF6FF] text-[#1D4ED8]'
                        : 'border-[var(--vera-border-control)] bg-white text-[#475569] hover:bg-[#F8FAFC]',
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
                <span className="text-[13px] font-medium text-[#475569]">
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
                  className="inline-flex cursor-pointer items-center gap-1 text-[13px] font-medium text-[#2563EB] hover:text-[#1D4ED8] hover:underline"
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
                      'cursor-pointer rounded-full p-0.5 transition-opacity duration-150',
                      profileAvatar === p.id
                        ? 'ring-2 ring-[#2563EB]'
                        : 'opacity-80 hover:opacity-100',
                    )}
                    title={p.label}
                  >
                    <UserAvatar src={p.id} size="sm" />
                  </button>
                ))}
              </div>
            </div>

            <button
              type="submit"
              disabled={savingProfile}
              className="h-9 w-full cursor-pointer rounded-lg bg-[#0F172A] text-[13px] font-medium text-white shadow-2xs transition-colors duration-150 hover:bg-[#1E293B] disabled:opacity-40"
            >
              {savingProfile ? t('common.saving') : t('layout.saveProfile')}
            </button>
          </form>

          <div className="mt-3 border-t border-[var(--vera-border-hairline)] pt-2.5">
            <button
              type="button"
              onClick={handleLogout}
              className="flex w-full cursor-pointer items-center justify-center gap-1.5 rounded-lg py-2 text-[13px] font-medium text-[#475569] transition-colors duration-150 hover:bg-rose-50 hover:text-rose-600"
            >
              <LogOut className="h-4 w-4" />
              {t('nav.logout')}
            </button>
          </div>
        </PopoverPanel>
      </nav>

      {/* Main Workspace Stage */}
      <div
        key={operator?.workspace_id ?? 'ws'}
        className="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-white"
      >
        {operator?.must_change_password && (
          <div className="flex items-center justify-between gap-3 border-b border-amber-200/80 bg-amber-50/80 px-5 py-2.5 text-[13px] text-amber-800">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4 w-4 shrink-0 text-amber-600" />
              <span>{t('layout.mustChangePasswordBanner')}</span>
            </div>
            <Link
              to="/desk/settings?tab=security"
              className="shrink-0 rounded-lg bg-[#0F172A] px-3 py-1 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-[#1E293B]"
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
          <div className="vera-drawer-right fixed inset-y-0 right-0 z-40 flex w-[410px] max-w-[94vw] flex-col border-l border-[var(--vera-border-hairline)] bg-white shadow-2xl">
            <div className="flex items-center justify-between border-b border-[var(--vera-border-hairline)] bg-[#F8F9FB] px-4 py-3">
              <div className="flex items-center gap-2.5">
                <MessageCircle className="h-4 w-4 text-[#2563EB]" />
                <div>
                  <div className="text-[13px] font-semibold text-[#0F172A]">
                    {t('layout.visitorPreviewTitle')}
                  </div>
                  <div className="text-[12px] text-[#64748B]">{currentWsLabel}</div>
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <a
                  href={getVisitorPortalUrl(locale, currentWs?.slug)}
                  target="_blank"
                  rel="noreferrer"
                  title={t('layout.visitorOpenNewTab')}
                  className="inline-flex items-center gap-1 rounded-lg border border-[var(--vera-border-control)] bg-white px-2.5 py-1 text-[13px] font-medium text-[#475569] transition-colors duration-150 hover:bg-[#F8FAFC] hover:text-[#0F172A]"
                >
                  <ExternalLink className="h-3.5 w-3.5" />
                  <span>{t('layout.visitorOpenNewTab')}</span>
                </a>
                <button
                  type="button"
                  onClick={() => setVisitorPreviewOpen(false)}
                  aria-label={t('common.close')}
                  className="cursor-pointer rounded-lg p-1.5 text-[#64748B] transition-colors duration-150 hover:bg-[#F1F5F9] hover:text-[#0F172A]"
                >
                  <X className="h-4 w-4" />
                </button>
              </div>
            </div>
            <iframe
              src={getVisitorEmbedUrl(locale, currentWs?.slug)}
              title={t('layout.visitorPreviewTitle')}
              className="h-full w-full flex-1 border-0 bg-white"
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
