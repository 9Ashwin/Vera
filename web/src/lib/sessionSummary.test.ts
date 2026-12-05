import { describe, expect, it } from 'vitest'
import {
  buildSessionSummaryDraft,
  formatSessionSummaryNote,
  inferTicketCategoryFromIntent,
  parseSessionSummaryNote,
} from './sessionSummary'

describe('sessionSummary helpers', () => {
  it('builds 4-field structured summary preferring AI fields and falling back to CRM/trace', () => {
    const draft = buildSessionSummaryDraft({
      locale: 'zh',
      assist: {
        suggested_reply: '好的',
        summary: '物流延误核实',
        structured_summary: {
          background: 'VIP 买家 ORD-10087',
          customer_issue: '',
          progress: '',
          resolution: '已联系网点加急派送',
        },
        recommended_actions: ['48h 后回访'],
        citations: [{ doc_id: 'd1', title: '物流异常规范', score: 0.9, excerpt: '...' }],
        confidence: 'high',
        model_name: 'mock',
        latency_ms: 100,
      },
      messages: [
        {
          id: 'm1',
          conversation_id: 'c1',
          role: 'visitor',
          sender_id: 'v1',
          content: '快递两天没更新了请帮我查一下',
          metadata: {},
          created_at: '2026-12-05T10:00:00Z',
        },
      ],
    })
    expect(draft.background).toBe('VIP 买家 ORD-10087')
    expect(draft.customer_issue).toBe('快递两天没更新了请帮我查一下')
    expect(draft.progress).toContain('物流异常规范')
    expect(draft.resolution).toBe('已联系网点加急派送')
  })

  it('round-trips formatted 4-field summary notes in zh and en', () => {
    const orig = {
      background: 'ORD-10086 · Headphones',
      customer_issue: 'Wants 7-day return',
      progress: 'Checked eligibility tool',
      resolution: 'Approved return instruction sent',
    }
    const enFormatted = formatSessionSummaryNote(orig, 'en')
    const parsedEn = parseSessionSummaryNote(enFormatted)
    expect(parsedEn).toEqual(orig)

    const zhFormatted = formatSessionSummaryNote(orig, 'zh')
    const parsedZh = parseSessionSummaryNote(zhFormatted)
    expect(parsedZh).toEqual(orig)
    expect(parseSessionSummaryNote('operator_resolved')).toBeNull()
    expect(inferTicketCategoryFromIntent('shipping')).toBe('shipping')
  })
})
