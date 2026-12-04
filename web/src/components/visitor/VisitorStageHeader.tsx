import {
  CheckCircle2,
  Clock,
  Eraser,
  Headphones,
  History,
  Package,
  Star,
  X,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import type { Conversation, PublicWidgetConfig, VisitorQueueStatus } from '@/lib/types'
import { UserAvatar } from '@/components/Avatar'
import { cn } from '@/components/ui'

interface VisitorStageHeaderProps {
  embedMode: boolean
  floatingWidget?: boolean
  widgetCfg: PublicWidgetConfig | null
  brandName: string
  activeConv: Conversation | null
  liveOperatorName: string
  statusDotClass: string
  statusText: string
  clearingContext: boolean
  queueStatus: VisitorQueueStatus | null
  leavingMsg: boolean
  csatSubmitted: boolean
  notice: string | null
  onOpenHistory: () => void
  onOpenOrderPicker: () => void
  onDirectHandoff: () => Promise<void>
  onClearContext: () => Promise<void>
  onOpenCsat: () => void
  onLeaveOfflineMessage: () => Promise<void>
  onNewConversation: () => Promise<void>
  onDismissNotice: () => void
  onCloseWidget?: () => void
}

export function VisitorStageHeader({
  embedMode,
  floatingWidget = false,
  widgetCfg,
  brandName,
  activeConv,
  liveOperatorName,
  statusDotClass,
  statusText,
  clearingContext,
  queueStatus,
  leavingMsg,
  csatSubmitted,
  notice,
  onOpenHistory,
  onOpenOrderPicker,
  onDirectHandoff,
  onClearContext,
  onOpenCsat,
  onLeaveOfflineMessage,
  onNewConversation,
  onDismissNotice,
  onCloseWidget,
}: VisitorStageHeaderProps) {
  const { t } = useI18n()
  const compactHeader = embedMode || floatingWidget
  const resolvedTitle =
    activeConv?.status === 'human_handling' && liveOperatorName ? liveOperatorName : brandName

  return (
    <>
      {/* Topbar */}
      <header
        className={cn(
          'z-20 flex h-[54px] shrink-0 items-center justify-between gap-2',
          compactHeader
            ? 'border-b border-[var(--border)] bg-[var(--card)] px-3.5'
            : 'surface-glass px-4 sm:px-6',
        )}
      >
        <div className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
          {!compactHeader && (
            <button
              type="button"
              onClick={onOpenHistory}
              aria-label={t('visitor.openMenuAria')}
              className="inline-flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] lg:hidden"
            >
              <History className="h-4 w-4" />
            </button>
          )}
          {compactHeader ? (
            <img src="/icons/vera-icon.png" alt="Vera" className="h-7 w-7 shrink-0 object-contain" />
          ) : (
            <UserAvatar
              src={widgetCfg?.bot_avatar_url || 'preset:bot-indigo'}
              name={brandName}
              size="sm"
              status="online"
            />
          )}
          {compactHeader ? (
            <div className="min-w-0 flex-1 leading-tight">
              <div className="truncate text-[13px] font-semibold text-[var(--foreground)]">
                {resolvedTitle}
              </div>
              <div className="mt-0.5 flex items-center gap-1.5 text-[11px] text-[var(--muted-foreground)]">
                <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', statusDotClass)} />
                <span className="truncate">{statusText}</span>
              </div>
            </div>
          ) : (
            <div className="min-w-0 flex-1 overflow-hidden">
              <div className="flex min-w-0 items-center gap-2">
                <span className="truncate text-[13.5px] font-semibold leading-tight text-[var(--foreground)]">
                  {resolvedTitle}
                </span>
                <span className="inline-flex min-w-0 items-center gap-1.5 text-[11.5px] text-[var(--muted-foreground)]">
                  <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', statusDotClass)} />
                  <span className="hidden truncate sm:inline">{statusText}</span>
                </span>
              </div>
            </div>
          )}
        </div>

        <div className="flex shrink-0 items-center gap-0.5">
          <button
            type="button"
            onClick={onOpenOrderPicker}
            className={cn(
              'inline-flex h-7 cursor-pointer items-center rounded-lg text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
              compactHeader ? 'w-7 justify-center' : 'gap-1.5 px-2',
            )}
            title={t('visitor.sendOrder')}
            aria-label={t('visitor.sendOrder')}
          >
            <Package className="h-3.5 w-3.5" />
            {!compactHeader && <span className="hidden sm:inline">{t('visitor.sendOrder')}</span>}
          </button>

          {activeConv?.status !== 'human_handling' && (
            <button
              type="button"
              onClick={() => void onDirectHandoff()}
              className={cn(
                'inline-flex h-7 cursor-pointer items-center rounded-lg text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
                compactHeader ? 'w-7 justify-center' : 'gap-1.5 px-2',
              )}
              title={t('visitor.requestHumanTitle')}
              aria-label={t('visitor.requestHumanTitle')}
            >
              <Headphones className="h-3.5 w-3.5" />
              {!compactHeader && <span className="hidden sm:inline">{t('visitor.requestHuman')}</span>}
            </button>
          )}

          <button
            type="button"
            disabled={clearingContext || !activeConv}
            onClick={() => void onClearContext()}
            className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)] disabled:opacity-40"
            title={t('visitor.clearContext')}
            aria-label={t('visitor.clearContext')}
          >
            <Eraser className="h-3.5 w-3.5" />
          </button>

          <button
            type="button"
            onClick={onOpenCsat}
            className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
            title={t('visitor.rateBtnTitle')}
            aria-label={t('visitor.rateBtnTitle')}
          >
            <Star className="h-3.5 w-3.5" />
          </button>

          {(embedMode || floatingWidget) && (
            <button
              type="button"
              onClick={onOpenHistory}
              className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
              title={t('visitor.historyBtnTitle')}
              aria-label={t('visitor.historyBtnTitle')}
            >
              <History className="h-3.5 w-3.5" />
            </button>
          )}

          {floatingWidget && onCloseWidget && (
            <button
              type="button"
              onClick={onCloseWidget}
              className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
              title={t('visitor.widgetCloseTitle')}
              aria-label={t('visitor.widgetCloseTitle')}
            >
              <X className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      </header>

      {/* Live Queue / Operator Claimed Banner */}
      {activeConv?.status === 'human_handling' && (
        <div
          className={cn(
            'flex shrink-0 items-center justify-between gap-3 border-b px-4 py-2 text-[12.5px] sm:px-6',
            activeConv.assigned_operator_id
              ? 'border-[var(--primary)]/20 bg-[var(--primary)]/8 text-[var(--foreground)]'
              : 'border-[var(--warning)]/25 bg-[var(--warning-surface)] text-[var(--warning-foreground)]',
          )}
        >
          <div className="flex min-w-0 items-center gap-2">
            {activeConv.assigned_operator_id ? (
              <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[var(--primary)]" />
            ) : (
              <Clock className="h-3.5 w-3.5 shrink-0" />
            )}
            <span className="truncate">
              {activeConv.assigned_operator_id
                ? t('visitor.queueConnectedBanner', {
                    name: liveOperatorName ? ` (${liveOperatorName})` : '',
                  })
                : queueStatus && queueStatus.queue_position > 0
                  ? t('visitor.queuePositionBanner', {
                      group: queueStatus.skill_group_name,
                      position: queueStatus.queue_position,
                      offline:
                        queueStatus.online_operators_count === 0 ? t('visitor.queueNoOnline') : '',
                    })
                  : t('visitor.queueWaitingDefault')}
            </span>
          </div>
          {!activeConv.assigned_operator_id && (
            <button
              type="button"
              disabled={leavingMsg}
              onClick={() => void onLeaveOfflineMessage()}
              className="shrink-0 cursor-pointer rounded-lg border border-[var(--warning)]/35 bg-[var(--card)] px-2.5 py-1 text-[12px] font-medium text-[var(--warning-foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
            >
              {leavingMsg ? t('visitor.leavingOfflineBtn') : t('visitor.leaveOfflineBtn')}
            </button>
          )}
        </div>
      )}

      {/* Resolved Banner */}
      {activeConv?.status === 'resolved' && (
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-[var(--border)] bg-[var(--secondary)] px-4 py-2 text-[12.5px] text-[var(--muted-foreground)] sm:px-6">
          <span className="flex items-center gap-2">
            <CheckCircle2 className="h-3.5 w-3.5 shrink-0 text-[var(--success)]" />
            {t('visitor.resolvedBanner')}
          </span>
          <div className="flex shrink-0 items-center gap-3">
            {!csatSubmitted && (
              <button
                type="button"
                onClick={onOpenCsat}
                className="cursor-pointer font-medium text-[var(--primary)] transition-colors hover:underline"
              >
                {t('visitor.rateSessionLink')}
              </button>
            )}
            <button
              type="button"
              onClick={() => void onNewConversation()}
              className="cursor-pointer rounded-lg bg-[var(--primary)] px-2.5 py-1 text-[12px] font-medium text-[var(--primary-foreground)] transition-[filter] hover:brightness-105"
            >
              {t('visitor.newChat')}
            </button>
          </div>
        </div>
      )}

      {/* Ephemeral Notice Strip */}
      {notice && (
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-[var(--primary)]/20 bg-[var(--primary)]/8 px-4 py-2 text-[12.5px] text-[var(--foreground)] sm:px-6">
          <span className="truncate">{notice}</span>
          <button
            type="button"
            onClick={onDismissNotice}
            className="shrink-0 cursor-pointer rounded p-0.5 text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)]"
            aria-label={t('common.close')}
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      )}
    </>
  )
}
