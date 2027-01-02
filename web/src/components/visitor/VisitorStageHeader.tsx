import {
  CheckCircle2,
  Clock,
  Headphones,
  MessageSquarePlus,
  Package,
  Star,
  X,
} from 'lucide-react'
import { useI18n } from '@/i18n'
import type { Conversation, PublicWidgetConfig, VisitorQueueStatus } from '@/lib/types'
import { UserAvatar } from '@vera/ui'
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
  queueStatus: VisitorQueueStatus | null
  leavingMsg: boolean
  notice: string | null
  hasMessages?: boolean
  onOpenOrderPicker: () => void
  onDirectHandoff: () => Promise<void>
  onStartNewChat?: () => Promise<unknown>
  onOpenCsat: () => void
  onLeaveOfflineMessage: () => Promise<void>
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
  queueStatus,
  leavingMsg,
  notice,
  hasMessages = false,
  onOpenOrderPicker,
  onDirectHandoff,
  onStartNewChat,
  onOpenCsat,
  onLeaveOfflineMessage,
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
          {!compactHeader && (
            <button
              type="button"
              onClick={onOpenOrderPicker}
              className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
              title={t('visitor.sendOrder')}
              aria-label={t('visitor.sendOrder')}
            >
              <Package className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">{t('visitor.sendOrder')}</span>
            </button>
          )}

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

          {onStartNewChat && (activeConv?.status === 'human_handling' || hasMessages) && (
            <button
              type="button"
              onClick={() => void onStartNewChat()}
              className={cn(
                'inline-flex h-7 cursor-pointer items-center rounded-lg text-[12px] font-medium text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]',
                compactHeader ? 'w-7 justify-center' : 'gap-1.5 px-2',
              )}
              title={t('visitor.newChatTitle')}
              aria-label={t('visitor.newChatTitle')}
            >
              <MessageSquarePlus className="h-3.5 w-3.5" />
              {!compactHeader && <span className="hidden sm:inline">{t('visitor.newChat')}</span>}
            </button>
          )}

          <button
            type="button"
            onClick={onOpenCsat}
            className="inline-flex h-7 w-7 cursor-pointer items-center justify-center rounded-lg text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]"
            title={t('visitor.rateBtnTitle')}
            aria-label={t('visitor.rateBtnTitle')}
          >
            <Star className="h-3.5 w-3.5" />
          </button>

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
            <div className="flex shrink-0 items-center gap-1.5">
              {onStartNewChat && (
                <button
                  type="button"
                  onClick={() => void onStartNewChat()}
                  className="shrink-0 cursor-pointer rounded-lg border border-[var(--border)] bg-[var(--card)] px-2.5 py-1 text-[12px] font-medium text-[var(--foreground)] transition-colors hover:bg-[var(--accent)]"
                >
                  {t('visitor.returnToAiBtn')}
                </button>
              )}
              <button
                type="button"
                disabled={leavingMsg}
                onClick={() => void onLeaveOfflineMessage()}
                className="shrink-0 cursor-pointer rounded-lg border border-[var(--warning-border)] bg-[var(--card)] px-2.5 py-1 text-[12px] font-medium text-[var(--warning-foreground)] transition-colors hover:bg-[var(--accent)] disabled:opacity-50"
              >
                {leavingMsg ? t('visitor.leavingOfflineBtn') : t('visitor.leaveOfflineBtn')}
              </button>
            </div>
          )}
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
