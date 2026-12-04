import { useState } from 'react'
import { Clock, Search } from 'lucide-react'
import { useI18n } from '@/i18n'
import type { Conversation } from '@/lib/types'
import { UserAvatar, cn, formatTime } from '@vera/ui'
import { channelBadgeLabel, conversationStatusMeta } from '@/components/workbench/workbenchLabels'

interface WorkbenchQueueSidebarProps {
  mobilePane: 'list' | 'detail'
  conversations: Conversation[]
  activeId: string
  filter: string
  onChangeFilter: (next: string) => void
  onSelectConversation: (id: string) => void
}

export function WorkbenchQueueSidebar({
  mobilePane,
  conversations,
  activeId,
  filter,
  onChangeFilter,
  onSelectConversation,
}: WorkbenchQueueSidebarProps) {
  const { locale, t } = useI18n()
  const [queueSearch, setQueueSearch] = useState('')

  const visibleConversations = conversations.filter((c) => {
    const q = queueSearch.trim().toLowerCase()
    if (!q) return true
    return (
      (c.visitor_display_name || '').toLowerCase().includes(q) ||
      (c.visitor_external_id || '').toLowerCase().includes(q) ||
      c.id.toLowerCase().includes(q)
    )
  })

  return (
    <section
      className={cn(
        'min-h-0 w-full shrink-0 flex-col overflow-hidden border-r border-[var(--sidebar-border)] bg-[var(--sidebar)] lg:flex lg:w-[272px]',
        mobilePane === 'list' ? 'flex' : 'hidden',
      )}
    >
      <div className="px-3 pb-2.5 pt-3.5">
        <div className="flex items-center justify-between px-1">
          <h2 className="text-[13.5px] font-semibold tracking-[-0.015em] text-[var(--foreground)]">
            {t('wb.title')}
          </h2>
          <span className="text-[11.5px] text-[var(--muted-foreground)] tabular-nums">
            {visibleConversations.length}
          </span>
        </div>
        <div className="relative mt-2.5">
          <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-[var(--muted-foreground)]" />
          <input
            value={queueSearch}
            onChange={(e) => setQueueSearch(e.target.value)}
            placeholder={t('wb.searchPlaceholder')}
            className="h-8 w-full rounded-lg border border-[var(--input)] bg-[var(--card)] pl-8 pr-2.5 text-[12.5px] text-[var(--foreground)] placeholder:text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none focus:ring-2 focus:ring-[var(--ring)]/20"
          />
        </div>
        <div className="mt-2 flex items-center gap-0.5 rounded-lg border border-[var(--border)] bg-[var(--accent)] p-0.5">
          {[
            { id: '', label: t('wb.filterAll') },
            { id: 'human_handling', label: t('wb.filterHuman') },
            { id: 'awaiting_approval', label: t('wb.filterApproval') },
            { id: 'resolved', label: t('wb.filterResolved') },
          ].map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => onChangeFilter(tab.id)}
              className={cn(
                'flex-1 cursor-pointer rounded-md py-1 text-[11.5px] font-medium transition-colors',
                filter === tab.id
                  ? 'bg-[var(--sidebar-row-selected)] text-[var(--foreground)] shadow-2xs ring-1 ring-[var(--border)]/60'
                  : 'text-[var(--muted-foreground)] hover:text-[var(--foreground)]',
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>
      </div>

      <div className="flex-1 space-y-0.5 overflow-y-auto px-2.5 pb-3">
        {visibleConversations.length === 0 && (
          <div className="py-12 text-center text-[12.5px] text-[var(--muted-foreground)]">
            {t('wb.emptyQueue')}
          </div>
        )}
        {visibleConversations.map((c) => {
          const st = conversationStatusMeta(c.status, c.assigned_operator_id, locale)
          const selected = activeId === c.id
          return (
            <button
              key={c.id}
              type="button"
              onClick={() => onSelectConversation(c.id)}
              className={cn(
                'w-full cursor-pointer rounded-lg px-2.5 py-2 text-left transition-colors',
                selected
                  ? 'bg-[var(--sidebar-row-selected)] shadow-2xs ring-1 ring-[var(--border)]/80 dark:shadow-none dark:ring-white/[0.07]'
                  : 'hover:bg-[var(--sidebar-row-hover)]',
              )}
            >
              <div className="flex items-center gap-2.5">
                <UserAvatar
                  name={c.visitor_display_name || c.visitor_external_id || '访客'}
                  size="sm"
                />
                <div className="min-w-0 flex-1">
                  <div className="flex items-center justify-between gap-2">
                    <span
                      className={cn(
                        'truncate text-[13px]',
                        selected
                          ? 'font-medium text-[var(--foreground)]'
                          : 'font-normal text-[var(--foreground)]/90',
                      )}
                    >
                      {c.visitor_display_name || c.visitor_external_id || c.id.slice(0, 8)}
                    </span>
                    <span className="shrink-0 text-[11px] text-[var(--muted-foreground)] tabular-nums">
                      {formatTime(c.updated_at)}
                    </span>
                  </div>
                  <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                    <span className="inline-flex items-center gap-1.5">
                      <span className={cn('h-1.5 w-1.5 rounded-full', st.dot)} />
                      <span>{st.label}</span>
                    </span>
                    <span className="opacity-45">·</span>
                    <span>{channelBadgeLabel(c.channel_kind, locale)}</span>
                    {c.snoozed_until && (
                      <>
                        <span className="opacity-45">·</span>
                        <span className="inline-flex items-center gap-0.5 text-[var(--warning-foreground)]">
                          <Clock className="h-3 w-3" />
                          {t('wb.snoozedBadge')}
                        </span>
                      </>
                    )}
                  </div>
                </div>
              </div>
            </button>
          )
        })}
      </div>
    </section>
  )
}
