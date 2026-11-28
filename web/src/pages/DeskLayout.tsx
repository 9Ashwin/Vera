import { useEffect, useState } from 'react'
import { Link, NavLink, Outlet, useNavigate } from 'react-router-dom'
import {
  BarChart3,
  BookOpen,
  ClipboardList,
  FlaskConical,
  Headphones,
  Inbox,
  LogOut,
  MessageCircle,
  ShieldCheck,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import type { Principal } from '@/lib/types'
import { cn } from '@/components/ui'

export function DeskLayout() {
  const navigate = useNavigate()
  const [operator, setOperator] = useState<Principal | null>(null)
  const [pendingApprovals, setPendingApprovals] = useState(0)
  const token = localStorage.getItem('relaydesk_token') ?? ''

  useEffect(() => {
    if (!token) {
      navigate('/desk/login', { replace: true })
      return
    }
    deskApi
      .me(token)
      .then((me) => setOperator(me))
      .catch(() => {
        localStorage.removeItem('relaydesk_token')
        navigate('/desk/login', { replace: true })
      })

    deskApi
      .listApprovals(token, 'pending')
      .then((list) => setPendingApprovals(list.length))
      .catch(() => {})
  }, [token, navigate])

  const navItems = [
    { to: '/desk', label: '会话', icon: Inbox, end: true },
    { to: '/desk/tickets', label: '工单', icon: ClipboardList },
    { to: '/desk/approvals', label: '审批', icon: ShieldCheck, badge: pendingApprovals },
    { to: '/desk/knowledge', label: '知识库', icon: BookOpen },
    { to: '/desk/evals', label: '评测', icon: FlaskConical },
    { to: '/desk/metrics', label: '指标', icon: BarChart3 },
  ]

  const handleLogout = () => {
    localStorage.removeItem('relaydesk_token')
    localStorage.removeItem('relaydesk_operator')
    navigate('/desk/login')
  }

  return (
    <div className="flex h-screen bg-slate-50 text-slate-900">
      {/* Compact Left Navigation Rail */}
      <nav className="flex w-20 shrink-0 flex-col items-center border-r border-slate-200 bg-white py-3">
        <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-teal-700 text-white">
          <Headphones className="h-5 w-5" />
        </div>
        <div className="mt-6 flex flex-1 flex-col gap-1.5">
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
                      ? 'bg-teal-50 text-teal-800'
                      : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900',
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

        <div className="flex flex-col items-center gap-2 border-t border-slate-200 pt-3">
          <Link
            to="/chat"
            title="访客对话演示端"
            className="flex h-10 w-10 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 hover:text-teal-700"
          >
            <MessageCircle className="h-4 w-4" />
          </Link>
          <button
            type="button"
            onClick={handleLogout}
            title={`退出 (${operator?.email ?? ''})`}
            className="flex h-10 w-10 items-center justify-center rounded-xl text-slate-500 hover:bg-rose-50 hover:text-rose-700"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </nav>

      <div className="min-w-0 flex-1 overflow-hidden">
        <Outlet context={{ token, operator }} />
      </div>
    </div>
  )
}
