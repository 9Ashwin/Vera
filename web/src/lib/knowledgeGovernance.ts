export type KnowledgeDocKind = 'rule' | 'document' | 'faq'

export interface KnowledgeGovernanceMeta {
  doc_kind?: KnowledgeDocKind
  entity_aliases?: string[]
  applicable_scope?: string
  linked_tools?: string[]
  owner_name?: string
  version_no?: number
}

export interface KnowledgeHitGovernance {
  doc_kind?: KnowledgeDocKind
  applicable_scope?: string
  linked_tools?: string[]
  version_no?: number
}

export interface KnowledgeMiningAudit {
  review_note?: string
  reviewed_by?: string
}

export interface UpsertKnowledgeOptions {
  doc_kind?: KnowledgeDocKind
  similar_questions?: string[]
  expires_at?: string
  entity_aliases?: string[]
  applicable_scope?: string
  linked_tools?: string[]
  owner_name?: string
}

export interface AdoptMiningPayload {
  title: string
  category: string
  content: string
  doc_kind?: KnowledgeDocKind
  review_note?: string
  entity_aliases?: string[]
  applicable_scope?: string
  linked_tools?: string[]
}

export const BUILTIN_LINKABLE_TOOLS = [
  'query_order',
  'query_shipping',
  'query_invoice',
  'query_product_catalog',
  'list_buyer_orders',
  'create_refund',
  'create_return',
  'request_invoice',
  'red_flush_invoice',
  'escalate_to_human',
] as const

export function normalizeDocKind(kind?: string): KnowledgeDocKind {
  if (kind === 'rule' || kind === 'faq') return kind
  return 'document'
}

export function parseTagList(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const part of raw.split(/[,，\n]/)) {
    const trimmed = part.trim()
    if (!trimmed) continue
    const key = trimmed.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
}

export function formatTagList(items?: string[]): string {
  return (items ?? []).filter(Boolean).join(', ')
}
