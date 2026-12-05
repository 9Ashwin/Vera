import { NavLink } from 'react-router-dom'
import { cn } from '@/components/ui'
import type { DeskNavGroup } from './deskNavBuilders'

export function DeskSidebarLinks({
  groups,
  collapsed,
  onItemClick,
}: {
  groups: DeskNavGroup[]
  collapsed: boolean
  onItemClick?: () => void
}) {
  return (
    <div className={cn('flex-1 space-y-4 overflow-y-auto py-3', collapsed ? 'px-2' : 'px-2.5')}>
      {groups.map((group) => (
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
}
