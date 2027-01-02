import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, Outlet, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import {
  Building2,
  ChevronsUpDown,
  Globe,
  KeyRound,
  Menu,
  MessageCircle,
  Moon,
  PanelLeft,
  PanelLeftClose,
  Search,
  Sun,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import { useTheme } from '@/lib/theme'
import { useDeskPreferences } from '@/lib/prefs'
import { getVisitorPortalUrl } from '@/lib/portal'
import type { DeskOutletContext } from '@/lib/deskContext'
import type { OperatorLoginResponse, OperatorProfile, Principal, WorkspaceMembership } from '@/lib/types'
import { CommandPalette, UserAvatar } from '@vera/ui'
import { cn } from '@/components/ui'
import { OnboardingWizard } from '@/components/OnboardingWizard'
import { DeskMobileNavDrawer } from '@/components/layout/DeskMobileNavDrawer'
import { DeskWorkspacePopover } from '@/components/layout/DeskWorkspacePopover'
import { DeskProfileModal } from '@/components/layout/DeskProfileModal'
import { DeskSidebarLinks } from '@/components/layout/DeskSidebarLinks'
import { buildDeskCommandItems, buildDeskNavGroups } from '@/components/layout/deskNavBuilders'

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

  const isAdmin = operator?.role === 'owner' || operator?.role === 'admin'

  const navGroups = useMemo(
    () => buildDeskNavGroups(isAdmin, pendingApprovals, t),
    [isAdmin, pendingApprovals, t],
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

  const commandItems = useMemo(
    () =>
      buildDeskCommandItems({
        isAdmin,
        locale,
        workspaceSlug: currentWs?.slug,
        theme,
        prefs,
        t,
        navigate,
        openOnboarding: () => setOnboardingOpen(true),
        toggleTheme,
        toggleLocale,
        updatePref,
      }),
    [currentWs?.slug, isAdmin, locale, navigate, prefs, t, theme, toggleLocale, toggleTheme, updatePref],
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
      {!deskEmbed && (
        <DeskMobileNavDrawer
          open={mobileNavOpen}
          onClose={() => setMobileNavOpen(false)}
          workspaces={workspaces}
          operator={operator}
          profile={profile}
          roleLabel={renderRoleLabel(operator?.role)}
          onSwitchWorkspace={(id) => void handleSwitchWorkspace(id)}
          onLogout={handleLogout}
          sidebarLinks={<DeskSidebarLinks groups={navGroups} collapsed={false} onItemClick={() => setMobileNavOpen(false)} />}
        />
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

        <DeskWorkspacePopover
          open={wsPopoverOpen}
          onClose={() => setWsPopoverOpen(false)}
          popoverOffsetClass={popoverOffsetClass}
          wsNotice={wsNotice}
          workspaces={workspaces}
          operator={operator}
          newWsName={newWsName}
          creatingWs={creatingWs}
          renderRoleLabel={renderRoleLabel}
          onSwitchWorkspace={(id) => void handleSwitchWorkspace(id)}
          onChangeNewWsName={setNewWsName}
          onCreateWorkspace={(e) => void handleCreateWorkspace(e)}
        />

        {/* Primary Grouped Navigation */}
        <DeskSidebarLinks groups={navGroups} collapsed={sidebarCollapsed} />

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

        <DeskProfileModal
          profileOpen={profileOpen}
          onCloseProfile={() => setProfileOpen(false)}
          popoverOffsetClass={popoverOffsetClass}
          profile={profile}
          operator={operator}
          profileAvatar={profileAvatar}
          profileName={profileName}
          profileStatus={profileStatus}
          profileWecomUserId={profileWecomUserId}
          profileFeishuOpenId={profileFeishuOpenId}
          savingProfile={savingProfile}
          avatarInputRef={avatarInputRef}
          onChangeName={setProfileName}
          onChangeStatus={setProfileStatus}
          onChangeAvatar={setProfileAvatar}
          onChangeWecom={setProfileWecomUserId}
          onChangeFeishu={setProfileFeishuOpenId}
          onUploadAvatar={(e) => void handleAvatarUpload(e)}
          onSaveProfile={(e) => void handleSaveProfile(e)}
          onLogout={handleLogout}
          visitorPreviewOpen={false}
          onCloseVisitorPreview={() => setVisitorPreviewOpen(false)}
          workspaceSlug={currentWs?.slug}
          currentWsLabel={currentWsLabel}
        />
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

        {currentWs?.slug?.startsWith('sandbox-') && (
          <div className="flex items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--secondary)] px-5 py-1.5 text-[12px] text-[var(--foreground)]">
            <span className="truncate">{t('layout.sandboxStorefrontBanner', { slug: currentWs.slug })}</span>
            <a
              href={getVisitorPortalUrl(locale, currentWs.slug)}
              target="_blank"
              rel="noreferrer"
              className="shrink-0 rounded-lg bg-[var(--btn-primary)] px-3 py-1 text-[11.5px] font-medium text-[var(--btn-primary-foreground)] hover:bg-[var(--btn-primary-hover)]"
            >
              {t('layout.sandboxOpenStorefrontCta')}
            </a>
          </div>
        )}

        <div className="min-h-0 flex-1 overflow-hidden">
          <Outlet
            context={
              {
                token,
                operator,
                profile,
                openOnboarding: () => setOnboardingOpen(true),
                openVisitorPreview: () => setVisitorPreviewOpen(true),
                onTokenRotated: handleTokenRotated,
              } satisfies DeskOutletContext
            }
          />
        </div>

        <DeskProfileModal
          profileOpen={false}
          onCloseProfile={() => setProfileOpen(false)}
          popoverOffsetClass={popoverOffsetClass}
          profile={profile}
          operator={operator}
          profileAvatar={profileAvatar}
          profileName={profileName}
          profileStatus={profileStatus}
          profileWecomUserId={profileWecomUserId}
          profileFeishuOpenId={profileFeishuOpenId}
          savingProfile={savingProfile}
          avatarInputRef={avatarInputRef}
          onChangeName={setProfileName}
          onChangeStatus={setProfileStatus}
          onChangeAvatar={setProfileAvatar}
          onChangeWecom={setProfileWecomUserId}
          onChangeFeishu={setProfileFeishuOpenId}
          onUploadAvatar={(e) => void handleAvatarUpload(e)}
          onSaveProfile={(e) => void handleSaveProfile(e)}
          onLogout={handleLogout}
          visitorPreviewOpen={visitorPreviewOpen}
          onCloseVisitorPreview={() => setVisitorPreviewOpen(false)}
          workspaceSlug={currentWs?.slug}
          currentWsLabel={currentWsLabel}
        />
      </div>

      <OnboardingWizard
        open={onboardingOpen}
        onClose={() => setOnboardingOpen(false)}
        visitorPortalUrl={getVisitorPortalUrl(locale, currentWs?.slug)}
      />
    </div>
  )
}
