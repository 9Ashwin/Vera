export function conversationStatusMeta(
  status: string,
  assignedOperatorId?: string | null,
  locale: 'zh' | 'en' = 'zh',
): { label: string; dot: string } {
  switch (status) {
    case 'human_handling':
      return assignedOperatorId
        ? { label: locale === 'en' ? 'Human Handling' : '人工接待中', dot: 'bg-[var(--primary)]' }
        : { label: locale === 'en' ? 'Awaiting Agent' : '待人工接入', dot: 'bg-[var(--warning)]' }
    case 'awaiting_approval':
      return { label: locale === 'en' ? 'Pending Approval' : '待审批', dot: 'bg-[var(--warning)]' }
    case 'awaiting_confirmation':
      return { label: locale === 'en' ? 'Awaiting Buyer' : '待客户确认', dot: 'bg-[var(--primary)]' }
    case 'resolved':
      return { label: locale === 'en' ? 'Resolved' : '已解决', dot: 'bg-[var(--success)]' }
    case 'ai_handling':
    default:
      return { label: locale === 'en' ? 'AI Handling' : 'AI 接待中', dot: 'bg-[var(--success)]' }
  }
}

export function ticketStatusLabel(status: string, locale: 'zh' | 'en' = 'zh'): string {
  switch (status) {
    case 'resolved':
      return locale === 'en' ? 'Resolved' : '已解决'
    case 'in_progress':
      return locale === 'en' ? 'In Progress' : '处理中'
    case 'open':
      return locale === 'en' ? 'Open' : '待处理'
    case 'closed':
      return locale === 'en' ? 'Closed' : '已关闭'
    default:
      return status
  }
}

export function channelBadgeLabel(kind?: string, locale: 'zh' | 'en' = 'zh'): string {
  switch (kind) {
    case 'web_widget':
      return locale === 'en' ? 'Widget' : '网站挂件'
    case 'wecom':
      return locale === 'en' ? 'WeCom' : '企微'
    case 'feishu':
      return locale === 'en' ? 'Feishu' : '飞书'
    case 'wechat_mp':
      return locale === 'en' ? 'WeChat OA' : '公众号'
    case 'webhook':
      return locale === 'en' ? 'Webhook' : '外部渠道'
    default:
      return locale === 'en' ? 'Web' : '网页'
  }
}
