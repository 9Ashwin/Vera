import { useCallback, useEffect, useState } from 'react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
import {
  BarChart3,
  BookOpen,
  Building2,
  Check,
  ClipboardList,
  FlaskConical,
  Inbox,
  LogOut,
  MessageCircle,
  Plus,
  Settings,
  ShieldCheck,
  X,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { Principal, WorkspaceMembership } from '@/lib/types'
import { cn } from '@/components/ui'

export function DeskLayout() {
  const navigate = useNavigate()
  const [token, setToken] = useState(() => localStorage.getItem('relaydesk_token') ?? '')
  const [operator, setOperator] = useState<Principal | null>(null)
  const [pendingApprovals, setPendingApprovals] = useState(0)
  const [workspaces, setWorkspaces] = useState<WorkspaceMembership[]>([])
  const [wsPopoverOpen, setWsPopoverOpen] = useState(false)
  const [creatingWs, setCreatingWs] = useState(false)
  const [newWsName, setNewWsName] = useState('')
  const [wsNotice, setWsNotice] = useState<string | null>(null)

  const loadWorkspaceMeta = useCallback(
    async (tok: string) => {
      try {
        const me = await deskApi.me(tok)
        setOperator(me)
      } catch {
        localStorage.removeItem('relaydesk_token')
        navigate('/desk/login', { replace: true })
        return
      }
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

  const navItems = [
    { to: '/desk', label: '会话', icon: Inbox, end: true },
    { to: '/desk/tickets', label: '工单', icon: ClipboardList },
    { to: '/desk/approvals', label: '审批', icon: ShieldCheck, badge: pendingApprovals },
    { to: '/desk/knowledge', label: '知识库', icon: BookOpen },
    { to: '/desk/evals', label: '评测', icon: FlaskConical },
    { to: '/desk/metrics', label: '指标', icon: BarChart3 },
    { to: '/desk/settings', label: '设置', icon: Settings },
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
      localStorage.setItem('relaydesk_token', pair.access_token)
      localStorage.setItem('relaydesk_operator', JSON.stringify(pair.operator))
      setToken(pair.access_token)
      setOperator(pair.operator)
      setWsPopoverOpen(false)
      setWsNotice(null)
    } catch (err: unknown) {
      setWsNotice(err instanceof Error ? err.message : '切换店铺失败')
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
      setWsNotice(err instanceof Error ? err.message : '创建失败')
    } finally {
      setCreatingWs(false)
    }
  }

  const handleLogout = () => {
    localStorage.removeItem('relaydesk_token')
    localStorage.removeItem('relaydesk_operator')
    navigate('/desk/login')
  }

  return (
    <div className="flex h-screen bg-[#F8F8FA] text-zinc-900">
      {/* Compact Left Navigation Rail */}
      <nav className="relative flex w-20 shrink-0 flex-col items-center border-r border-zinc-200/80 bg-white py-3.5">
        <Link to="/desk" title="RelayDesk" className="transition-transform hover:scale-105">
          <img src="/icons/chat.svg" alt="RelayDesk" className="h-9 w-9" />
        </Link>

        {/* Multi-Store / Workspace Switcher Button */}
        <button
          type="button"
          onClick={() => setWsPopoverOpen((v) => !v)}
          title={`当前店铺：${currentWs?.name ?? '默认店铺'}（点击切换）`}
          className="mt-2.5 flex w-14 flex-col items-center gap-0.5 rounded-xl border border-zinc-200/80 bg-zinc-50/80 px-1 py-1.5 text-[10px] font-medium text-zinc-700 transition hover:border-indigo-300 hover:bg-indigo-50/50 hover:text-indigo-700"
        >
          <Building2 className="h-3.5 w-3.5 text-indigo-600" />
          <span className="max-w-full truncate">
            {currentWs?.slug === 'default'
              ? '旗舰店'
              : currentWs?.name
                ? currentWs.name.slice(0, 4)
                : '旗舰店'}
          </span>
        </button>

        {/* Workspace Switcher Popover */}
        {wsPopoverOpen && (
          <div className="absolute top-14 left-20 z-50 w-72 rounded-2xl border border-zinc-200 bg-white p-3.5 shadow-xl">
            <div className="flex items-center justify-between border-b border-zinc-100 pb-2">
              <span className="text-xs font-semibold text-zinc-900">切换店铺 / 工作空间</span>
              <button type="button" onClick={() => setWsPopoverOpen(false)}>
                <X className="h-3.5 w-3.5 text-zinc-400" />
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
                      'flex w-full items-center justify-between rounded-xl px-3 py-2 text-left text-xs transition',
                      active
                        ? 'bg-indigo-50 font-semibold text-indigo-700'
                        : 'text-zinc-700 hover:bg-zinc-50',
                    )}
                  >
                    <div className="min-w-0">
                      <div className="truncate">{w.name}</div>
                      <div className="text-[10px] text-zinc-400">
                        {w.role === 'admin' ? '管理员' : w.role === 'operator' ? '坐席' : '观察员'}
                      </div>
                    </div>
                    {active && <Check className="h-3.5 w-3.5 shrink-0 text-indigo-600" />}
                  </button>
                )
              })}
            </div>

            {operator?.role === 'admin' && (
              <form onSubmit={(e) => void handleCreateWorkspace(e)} className="mt-3 border-t border-zinc-100 pt-2.5">
                <div className="mb-1.5 text-[11px] font-medium text-zinc-500">新建独立店铺空间</div>
                <div className="flex gap-1.5">
                  <input
                    value={newWsName}
                    onChange={(e) => setNewWsName(e.target.value)}
                    placeholder="如：海外数码专营店"
                    className="min-w-0 flex-1 rounded-lg border border-zinc-200 px-2.5 py-1.5 text-xs focus:border-indigo-400 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={creatingWs || !newWsName.trim()}
                    className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-zinc-900 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 disabled:opacity-40"
                  >
                    <Plus className="h-3.5 w-3.5" />
                    创建
                  </button>
                </div>
              </form>
            )}
          </div>
        )}

        <div className="mt-4 flex flex-1 flex-col gap-1">
          {navItems.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) =>
                  cn(
                    'relative flex w-14 flex-col items-center gap-1 rounded-xl py-2 text-[11px] font-medium transition-colors',
                    isActive
                      ? 'bg-indigo-50 text-indigo-700'
                      : 'text-zinc-500 hover:bg-zinc-100 hover:text-zinc-900',
                  )
                }
              >
                <Icon className="h-4 w-4" />
                <span>{item.label}</span>
                {item.badge ? (
                  <span className="absolute right-1.5 top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-amber-500 px-1 text-[10px] font-semibold text-white tabular-nums">
                    {item.badge}
                  </span>
                ) : null}
              </NavLink>
            )
          })}
        </div>

        <div className="flex flex-col items-center gap-2 border-t border-zinc-200/80 pt-3">
          {import.meta.env.VITE_APP_MODE !== 'desk' && (
            <Link
              to="/chat"
              title="访客对话演示端"
              className="flex h-10 w-10 items-center justify-center rounded-xl text-zinc-500 hover:bg-zinc-100 hover:text-indigo-600"
            >
              <MessageCircle className="h-4 w-4" />
            </Link>
          )}
          <button
            type="button"
            onClick={handleLogout}
            title={`退出 (${operator?.email ?? ''})`}
            className="flex h-10 w-10 items-center justify-center rounded-xl text-zinc-500 hover:bg-rose-50 hover:text-rose-700"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </nav>

      <div key={operator?.workspace_id ?? 'ws'} className="min-w-0 flex-1 overflow-hidden">
        <Outlet context={{ token, operator }} />
      </div>
    </div>
  )
}
