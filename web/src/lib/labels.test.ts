import { describe, expect, it } from 'vitest'
import {
  formatABDirectionLabel,
  formatAuditActionLabel,
  formatExecutionStatus,
  formatFailureBucketLabel,
  formatProbeModeLabel,
  formatStopReasonLabel,
  formatToolLabel,
  formatToolList,
} from './labels'

describe('localized UI label formatters', () => {
  it('translates backend tool identifiers cleanly in Chinese and English', () => {
    expect(formatToolLabel('create_refund', 'zh')).toBe('退款办理')
    expect(formatToolLabel('create_refund', 'en')).toBe('Refund Request')
    expect(formatToolLabel('query_invoice', 'zh')).toBe('发票状态查询')
    expect(formatToolLabel('red_flush_invoice', 'en')).toBe('Red-Flush Reissue')
    expect(formatToolLabel('escalate_to_human', 'zh')).toBe('转接人工专员')
    expect(formatAuditActionLabel('crm.pii_revealed', 'zh')).toBe('坐席审计查看敏感信息')
    expect(formatToolList(['query_order', 'create_return'], 'zh')).toBe('订单核验、退货办理')
  })

  it('translates execution statuses, failure buckets, probe modes, and stop reasons without leaking raw enums', () => {
    expect(formatExecutionStatus('awaiting_approval', 'zh')).toBe('待确认 / 审批')
    expect(formatExecutionStatus('handed_off', 'en')).toBe('Handed Off')
    expect(formatFailureBucketLabel('skill_sop_flaw', 'zh')).toBe('服务流程瑕疵')
    expect(formatProbeModeLabel('closed_loop', 'zh')).toBe('3-5轮闭环')
    expect(formatStopReasonLabel('user_done', 'zh')).toBe('目标达成提前结束')
    expect(formatABDirectionLabel('positive', 'en')).toBe('Significant Lift')
  })

  it('gracefully formats unknown slugs via title-casing fallback', () => {
    expect(formatToolLabel('custom_erp_lookup', 'en')).toBe('Custom Erp Lookup')
    expect(formatExecutionStatus('', 'zh')).toBe('')
  })
})
