import type {
  AssistSuggestion,
  ChatMessage,
  CRMProfileResponse,
  HandoffPackage,
  ToolExecutionRecord,
  VisitorInsightsBundle,
} from './types'

export interface StructuredSessionSummary {
  background: string
  customer_issue: string
  progress: string
  resolution: string
}

export interface AssistWithSummary extends AssistSuggestion {
  structured_summary?: StructuredSessionSummary
}

export function buildSessionSummaryDraft({
  locale,
  assist,
  crm,
  insights,
  handoffPkg,
  toolTrace,
  messages,
}: {
  locale: 'zh' | 'en'
  assist?: AssistWithSummary | null
  crm?: CRMProfileResponse | null
  insights?: VisitorInsightsBundle | null
  handoffPkg?: HandoffPackage | null
  toolTrace?: ToolExecutionRecord[]
  messages?: ChatMessage[]
}): StructuredSessionSummary {
  const aiSum = assist?.structured_summary
  const en = locale === 'en'

  const primaryOrder = crm?.orders?.[0]
  const visitorLabel =
    crm?.visitor.display_name || crm?.visitor.external_id || (en ? 'Customer' : '访客')
  const defaultBackground = primaryOrder
    ? en
      ? `${visitorLabel} (${crm?.visitor.tier || 'Standard'}) · Order ${primaryOrder.order_id} (${primaryOrder.item_name}, ¥${Number(primaryOrder.amount_cny ?? 0).toFixed(2)}, ${primaryOrder.status})`
      : `${visitorLabel}（${crm?.visitor.tier || '普通会员'}）· 关联订单 ${primaryOrder.order_id}（${primaryOrder.item_name}，¥${Number(primaryOrder.amount_cny ?? 0).toFixed(2)}，状态：${primaryOrder.status}）`
    : en
      ? `${visitorLabel} initiated a consultation (${messages?.length ?? 0} messages).`
      : `${visitorLabel} 进线咨询（共 ${messages?.length ?? 0} 条对话记录）。`

  const lastVisitorMsg = [...(messages ?? [])]
    .reverse()
    .find((m) => m.role === 'visitor' && m.content.trim() !== '')?.content
  const defaultIssue =
    handoffPkg?.intent?.trim() ||
    insights?.insight?.summary?.trim() ||
    lastVisitorMsg?.trim().slice(0, 140) ||
    (en ? 'Customer order or after-sales request.' : '客户售后或订单咨询待处理。')

  const succeededTools = (toolTrace ?? []).filter((t) => t.status === 'succeeded')
  const toolNames = Array.from(new Set(succeededTools.map((t) => t.tool_name)))
  const defaultProgress =
    toolNames.length > 0
      ? en
        ? `Verified context and executed ${toolNames.join(', ')} (${succeededTools.length} checks).`
        : `已完成对话核查并调用工具 ${toolNames.join('、')}（共 ${succeededTools.length} 次成功执行）。`
      : assist?.citations?.length
        ? en
          ? `Reviewed policy "${assist.citations[0].title}" across ${messages?.length ?? 0} messages.`
          : `已对照政策《${assist.citations[0].title}》完成核查（共 ${messages?.length ?? 0} 条对话）。`
        : en
          ? `Reviewed conversation transcript (${messages?.length ?? 0} messages).`
          : `已人工核对会话上下文（共 ${messages?.length ?? 0} 条记录）。`

  const lastAgentMsg = [...(messages ?? [])]
    .reverse()
    .find(
      (m) =>
        (m.role === 'operator' || m.role === 'assistant') &&
        m.metadata?.visibility !== 'internal' &&
        m.content.trim() !== '',
    )?.content
  const defaultResolution =
    assist?.recommended_actions?.[0]?.trim() ||
    handoffPkg?.suggested_next_step?.trim() ||
    (lastAgentMsg ? lastAgentMsg.trim().slice(0, 140) : '') ||
    (en ? 'Resolved and communicated clearly with the customer.' : '已向访客说明并确认处理结果，予以结案。')

  return {
    background: aiSum?.background?.trim() || defaultBackground,
    customer_issue: aiSum?.customer_issue?.trim() || defaultIssue,
    progress: aiSum?.progress?.trim() || defaultProgress,
    resolution: aiSum?.resolution?.trim() || defaultResolution,
  }
}

export function inferTicketCategoryFromIntent(intent?: string): string {
  switch ((intent ?? '').trim().toLowerCase()) {
    case 'shipping':
      return 'shipping'
    case 'invoice':
      return 'invoice'
    case 'complaint':
      return 'complaint'
    case 'refund':
      return 'refund'
    default:
      return 'refund'
  }
}

export function formatSessionSummaryNote(
  summary: StructuredSessionSummary,
  locale: 'zh' | 'en',
): string {
  if (locale === 'en') {
    return [
      `Background: ${summary.background.trim()}`,
      `Customer Issue: ${summary.customer_issue.trim()}`,
      `Progress: ${summary.progress.trim()}`,
      `Resolution: ${summary.resolution.trim()}`,
    ].join('\n')
  }
  return [
    `背景：${summary.background.trim()}`,
    `核心诉求：${summary.customer_issue.trim()}`,
    `事件进展：${summary.progress.trim()}`,
    `处理结果：${summary.resolution.trim()}`,
  ].join('\n')
}

export function parseSessionSummaryNote(raw?: string): StructuredSessionSummary | null {
  const text = (raw ?? '').trim()
  if (!text) return null
  const out: StructuredSessionSummary = {
    background: '',
    customer_issue: '',
    progress: '',
    resolution: '',
  }
  for (const line of text.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (trimmed.startsWith('背景：') || trimmed.startsWith('Background:')) {
      out.background = trimmed.replace(/^(背景：|Background:)\s*/, '').trim()
    } else if (trimmed.startsWith('核心诉求：') || trimmed.startsWith('Customer Issue:')) {
      out.customer_issue = trimmed.replace(/^(核心诉求：|Customer Issue:)\s*/, '').trim()
    } else if (trimmed.startsWith('事件进展：') || trimmed.startsWith('Progress:')) {
      out.progress = trimmed.replace(/^(事件进展：|Progress:)\s*/, '').trim()
    } else if (trimmed.startsWith('处理结果：') || trimmed.startsWith('Resolution:')) {
      out.resolution = trimmed.replace(/^(处理结果：|Resolution:)\s*/, '').trim()
    }
  }
  if (!out.background && !out.customer_issue && !out.progress && !out.resolution) {
    return null
  }
  return out
}
