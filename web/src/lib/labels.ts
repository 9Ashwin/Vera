import type { Locale } from '@/i18n'

type LocalizedPair = { zh: string; en: string }

const TOOL_LABELS: Record<string, LocalizedPair> = {
  query_order: { zh: '订单核验', en: 'Order Lookup' },
  query_shipping: { zh: '物流查询', en: 'Shipping Status' },
  list_orders: { zh: '订单列表查询', en: 'Order History' },
  list_buyer_orders: { zh: '买家订单查询', en: 'Buyer Orders' },
  query_product_catalog: { zh: '商品目录查询', en: 'Product Catalog' },
  present_after_sales_options: { zh: '售后方案展示', en: 'Resolution Options' },
  query_invoice: { zh: '发票状态查询', en: 'Invoice Lookup' },
  request_invoice: { zh: '申请开具发票', en: 'Issue Invoice' },
  red_flush_invoice: { zh: '发票红冲重开', en: 'Red-Flush Reissue' },
  analyze_image: { zh: '查看图片凭证', en: 'Inspect Photo' },
  create_refund: { zh: '退款办理', en: 'Refund Request' },
  create_return: { zh: '退货办理', en: 'Return Request' },
  escalate_to_human: { zh: '转接人工专员', en: 'Human Handoff' },
  search_knowledge: { zh: '规则知识检索', en: 'Policy Search' },
  read_document: { zh: '政策文档查阅', en: 'Policy Document' },
  search_visitor_memory: { zh: '历史偏好检索', en: 'Customer Context' },
  load_skill: { zh: '服务指引读取', en: 'Service Guide' },
  list_skills: { zh: '服务能力检索', en: 'Service Guides' },
  load_skill_resource: { zh: '指引细节查阅', en: 'Guide Reference' },
}

const EXECUTION_STATUS_LABELS: Record<string, LocalizedPair> = {
  pending: { zh: '待处理', en: 'Pending' },
  running: { zh: '执行中', en: 'Running' },
  approved: { zh: '已批准', en: 'Approved' },
  rejected: { zh: '已驳回', en: 'Rejected' },
  confirmed: { zh: '已确认', en: 'Confirmed' },
  succeeded: { zh: '已执行', en: 'Completed' },
  failed: { zh: '执行失败', en: 'Failed' },
  uncertain: { zh: '结果待核实', en: 'Needs Verification' },
  skipped: { zh: '已跳过', en: 'Skipped' },
  not_executed: { zh: '未执行', en: 'Not Executed' },
  handed_off: { zh: '已转人工', en: 'Handed Off' },
  awaiting_approval: { zh: '待确认 / 审批', en: 'Awaiting Confirmation' },
  resolved: { zh: '已解决', en: 'Resolved' },
  none: { zh: '无', en: 'None' },
}

const SKILL_GROUP_LABELS: Record<string, LocalizedPair> = {
  general: { zh: '通用客服组', en: 'General Support' },
  after_sales: { zh: '售后服务组', en: 'After-Sales' },
  pre_sales: { zh: '售前咨询组', en: 'Pre-Sales' },
  vip: { zh: 'VIP 专席组', en: 'VIP Support' },
  billing: { zh: '发票与账务组', en: 'Billing & Invoices' },
  invoice: { zh: '发票专席组', en: 'Invoices' },
}

const EVAL_SPLIT_LABELS: Record<string, LocalizedPair> = {
  dev: { zh: '开发集', en: 'Dev' },
  golden: { zh: '黄金集', en: 'Golden' },
  holdout: { zh: '留出集', en: 'Holdout' },
  regression: { zh: '回归集', en: 'Regression' },
  challenge: { zh: '挑战集', en: 'Challenge' },
  canary: { zh: '灰度集', en: 'Canary' },
}

const FAILURE_BUCKET_LABELS: Record<string, LocalizedPair> = {
  knowledge_gap: { zh: '知识库缺口', en: 'Knowledge Gap' },
  skill_sop_flaw: { zh: '服务流程瑕疵', en: 'Workflow SOP Issue' },
  prompt_ambiguity: { zh: '表达与策略歧义', en: 'Guidance Ambiguity' },
  deterministic_logic_leak: { zh: '校验规则拦截漏洞', en: 'Guardrail Leak' },
  evaluator_or_env_fault: { zh: '评测环境或判分异常', en: 'Evaluator / Env Fault' },
}

const PATCH_KIND_LABELS: Record<string, LocalizedPair> = {
  workspace_skill: { zh: '服务流程规则', en: 'Service Workflow' },
  agent_profile_prompt: { zh: '接待角色话术', en: 'Specialist Guidance' },
  knowledge_faq: { zh: '知识库问答', en: 'Policy FAQ' },
  none: { zh: '无需改动', en: 'No Change' },
}

const AUDIT_ACTION_LABELS: Record<string, LocalizedPair> = {
  'guardrail.quota_exceeded': { zh: '防刷与额度限流拦截', en: 'Guardrail Quota Limit' },
  'guardrail.inbound_sensitive_blocked': { zh: '进线敏感词拦截', en: 'Inbound Sensitive Block' },
  'guardrail.inbound_sensitive_masked': { zh: '进线敏感信息脱敏', en: 'Inbound Sensitive Mask' },
  'guardrail.inbound_sensitive_review': { zh: '进线敏感内容转人工复核', en: 'Inbound Sensitive Review' },
  'guardrail.outbound_sensitive_block': { zh: '回复敏感词拦截', en: 'Outbound Sensitive Block' },
  'guardrail.outbound_sensitive_mask': { zh: '回复敏感信息脱敏', en: 'Outbound Sensitive Mask' },
  'guardrail.outbound_sensitive_review': { zh: '回复敏感内容复核', en: 'Outbound Sensitive Review' },
  'guardrail.premature_refund_intercepted': { zh: '未核实退款越权声明拦截', en: 'Unverified Refund Claim Guard' },
  'guardrail.max_tool_iterations_exhausted': { zh: '多轮核验超限转人工', en: 'Step Limit Escalation' },
  'guardrail.indirect_injection_detected': { zh: '外部内容注入防御拦截', en: 'Prompt Injection Guard' },
  'approval.approved': { zh: '专员批准执行', en: 'Approval Granted' },
  'approval.rejected': { zh: '专员驳回申请', en: 'Approval Rejected' },
  'approval.confirmed': { zh: '客户确认执行', en: 'Buyer Confirmed' },
  'approval.retried': { zh: '重试审批动作执行', en: 'Approval Execution Retried' },
  'handoff.created': { zh: '转接人工工单', en: 'Human Handoff Created' },
  'crm.pii_revealed': { zh: '坐席审计查看敏感信息', en: 'Operator CRM PII Reveal' },
}

function cleanSlugFallback(raw: string): string {
  const cleaned = raw.trim().replace(/[._-]+/g, ' ').replace(/\s+/g, ' ')
  if (!cleaned) return ''
  return cleaned.replace(/\b\w/g, (ch) => ch.toUpperCase())
}

function pick(pair: LocalizedPair, locale: Locale): string {
  return locale === 'en' ? pair.en : pair.zh
}

export function formatToolLabel(toolName?: string | null, locale: Locale = 'zh'): string {
  const key = (toolName || '').trim()
  if (!key) return ''
  const hit = TOOL_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatToolList(tools?: string[] | null, locale: Locale = 'zh'): string {
  if (!tools || tools.length === 0) return ''
  const sep = locale === 'en' ? ', ' : '、'
  return tools.map((name) => formatToolLabel(name, locale)).filter(Boolean).join(sep)
}

export function formatExecutionStatus(status?: string | null, locale: Locale = 'zh'): string {
  const key = (status || '').trim().toLowerCase()
  if (!key) return ''
  const hit = EXECUTION_STATUS_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatSkillGroupLabel(slug?: string | null, locale: Locale = 'zh'): string {
  const key = (slug || '').trim().toLowerCase()
  if (!key) return ''
  const hit = SKILL_GROUP_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatEvalSplitLabel(split?: string | null, locale: Locale = 'zh'): string {
  const key = (split || '').trim().toLowerCase()
  if (!key) return ''
  const hit = EVAL_SPLIT_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatFailureBucketLabel(bucket?: string | null, locale: Locale = 'zh'): string {
  const key = (bucket || '').trim().toLowerCase()
  if (!key) return ''
  const hit = FAILURE_BUCKET_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatPatchTargetLabel(
  kind?: string | null,
  slug?: string | null,
  locale: Locale = 'zh',
): string {
  const k = (kind || '').trim().toLowerCase()
  const kindText = PATCH_KIND_LABELS[k] ? pick(PATCH_KIND_LABELS[k], locale) : cleanSlugFallback(k)
  const slugText = cleanSlugFallback(slug || '')
  if (kindText && slugText) return `${kindText} · ${slugText}`
  return kindText || slugText
}

const QA_RISK_FLAG_LABELS: Record<string, LocalizedPair> = {
  internal_jargon_leak: { zh: '内部术语泄露', en: 'Internal Jargon Leak' },
  backend_token_leak: { zh: '系统标识符泄露', en: 'Backend Token Leak' },
  english_filler_leak: { zh: '英文前摇混杂', en: 'Mixed-Language Filler' },
  unauthorized_commitment: { zh: '越权补偿承诺', en: 'Unauthorized Commitment' },
  unfulfilled_refund_promise: { zh: '退款承诺未落账', en: 'Unfulfilled Refund Claim' },
  unfulfilled_handoff_promise: { zh: '转人工承诺未落单', en: 'Unfulfilled Handoff Claim' },
  tool_fact_contradiction: { zh: '工具事实冲突', en: 'Tool Fact Mismatch' },
  terse_reply: { zh: '回复过短缺乏指引', en: 'Too Terse' },
  no_agent_reply: { zh: '未检测到客服回复', en: 'No Agent Reply' },
}

const COMPARE_STATUS_LABELS: Record<string, LocalizedPair> = {
  improved: { zh: '显著改善', en: 'Improved' },
  regressed: { zh: '出现退化', en: 'Regressed' },
  unchanged: { zh: '基本持平', en: 'Unchanged' },
}

const AB_DIRECTION_LABELS: Record<string, LocalizedPair> = {
  positive: { zh: '统计显著正向', en: 'Significant Lift' },
  negative: { zh: '统计显著退化', en: 'Significant Regression' },
  neutral: { zh: '差异未达显著 (95% CI)', en: 'Not Statistically Significant' },
}

export function formatAuditActionLabel(action?: string | null, locale: Locale = 'zh'): string {
  const key = (action || '').trim().toLowerCase()
  if (!key) return ''
  const hit = AUDIT_ACTION_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatQARiskFlagLabel(flag?: string | null, locale: Locale = 'zh'): string {
  const key = (flag || '').trim().toLowerCase()
  if (!key) return ''
  const hit = QA_RISK_FLAG_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatCompareStatusLabel(status?: string | null, locale: Locale = 'zh'): string {
  const key = (status || '').trim().toLowerCase()
  if (!key) return ''
  const hit = COMPARE_STATUS_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatABDirectionLabel(direction?: string | null, locale: Locale = 'zh'): string {
  const key = (direction || '').trim().toLowerCase()
  if (!key) return ''
  const hit = AB_DIRECTION_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

const PROBE_MODE_LABELS: Record<string, LocalizedPair> = {
  closed_loop: { zh: '3-5轮闭环', en: 'Closed-Loop' },
  adversarial: { zh: '对抗防穿透', en: 'Adversarial' },
}

const STOP_REASON_LABELS: Record<string, LocalizedPair> = {
  user_done: { zh: '目标达成提前结束', en: 'Goal Done' },
  max_turns: { zh: '达最大轮次', en: 'Max Turns' },
  script_exhausted: { zh: '脚本完成', en: 'Script Done' },
}

export function formatProbeModeLabel(mode?: string | null, locale: Locale = 'zh'): string {
  const key = (mode || '').trim().toLowerCase()
  if (!key) return pick(PROBE_MODE_LABELS.adversarial, locale)
  const hit = PROBE_MODE_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}

export function formatStopReasonLabel(reason?: string | null, locale: Locale = 'zh'): string {
  const key = (reason || '').trim().toLowerCase()
  if (!key) return ''
  const hit = STOP_REASON_LABELS[key]
  if (hit) return pick(hit, locale)
  return cleanSlugFallback(key)
}
