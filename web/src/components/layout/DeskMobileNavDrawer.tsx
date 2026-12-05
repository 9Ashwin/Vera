import { Link } from 'react-router-dom'
import { Check, LogOut, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { OperatorProfile, Principal, WorkspaceMembership } from '@/lib/types'
import { UserAvatar } from '@vera/ui'
import { cn } from '@/components/ui'

interface DeskMobileNavDrawerProps {
  open: boolean
  onClose: () => void
  workspaces: WorkspaceMembership[]
  operator: Principal | null
  profile: OperatorProfile | null
  roleLabel: string
  onSwitchWorkspace: (workspaceId: string) => void
  onLogout: () => void
  sidebarLinks: React.ReactNode
}

export function DeskMobileNavDrawer({
  open,
  onClose,
  workspaces,
  operator,
  profile,
  roleLabel,
  onSwitchWorkspace,
  onLogout,
  sidebarLinks,
}: DeskMobileNavDrawerProps) {
  const { t } = useI18n()
  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex md:hidden">
      <div className="vera-backdrop fixed inset-0" onClick={onClose} />
      <aside className="vera-drawer-left relative z-10 flex h-full w-[264px] max-w-[84vw] flex-col border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] text-[var(--sidebar-foreground)] shadow-2xl">
        <div className="flex h-[52px] items-center justify-between border-b border-[var(--sidebar-border)] px-3.5">
          <Link to="/desk" onClick={onClose} className="flex items-center gap-2.5">
            <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 object-contain" />
            <span className="text-[15.5px] font-semibold tracking-[-0.02em] text-[var(--foreground)]">Vera</span>
          </Link>
          <button
            type="button"
            onClick={onClose}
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
                    onClick={() => onSwitchWorkspace(w.id)}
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

        {sidebarLinks}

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
                <div className="truncate text-[11.5px] text-[var(--muted-foreground)]">{roleLabel}</div>
              </div>
            </div>
            <button
              type="button"
              onClick={onLogout}
              title={t('nav.logout')}
              className="inline-flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--error-surface)] hover:text-[var(--error-foreground)]"
            >
              <LogOut className="h-4 w-4" />
            </button>
          </div>
        </div>
      </aside>
    </div>
  )
}
