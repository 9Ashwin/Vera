import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
import {
  BarChart3,
  BookOpen,
  Building2,
  Camera,
  Check,
  ClipboardList,
  Compass,
  ExternalLink,
  FlaskConical,
  Globe,
  Inbox,
  KeyRound,
  LogOut,
  MessageCircle,
  Plus,
  Search,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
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

  const primaryNavItems = [
    { to: '/desk', label: t('nav.inbox'), icon: Inbox, end: true },
    { to: '/desk/tickets', label: t('nav.tickets'), icon: ClipboardList },
    { to: '/desk/approvals', label: t('nav.approvals'), icon: ShieldCheck, badge: pendingApprovals },
    { to: '/desk/knowledge', label: t('nav.knowledge'), icon: BookOpen },
  ]

  const insightNavItems = [
    { to: '/desk/evals', label: t('nav.evals'), icon: FlaskConical },
    { to: '/desk/metrics', label: t('nav.metrics'), icon: BarChart3 },
  ]

  const currentWs =
    workspaces.find((w) => w.id === operator?.workspace_id) ?? workspaces[0] ?? null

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
        label: t('nav.evals'),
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

  return (
    <div className="flex h-screen bg-white text-zinc-900">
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
      {/* Calm Minimal Navigation Rail */}
      <nav className="relative flex w-[68px] shrink-0 flex-col items-center border-r border-zinc-200/70 bg-[#FAFAFA] py-3.5">
        <Link to="/desk" title="Vera" className="group flex flex-col items-center gap-0.5 transition-transform hover:scale-105">
          <img src="/icons/vera-mascot.svg" alt="Vera" className="h-9 w-9" />
          <span className="text-[9px] font-bold tracking-[0.14em] text-[#17253d] uppercase">Vera</span>
        </Link>

        {/* Multi-Store / Workspace Switcher Button */}
        <button
          type="button"
          onClick={() => {
            setWsPopoverOpen((v) => !v)
            setProfileOpen(false)
          }}
          title={t('layout.currentStoreTitle', {
            name: currentWs?.name ?? t('layout.defaultStoreName'),
          })}
          className="mt-2.5 flex w-12 flex-col items-center gap-0.5 rounded-lg px-1 py-1.5 text-[10px] font-medium text-zinc-600 transition hover:bg-zinc-200/60 hover:text-zinc-900"
        >
          <Building2 className="h-3.5 w-3.5 text-zinc-500" />
          <span className="max-w-full truncate">
            {currentWs?.slug === 'default'
              ? t('nav.storeDefault')
              : currentWs?.slug === 'global-flagship'
                ? 'Global'
                : currentWs?.name
                  ? currentWs.name.slice(0, 6)
                  : t('nav.storeDefault')}
          </span>
        </button>

        {/* Workspace Switcher Popover (Frosted Glass + Esc/Outside Dismiss) */}
        <PopoverPanel
          open={wsPopoverOpen}
          onClose={() => setWsPopoverOpen(false)}
          className="absolute top-14 left-[72px] w-72"
        >
          <div className="flex items-center justify-between border-b border-zinc-100 pb-2">
            <span className="text-xs font-semibold text-zinc-900">{t('nav.switchStore')}</span>
            <button
              type="button"
              onClick={() => setWsPopoverOpen(false)}
              className="rounded-md p-0.5 text-zinc-400 hover:bg-zinc-900/[0.06] hover:text-zinc-700"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
          {wsNotice && (
            <p className="mt-2 rounded-lg bg-rose-50 px-2.5 py-1.5 text-[11px] text-rose-700">
              {wsNotice}
            </p>
          )}
          <div className="mt-2 max-h-48 space-y-1 overflow-y-auto">
            {workspaces.map((w) => {
              const active = w.id === operator?.workspace_id
              return (
                <button
                  key={w.id}
                  type="button"
                  onClick={() => void handleSwitchWorkspace(w.id)}
                  className={cn(
                    'flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs transition',
                    active
                      ? 'bg-zinc-900/[0.06] font-semibold text-zinc-950'
                      : 'text-zinc-700 hover:bg-zinc-900/[0.04]',
                  )}
                >
                  <div className="min-w-0">
                    <div className="truncate">{w.name}</div>
                    <div className="text-[10px] text-zinc-400">
                      {w.role === 'owner'
                        ? t('layout.roleOwner')
                        : w.role === 'admin'
                          ? t('layout.roleAdmin')
                          : w.role === 'operator'
                            ? t('layout.roleOperator')
                            : t('layout.roleViewer')}
                    </div>
                  </div>
                  {active && <Check className="h-3.5 w-3.5 shrink-0 text-zinc-900" />}
                </button>
              )
            })}
          </div>

          {(operator?.role === 'owner' || operator?.role === 'admin') && (
            <form onSubmit={(e) => void handleCreateWorkspace(e)} className="mt-3 border-t border-zinc-100 pt-2.5">
              <div className="mb-1.5 text-[11px] font-medium text-zinc-500">
                {t('layout.createStoreTitle')}
              </div>
              <div className="flex gap-1.5">
                <input
                  value={newWsName}
                  onChange={(e) => setNewWsName(e.target.value)}
                  placeholder={t('layout.createStorePlaceholder')}
                  className="min-w-0 flex-1 rounded-lg border border-zinc-200 bg-white px-2.5 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={creatingWs || !newWsName.trim()}
                  className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-white transition active:scale-[0.97] hover:bg-zinc-800 disabled:opacity-40"
                >
                  <Plus className="h-3.5 w-3.5" />
                  {t('common.create')}
                </button>
              </div>
            </form>
          )}
        </PopoverPanel>

        <div className="mt-4 flex flex-1 flex-col items-center gap-1">
          {primaryNavItems.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                data-tour={`nav-${item.to.replace(/^\/desk\/?/, '') || 'inbox'}`}
                className={({ isActive }) =>
                  cn(
                    'relative flex w-12 flex-col items-center gap-1 rounded-xl py-2 text-[10px] font-medium transition-colors',
                    isActive
                      ? 'bg-zinc-900/[0.07] text-zinc-950'
                      : 'text-zinc-500 hover:bg-zinc-200/50 hover:text-zinc-900',
                  )
                }
              >
                <Icon className="h-4 w-4" />
                <span>{item.label}</span>
                {item.badge ? (
                  <span className="absolute right-1 top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-rose-500 px-1 text-[9px] font-semibold text-white tabular-nums">
                    {item.badge > 99 ? '99+' : item.badge}
                  </span>
                ) : null}
              </NavLink>
            )
          })}

          <div className="my-1.5 h-px w-6 bg-zinc-200/80" />

          {insightNavItems.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                className={({ isActive }) =>
                  cn(
                    'relative flex w-12 flex-col items-center gap-1 rounded-xl py-2 text-[10px] font-medium transition-colors',
                    isActive
                      ? 'bg-zinc-900/[0.07] text-zinc-950'
                      : 'text-zinc-500 hover:bg-zinc-200/50 hover:text-zinc-900',
                  )
                }
              >
                <Icon className="h-4 w-4" />
                <span>{item.label}</span>
              </NavLink>
            )
          })}
        </div>

        {/* Bottom Utility Zone: Quick Search (⌘K), Settings, Operator Avatar */}
        <div className="flex flex-col items-center gap-1.5 border-t border-zinc-200/70 pt-3">
          <button
            type="button"
            onClick={() => setCmdOpen(true)}
            title={t('layout.cmdButtonTitle')}
            className="flex h-8 w-10 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-zinc-200/60 hover:text-zinc-900 active:scale-[0.97]"
          >
            <Search className="h-3.5 w-3.5" />
          </button>

          <NavLink
            to="/desk/settings"
            data-tour="nav-settings"
            className={({ isActive }) =>
              cn(
                'flex w-12 flex-col items-center gap-0.5 rounded-xl py-1.5 text-[10px] font-medium transition-colors',
                isActive
                  ? 'bg-zinc-900/[0.07] text-zinc-950'
                  : 'text-zinc-500 hover:bg-zinc-200/50 hover:text-zinc-900',
              )
            }
          >
            <Settings className="h-4 w-4" />
            <span>{t('nav.settings')}</span>
          </NavLink>

          <button
            type="button"
            onClick={() => {
              setProfileOpen((v) => !v)
              setWsPopoverOpen(false)
            }}
            title={t('layout.profileTriggerTitle', {
              name: profile?.name ?? operator?.name ?? t('layout.defaultAgentName'),
            })}
            className="mt-0.5 rounded-full p-0.5 transition hover:ring-2 hover:ring-zinc-300"
          >
            <UserAvatar
              src={profile?.avatar_url || 'preset:agent-luna'}
              name={profile?.name || operator?.name || 'Admin'}
              status={profile?.status || 'online'}
              size="md"
            />
          </button>
        </div>

        {/* Operator Profile & Avatar Popover (Frosted Glass + Esc/Outside Dismiss) */}
        <PopoverPanel
          open={profileOpen}
          onClose={() => setProfileOpen(false)}
          className="absolute bottom-4 left-[72px] w-80 p-4"
        >
          <div className="flex items-center justify-between border-b border-zinc-100 pb-2.5">
            <div className="flex items-center gap-2.5">
              <UserAvatar src={profileAvatar} name={profileName} status={profileStatus} size="lg" />
              <div className="min-w-0">
                <div className="truncate text-xs font-semibold text-zinc-900">
                  {profile?.name ?? operator?.name}
                </div>
                <div className="truncate text-[11px] text-zinc-400">{operator?.email}</div>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setProfileOpen(false)}
              className="rounded-md p-0.5 text-zinc-400 hover:bg-zinc-900/[0.06] hover:text-zinc-700"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>

          <form onSubmit={(e) => void handleSaveProfile(e)} className="mt-3 space-y-3">
            <div>
              <label className="mb-1 block text-[11px] font-medium text-zinc-500">
                {t('layout.profileNickname')}
              </label>
              <input
                value={profileName}
                onChange={(e) => setProfileName(e.target.value)}
                className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs focus:border-zinc-400 focus:outline-none"
              />
            </div>

            <div>
              <label className="mb-1 block text-[11px] font-medium text-zinc-500">
                {t('layout.profileStatus')}
              </label>
              <div className="grid grid-cols-3 gap-1.5">
                {[
                  { id: 'online' as const, label: t('layout.statusOnline'), dot: 'bg-emerald-500' },
                  { id: 'busy' as const, label: t('layout.statusBusy'), dot: 'bg-amber-500' },
                  { id: 'away' as const, label: t('layout.statusAway'), dot: 'bg-zinc-400' },
                ].map((st) => (
                  <button
                    key={st.id}
                    type="button"
                    onClick={() => setProfileStatus(st.id)}
                    className={cn(
                      'inline-flex items-center justify-center gap-1.5 rounded-lg border py-1.5 text-[11px] font-medium transition active:scale-[0.97]',
                      profileStatus === st.id
                        ? 'border-zinc-900 bg-zinc-900/[0.06] text-zinc-950'
                        : 'border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50',
                    )}
                  >
                    <span className={cn('h-2 w-2 rounded-full', st.dot)} />
                    {st.label}
                  </button>
                ))}
              </div>
            </div>

            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="text-[11px] font-medium text-zinc-500">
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
                  className="inline-flex items-center gap-1 text-[11px] font-medium text-zinc-600 hover:text-zinc-950 hover:underline"
                >
                  <Camera className="h-3 w-3" />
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
                      'rounded-full p-0.5 transition active:scale-95',
                      profileAvatar === p.id ? 'ring-2 ring-zinc-900' : 'opacity-80 hover:opacity-100',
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
              className="w-full rounded-lg bg-zinc-900 py-2 text-xs font-medium text-white shadow-2xs transition active:scale-[0.98] hover:bg-zinc-800 disabled:opacity-40"
            >
              {savingProfile ? t('common.saving') : t('layout.saveProfile')}
            </button>
          </form>

          <div className="mt-3 border-t border-zinc-100 pt-2.5">
            <button
              type="button"
              onClick={handleLogout}
              className="flex w-full items-center justify-center gap-1.5 rounded-lg py-1.5 text-xs font-medium text-zinc-500 transition hover:bg-rose-50 hover:text-rose-600"
            >
              <LogOut className="h-3.5 w-3.5" />
              {t('nav.logout')}
            </button>
          </div>
        </PopoverPanel>
      </nav>

      <div key={operator?.workspace_id ?? 'ws'} className="relative flex min-w-0 flex-1 flex-col overflow-hidden">
        {operator?.must_change_password && (
          <div className="flex items-center justify-between gap-3 border-b border-amber-200 bg-amber-50 px-4 py-2 text-xs text-amber-900">
            <div className="flex items-center gap-2">
              <KeyRound className="h-3.5 w-3.5 shrink-0 text-amber-700" />
              <span>{t('layout.mustChangePasswordBanner')}</span>
            </div>
            <Link
              to="/desk/settings?tab=security"
              className="shrink-0 rounded-lg bg-amber-900 px-2.5 py-1 text-[11px] font-medium text-white hover:bg-amber-800"
            >
              {t('layout.mustChangePasswordCta')}
            </Link>
          </div>
        )}

        {/* Top-Right Subtle Visitor Preview Test Trigger */}
        <div className="pointer-events-none absolute top-3 right-3 z-30 flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setVisitorPreviewOpen((v) => !v)}
            title={t('nav.switchToVisitor')}
            className="pointer-events-auto inline-flex items-center gap-1.5 rounded-full border border-zinc-200/90 bg-white/90 px-3 py-1.5 text-[11px] font-medium text-zinc-700 shadow-xs backdrop-blur-sm transition hover:border-zinc-300 hover:bg-white hover:text-zinc-950"
          >
            <MessageCircle className="h-3.5 w-3.5 text-zinc-500" />
            <span>{t('layout.visitorPreviewBtn')}</span>
          </button>
        </div>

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

        {/* Slide-Over Visitor Chat Preview Drawer (Side-by-Side Testing) */}
        {visitorPreviewOpen && (
          <div className="fixed inset-y-0 right-0 z-40 flex w-[410px] max-w-[94vw] flex-col border-l border-zinc-200 bg-white shadow-2xl">
            <div className="flex items-center justify-between border-b border-zinc-100 bg-[#FAFAFA] px-4 py-2.5">
              <div className="flex items-center gap-2">
                <MessageCircle className="h-4 w-4 text-zinc-700" />
                <div>
                  <div className="text-xs font-semibold text-zinc-900">{t('layout.visitorPreviewTitle')}</div>
                  <div className="text-[10px] text-zinc-400">{currentWs?.name ?? t('layout.defaultStoreName')}</div>
                </div>
              </div>
              <div className="flex items-center gap-1">
                <a
                  href={getVisitorPortalUrl(locale, currentWs?.slug)}
                  target="_blank"
                  rel="noreferrer"
                  title={t('layout.visitorOpenNewTab')}
                  className="inline-flex items-center gap-1 rounded-lg border border-zinc-200 bg-white px-2 py-1 text-[11px] font-medium text-zinc-600 hover:bg-zinc-50 hover:text-zinc-900"
                >
                  <ExternalLink className="h-3 w-3" />
                  <span>{t('layout.visitorOpenNewTab')}</span>
                </a>
                <button
                  type="button"
                  onClick={() => setVisitorPreviewOpen(false)}
                  className="rounded-lg p-1.5 text-zinc-400 hover:bg-zinc-200/60 hover:text-zinc-800"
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
