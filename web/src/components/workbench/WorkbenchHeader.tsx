import { useEffect, useState } from 'react'
import {
  ArrowLeft,
  CheckCircle2,
  ClipboardList,
  Clock,
  Headphones,
  Loader2,
  PanelRight,
  RotateCcw,
  Scissors,
  Sparkles,
  Wand2,
} from 'lucide-react'
import { deskApi } from '@/lib/api'
import { useI18n } from '@/i18n'
import type { Conversation, DeskMacro, SkillGroup } from '@/lib/types'
import { PopoverPanel, cn } from '@vera/ui'
import { conversationStatusMeta } from '@/components/workbench/workbenchLabels'

interface WorkbenchHeaderProps {
  token: string
  activeId: string
  activeConv: Conversation
  activeVisitorName: string
  busy: boolean
  setBusy: (b: boolean) => void
  assistLoading: boolean
  inspectorOpen: boolean
  onBackToQueue: () => void
  onGenerateAssist: () => void
  onOpenTicketModal: () => void
  onAction: (action: 'claim' | 'return' | 'resolve') => void
  onToggleInspector: () => void
  onRefreshBoth: () => Promise<void>
  onRefreshDetail: () => Promise<void>
  onNotice: (msg: string | null) => void
}

export function WorkbenchHeader({
  token,
  activeId,
  activeConv,
  activeVisitorName,
  busy,
  setBusy,
  assistLoading,
  inspectorOpen,
  onBackToQueue,
  onGenerateAssist,
  onOpenTicketModal,
  onAction,
  onToggleInspector,
  onRefreshBoth,
  onRefreshDetail,
  onNotice,
}: WorkbenchHeaderProps) {
  const { locale, t } = useI18n()
  const [skillGroups, setSkillGroups] = useState<SkillGroup[]>([])
  const [currentSkillGroup, setCurrentSkillGroup] = useState<string>('general')
  const [macros, setMacros] = useState<DeskMacro[]>([])
  const [macroMenuOpen, setMacroMenuOpen] = useState(false)
  const [macroRunningId, setMacroRunningId] = useState<string | null>(null)
  const [snoozeMenuOpen, setSnoozeMenuOpen] = useState(false)

  useEffect(() => {
    if (!token) return
    deskApi.listSkillGroups(token).then(setSkillGroups).catch(() => {})
    deskApi.listMacros(token).then(setMacros).catch(() => {})
  }, [token])

  const activeStatusMeta = conversationStatusMeta(
    activeConv.status,
    activeConv.assigned_operator_id,
    locale,
  )
  const isWaitingForHuman =
    activeConv.status === 'human_handling' && !activeConv.assigned_operator_id
  const isClaimedByHuman =
    activeConv.status === 'human_handling' && Boolean(activeConv.assigned_operator_id)

  const handleExecuteMacro = async (macro: DeskMacro) => {
    if (!token || !activeId || macroRunningId) return
    setMacroRunningId(macro.id)
    setMacroMenuOpen(false)
    try {
      const res = await deskApi.executeMacro(token, activeId, macro.id)
      onNotice(t('wb.macrosRunSuccess', { name: res.macro_name, count: res.executed_steps.length }))
      await onRefreshBoth()
    } catch {
      onNotice(t('wb.macrosRunFailed'))
    } finally {
      setMacroRunningId(null)
    }
  }

  const handleSnooze = async (durationMinutes: number) => {
    if (!token || !activeId || busy) return
    setBusy(true)
    setSnoozeMenuOpen(false)
    try {
      await deskApi.snoozeConversation(token, activeId, durationMinutes)
      onNotice(durationMinutes > 0 ? t('wb.snoozeSuccess') : t('wb.snoozeCleared'))
      await onRefreshBoth()
    } catch {
      onNotice(t('wb.snoozeFailed'))
    } finally {
      setBusy(false)
    }
  }

  const handleClearContext = async () => {
    if (!token || !activeId || busy) return
    setBusy(true)
    try {
      await deskApi.clearContext(token, activeId)
      onNotice(t('wb.clearContextDone'))
      await onRefreshDetail()
    } catch {
      onNotice(t('wb.clearContextFailed'))
    } finally {
      setBusy(false)
    }
  }

  const minutesUntilTomorrowNine = () => {
    const now = new Date()
    const target = new Date(now)
    target.setDate(now.getDate() + 1)
    target.setHours(9, 0, 0, 0)
    return Math.max(60, Math.round((target.getTime() - now.getTime()) / 60000))
  }

  return (
    <header className="surface-glass z-20 flex min-h-[52px] shrink-0 items-center justify-between gap-2 px-3 py-1.5 sm:px-5">
      <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
        <button
          type="button"
          onClick={onBackToQueue}
          className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] lg:hidden"
        >
          <ArrowLeft className="h-3.5 w-3.5" />
          <span>{t('wb.backToQueue')}</span>
        </button>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13.5px] font-semibold leading-tight tracking-[-0.015em] text-[var(--foreground)]">
            {activeVisitorName}
          </div>
          <div className="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
            {activeStatusMeta && (
              <span className="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[11.5px] text-[var(--muted-foreground)]">
                <span className={cn('h-1.5 w-1.5 rounded-full', activeStatusMeta.dot)} />
                {activeStatusMeta.label}
              </span>
            )}
            {skillGroups.length > 0 && (
              <select
                value={currentSkillGroup}
                onChange={(e) => {
                  const next = e.target.value
                  setCurrentSkillGroup(next)
                  if (activeId) {
                    void deskApi.assignSkillGroup(token, activeId, next)
                  }
                }}
                title={t('wb.skillGroupTitle')}
                className="h-5.5 max-w-[128px] shrink-0 cursor-pointer truncate rounded-md border border-[var(--border)] bg-[var(--card)] px-1.5 text-[11px] font-medium text-[var(--muted-foreground)] focus:border-[var(--ring)] focus:outline-none"
              >
                {skillGroups.map((g) => (
                  <option key={g.slug} value={g.slug}>
                    {g.slug === 'general'
                      ? t('wb.skillGeneral')
                      : g.slug === 'after_sales'
                        ? t('wb.skillAfterSales')
                        : g.slug === 'vip'
                          ? t('wb.skillVip')
                          : g.name}
                  </option>
                ))}
              </select>
            )}
            {activeConv.snoozed_until && (
              <span className="inline-flex items-center gap-1 rounded-md border border-[var(--warning)]/25 bg-[var(--warning-surface)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--warning-foreground)]">
                <Clock className="h-2.5 w-2.5" />
                {t('wb.snoozedBadge')}
              </span>
            )}
            {Array.isArray(activeConv.tags) &&
              activeConv.tags.slice(0, 3).map((tag) => (
                <span
                  key={tag}
                  className="rounded-md bg-[var(--accent)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--muted-foreground)]"
                >
                  #{tag}
                </span>
              ))}
          </div>
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-0.5">
        <div className="relative">
          <button
            type="button"
            disabled={!!macroRunningId}
            title={t('wb.macros')}
            aria-label={t('wb.macros')}
            onClick={() => {
              setSnoozeMenuOpen(false)
              setMacroMenuOpen((v) => !v)
            }}
            className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
          >
            {macroRunningId ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Wand2 className="h-3.5 w-3.5" />
            )}
            <span className="hidden 2xl:inline">{t('wb.macros')}</span>
          </button>
          <PopoverPanel
            open={macroMenuOpen}
            onClose={() => setMacroMenuOpen(false)}
            className="absolute right-0 top-full mt-1.5 w-72 rounded-xl p-1.5"
          >
            {macros.length === 0 ? (
              <div className="px-3 py-2 text-xs text-[var(--muted-foreground)]">
                {t('wb.macrosEmpty')}
              </div>
            ) : (
              <div className="space-y-0.5">
                {macros.map((m) => (
                  <button
                    key={m.id}
                    type="button"
                    onClick={() => void handleExecuteMacro(m)}
                    className="flex w-full cursor-pointer flex-col rounded-lg px-2.5 py-2 text-left transition-colors hover:bg-[var(--accent)]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate text-xs font-medium text-[var(--foreground)]">
                        {m.name}
                      </span>
                      <span className="shrink-0 text-[10px] text-[var(--muted-foreground)]">
                        {t('wb.macrosSteps', { count: m.actions.length })}
                      </span>
                    </div>
                    {m.description && (
                      <span className="mt-0.5 line-clamp-2 text-[11px] text-[var(--muted-foreground)]">
                        {m.description}
                      </span>
                    )}
                  </button>
                ))}
              </div>
            )}
          </PopoverPanel>
        </div>

        <div className="relative">
          <button
            type="button"
            disabled={busy}
            title={t('wb.snooze')}
            aria-label={t('wb.snooze')}
            onClick={() => {
              setMacroMenuOpen(false)
              setSnoozeMenuOpen((v) => !v)
            }}
            className={cn(
              'inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium transition-colors disabled:opacity-50',
              activeConv.snoozed_until
                ? 'bg-[var(--warning-surface)] text-[var(--warning-foreground)]'
                : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
            )}
          >
            <Clock className="h-3.5 w-3.5" />
            <span className="hidden 2xl:inline">{t('wb.snooze')}</span>
          </button>
          <PopoverPanel
            open={snoozeMenuOpen}
            onClose={() => setSnoozeMenuOpen(false)}
            className="absolute right-0 top-full mt-1.5 w-44 rounded-xl p-1.5"
          >
            <div className="space-y-0.5">
              <button
                type="button"
                onClick={() => void handleSnooze(30)}
                className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                <span>{t('wb.snooze30m')}</span>
              </button>
              <button
                type="button"
                onClick={() => void handleSnooze(120)}
                className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                <span>{t('wb.snooze2h')}</span>
              </button>
              <button
                type="button"
                onClick={() => void handleSnooze(minutesUntilTomorrowNine())}
                className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
              >
                <span>{t('wb.snoozeTomorrow')}</span>
              </button>
              {activeConv.snoozed_until && (
                <>
                  <div className="my-1 h-px bg-[var(--border)]" />
                  <button
                    type="button"
                    onClick={() => void handleSnooze(0)}
                    className="flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs font-medium text-[var(--warning-foreground)] transition-colors hover:bg-[var(--warning-surface)]"
                  >
                    <span>{t('wb.snoozeClear')}</span>
                  </button>
                </>
              )}
            </div>
          </PopoverPanel>
        </div>

        <button
          type="button"
          disabled={busy}
          onClick={() => void handleClearContext()}
          title={t('wb.clearContext')}
          aria-label={t('wb.clearContext')}
          className="inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
        >
          <Scissors className="h-3.5 w-3.5" />
        </button>

        <button
          type="button"
          disabled={assistLoading}
          onClick={onGenerateAssist}
          className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] disabled:opacity-50"
        >
          {assistLoading ? (
            <Loader2 className="h-3.5 w-3.5 animate-spin text-[var(--primary)]" />
          ) : (
            <Sparkles className="h-3.5 w-3.5 text-[var(--primary)]" />
          )}
          <span className="hidden sm:inline">{t('wb.aiAssist')}</span>
        </button>
        <button
          type="button"
          onClick={onOpenTicketModal}
          className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
        >
          <ClipboardList className="h-3.5 w-3.5" />
          <span className="hidden sm:inline">{t('wb.toTicket')}</span>
        </button>
        {activeConv.status === 'human_handling' && (
          <button
            type="button"
            disabled={busy}
            onClick={() => onAction('return')}
            className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 whitespace-nowrap rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span className="hidden sm:inline">{t('wb.returnAI')}</span>
          </button>
        )}
        {activeConv.status !== 'resolved' && !isClaimedByHuman && (
          <button
            type="button"
            disabled={busy}
            onClick={() => onAction('claim')}
            className="ml-1 inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-2.5 text-[12px] font-medium text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.97]"
          >
            <Headphones className="h-3.5 w-3.5" />
            {isWaitingForHuman ? t('wb.claimNow') : t('wb.claim')}
          </button>
        )}
        {isClaimedByHuman && (
          <button
            type="button"
            disabled={busy}
            onClick={() => onAction('resolve')}
            className="ml-1 inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border border-[var(--primary)] bg-[var(--primary)] px-2.5 text-[12px] font-medium text-[var(--primary-foreground)] shadow-2xs inset-shadow-[0_1px_rgb(255_255_255/16%)] transition-[filter,transform] hover:brightness-105 active:scale-[0.97]"
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
            {t('wb.resolve')}
          </button>
        )}
        {!isClaimedByHuman && activeConv.status !== 'resolved' && (
          <button
            type="button"
            disabled={busy}
            onClick={() => onAction('resolve')}
            title={t('wb.resolve')}
            aria-label={t('wb.resolve')}
            className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--success-foreground)]"
          >
            <CheckCircle2 className="h-3.5 w-3.5" />
          </button>
        )}
        <div className="mx-1 h-4 w-px bg-[var(--border)]" />
        <button
          type="button"
          onClick={onToggleInspector}
          title={inspectorOpen ? t('common.close') : t('wb.tabCustomer')}
          aria-label={inspectorOpen ? t('common.close') : t('wb.tabCustomer')}
          className={cn(
            'flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg transition-colors',
            inspectorOpen
              ? 'bg-[var(--accent)] text-[var(--foreground)]'
              : 'text-[var(--muted-foreground)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]',
          )}
        >
          <PanelRight className="h-4 w-4" />
        </button>
      </div>
    </header>
  )
}
