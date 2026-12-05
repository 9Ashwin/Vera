import { Check, Plus, X } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { Principal, WorkspaceMembership } from '@/lib/types'
import { PopoverPanel } from '@vera/ui'
import { cn } from '@/components/ui'

interface DeskWorkspacePopoverProps {
  open: boolean
  onClose: () => void
  popoverOffsetClass: string
  wsNotice: string | null
  workspaces: WorkspaceMembership[]
  operator: Principal | null
  newWsName: string
  creatingWs: boolean
  renderRoleLabel: (role?: string) => string
  onSwitchWorkspace: (workspaceId: string) => void
  onChangeNewWsName: (val: string) => void
  onCreateWorkspace: (e: React.FormEvent) => void
}

export function DeskWorkspacePopover({
  open,
  onClose,
  popoverOffsetClass,
  wsNotice,
  workspaces,
  operator,
  newWsName,
  creatingWs,
  renderRoleLabel,
  onSwitchWorkspace,
  onChangeNewWsName,
  onCreateWorkspace,
}: DeskWorkspacePopoverProps) {
  const { t } = useI18n()

  return (
    <PopoverPanel
      open={open}
      onClose={onClose}
      className={cn('absolute top-14 w-72 text-[var(--foreground)]', popoverOffsetClass)}
    >
      <div className="flex items-center justify-between border-b border-[var(--border)] pb-2.5">
        <span className="text-[13px] font-semibold text-[var(--foreground)]">{t('nav.switchStore')}</span>
        <button
          type="button"
          onClick={onClose}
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
              onClick={() => onSwitchWorkspace(w.id)}
              className={cn(
                'flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-left text-[13px] transition-colors',
                active
                  ? 'bg-[var(--accent)] font-medium text-[var(--foreground)]'
                  : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
              )}
            >
              <div className="min-w-0">
                <div className="truncate text-[var(--foreground)]">{w.name}</div>
                <div className="text-[11.5px] text-[var(--muted-foreground)]">{renderRoleLabel(w.role)}</div>
              </div>
              {active && <Check className="h-4 w-4 shrink-0 text-[var(--primary)]" />}
            </button>
          )
        })}
      </div>

      {(operator?.role === 'owner' || operator?.role === 'admin') && (
        <form onSubmit={onCreateWorkspace} className="mt-3 border-t border-[var(--border)] pt-3">
          <div className="mb-1.5 text-[12px] font-medium text-[var(--muted-foreground)]">
            {t('layout.createStoreTitle')}
          </div>
          <div className="flex gap-1.5">
            <input
              value={newWsName}
              onChange={(e) => onChangeNewWsName(e.target.value)}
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
  )
}
