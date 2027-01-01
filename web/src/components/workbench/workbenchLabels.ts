import { translate, type Locale } from '@/i18n'

export function conversationStatusMeta(
  status: string,
  assignedOperatorId?: string | null,
  locale: Locale = 'zh',
): { label: string; dot: string } {
  switch (status) {
    case 'human_handling':
      return assignedOperatorId
        ? { label: translate(locale, 'wb.statusHumanHandling'), dot: 'bg-[var(--primary)]' }
        : { label: translate(locale, 'wb.statusWaitingHuman'), dot: 'bg-[var(--warning)]' }
    case 'awaiting_approval':
      return { label: translate(locale, 'wb.statusAwaitingApproval'), dot: 'bg-[var(--warning)]' }
    case 'awaiting_confirmation':
      return { label: translate(locale, 'wb.statusAwaitingConfirm'), dot: 'bg-[var(--primary)]' }
    case 'resolved':
      return { label: translate(locale, 'wb.statusResolved'), dot: 'bg-[var(--success)]' }
    case 'ai_handling':
    default:
      return { label: translate(locale, 'wb.statusAiHandling'), dot: 'bg-[var(--success)]' }
  }
}

export function ticketStatusLabel(status: string, locale: Locale = 'zh'): string {
  switch (status) {
    case 'resolved':
      return translate(locale, 'tickets.statusResolved')
    case 'in_progress':
      return translate(locale, 'tickets.statusInProgress')
    case 'open':
      return translate(locale, 'tickets.statusOpen')
    case 'closed':
      return locale === 'en' ? 'Closed' : '已关闭'
    default:
      return status
  }
}

export function channelBadgeLabel(kind?: string, locale: Locale = 'zh'): string {
  switch (kind) {
    case 'web_widget':
      return translate(locale, 'wb.channelWidget')
    case 'wecom':
      return translate(locale, 'wb.channelWecom')
    case 'feishu':
      return translate(locale, 'wb.channelFeishu')
    case 'wechat_mp':
      return translate(locale, 'wb.channelWechatMp')
    case 'qiyu':
      return translate(locale, 'settings.chQiyu')
    case 'webhook':
      return translate(locale, 'wb.channelWebhook')
    default:
      return translate(locale, 'wb.channelWeb')
  }
}
