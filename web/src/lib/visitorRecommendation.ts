import type { ChatMessage, PurchaseSpecSummary } from '@/lib/types'

// Returns the active Purchase SPEC from the latest assistant message. A missing
// spec on the latest assistant reply means the visitor cleared all constraints.
export function extractLatestPurchaseSpec(messages: ChatMessage[]): PurchaseSpecSummary | null {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const msg = messages[i]
    if (!msg || msg.role !== 'assistant') continue
    const meta = msg.metadata ?? {}
    const rec = meta.recommendation
    const spec = rec?.purchase_spec ?? meta.purchase_spec
    if (spec && Object.keys(spec).length > 0) return spec
    return null
  }
  return null
}
