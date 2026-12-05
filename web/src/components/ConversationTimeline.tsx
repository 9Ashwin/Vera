import { useState } from 'react'
import {
  ArrowDown,
  BookOpen,
  Check,
  CheckCircle2,
  ChevronRight,
  Copy,
  Loader2,
  Package,
  Search,
  Sparkles,
  Truck,
  UserCheck,
  Wrench,
} from 'lucide-react'
import { cn, formatTime } from '@vera/ui'
import { useI18n, type Locale } from '@/i18n'
import { formatToolLabel } from '@/lib/labels'

export interface ToolStepMeta {
  call_id?: string
  name?: string
  tool?: string
  target?: string
  summary?: string
  internal?: boolean
  status?: string
  duration_ms?: number
}

export interface CitationMeta {
  title?: string
  doc_id?: string
  chunk_id?: string
  excerpt?: string
  score?: number
}

export function formatDayDividerLabel(iso: string, locale: Locale = 'zh'): string {
  const d = new Date(iso)
  const now = new Date()
  const sameDay = (a: Date, b: Date) =>
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  if (sameDay(d, now)) return locale === 'en' ? 'Today' : '今天'
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  if (sameDay(d, yesterday)) return locale === 'en' ? 'Yesterday' : '昨天'
  return locale === 'en'
    ? d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' })
    : `${d.getMonth() + 1}月${d.getDate()}日`
}

export function isDifferentDay(prevIso?: string, currIso?: string): boolean {
  if (!currIso) return false
  if (!prevIso) return true
  const a = new Date(prevIso)
  const b = new Date(currIso)
  return (
    a.getFullYear() !== b.getFullYear() ||
    a.getMonth() !== b.getMonth() ||
    a.getDate() !== b.getDate()
  )
}

export function TimelineDayDivider({ label }: { label: string }) {
  return (
    <div className="flex items-center gap-3 py-1.5 text-[11px] text-[var(--muted-foreground)] select-none">
      <span aria-hidden="true" className="h-px flex-1 bg-[var(--border)]" />
      <span className="font-medium">{label}</span>
      <span aria-hidden="true" className="h-px flex-1 bg-[var(--border)]" />
    </div>
  )
}

interface ToolCopy {
  zh: string
  en: string
  zhActive: string
  enActive: string
}

const TOOL_COPY: Record<string, ToolCopy> = {
  query_order: {
    zh: '核验订单详情',
    en: 'Verified order details',
    zhActive: '正在查询订单详情',
    enActive: 'Checking order details',
  },
  query_shipping: {
    zh: '查询物流轨迹',
    en: 'Checked shipment tracking',
    zhActive: '正在查询物流轨迹',
    enActive: 'Tracking shipment',
  },
  list_orders: {
    zh: '查询历史订单',
    en: 'Listed order history',
    zhActive: '正在获取历史订单',
    enActive: 'Loading order history',
  },
  create_refund: {
    zh: '发起退款申请',
    en: 'Submitted refund request',
    zhActive: '正在提交退款申请',
    enActive: 'Submitting refund request',
  },
  create_return: {
    zh: '发起退货申请',
    en: 'Submitted return request',
    zhActive: '正在提交退货申请',
    enActive: 'Submitting return request',
  },
  query_invoice: {
    zh: '查询发票与抬头',
    en: 'Checked invoice status',
    zhActive: '正在查询电子发票信息',
    enActive: 'Checking invoice status',
  },
  request_invoice: {
    zh: '申请开具电子发票',
    en: 'Requested electronic invoice',
    zhActive: '正在生成电子发票申请',
    enActive: 'Preparing invoice request',
  },
  red_flush_invoice: {
    zh: '申请发票红冲重开',
    en: 'Submitted invoice red-flush',
    zhActive: '正在办理发票红冲重开',
    enActive: 'Preparing invoice red-flush',
  },
  escalate_to_human: {
    zh: '转接人工专员',
    en: 'Escalated to specialist',
    zhActive: '正在为您转接人工专员',
    enActive: 'Connecting to specialist',
  },
  load_skill: {
    zh: '参考售后处理规程',
    en: 'Consulted support SOP',
    zhActive: '正在核对售后规程',
    enActive: 'Consulting support SOP',
  },
  list_skills: {
    zh: '浏览可用处理规程',
    en: 'Browsed support SOPs',
    zhActive: '正在浏览可用处理规程',
    enActive: 'Browsing support SOPs',
  },
  load_skill_resource: {
    zh: '查阅规程参考资料',
    en: 'Read SOP reference',
    zhActive: '正在查阅规程参考资料',
    enActive: 'Reading SOP reference',
  },
  search_knowledge: {
    zh: '检索官方售后政策',
    en: 'Searched support policies',
    zhActive: '正在检索官方售后政策',
    enActive: 'Searching support policies',
  },
}

export function getToolStepLabel(
  step: ToolStepMeta,
  locale: Locale,
  active = false,
): string {
  const key = (step.name || step.tool || '').trim()
  const entry = TOOL_COPY[key]
  if (entry) {
    const base =
      locale === 'en'
        ? active
          ? entry.enActive
          : entry.en
        : active
          ? entry.zhActive
          : entry.zh
    if (active && step.target) return `${base} ${step.target}…`
    return base
  }
  if (key) return formatToolLabel(key, locale)
  return locale === 'en' ? 'Checked store record' : '核验业务信息'
}

const INTERNAL_SKILL_TOOLS = new Set(['load_skill', 'list_skills', 'load_skill_resource'])

export function normalizeToolSteps(
  raw?: ToolStepMeta[],
  hideInternal = false,
): ToolStepMeta[] {
  if (!Array.isArray(raw) || raw.length === 0) return []
  const seen = new Set<string>()
  const out: ToolStepMeta[] = []
  for (const s of raw) {
    if (!s) continue
    const key = (s.name || s.tool || '').trim()
    if (hideInternal && (s.internal || INTERNAL_SKILL_TOOLS.has(key))) continue
    const sig = `${key}|${s.target ?? ''}|${s.summary ?? ''}`
    if (seen.has(sig)) continue
    seen.add(sig)
    out.push(s)
  }
  return out
}

export function buildWorkSummaryTitle(
  steps: ToolStepMeta[],
  locale: Locale,
): string {
  if (steps.length === 0) {
    return locale === 'en' ? 'Reviewed policy & drafted reply' : '已查阅政策并整理答复'
  }
  const names = new Set(steps.map((s) => (s.name || s.tool || '').trim()))
  const target = steps.find((s) => s.target)?.target
  if (names.has('query_order') && names.has('query_shipping')) {
    return locale === 'en'
      ? `Verified order${target ? ` ${target}` : ''} & shipment`
      : `已核验订单${target ? ` ${target}` : ''}与物流进度`
  }
  if (names.has('create_refund')) {
    return locale === 'en'
      ? `Checked order & prepared refund${target ? ` (${target})` : ''}`
      : `已核验订单并生成退款申请${target ? `（${target}）` : ''}`
  }
  if (names.has('create_return')) {
    return locale === 'en'
      ? `Checked order & prepared return${target ? ` (${target})` : ''}`
      : `已核验订单并生成退货申请${target ? `（${target}）` : ''}`
  }
  if (names.has('request_invoice') || names.has('red_flush_invoice')) {
    return locale === 'en'
      ? `Checked billing profile & prepared invoice${target ? ` (${target})` : ''}`
      : `已核验抬头并生成发票办理单${target ? `（${target}）` : ''}`
  }
  if (names.has('escalate_to_human')) {
    return locale === 'en' ? 'Synced context & escalated to agent' : '已同步核验上下文并转接人工'
  }
  if (steps.length === 1) {
    const only = steps[0]
    const label = getToolStepLabel(only, locale)
    return only.target ? `${label} ${only.target}` : label
  }
  return locale === 'en'
    ? `Completed ${steps.length} verification steps`
    : `已完成 ${steps.length} 步核验`
}

function stepIcon(name: string) {
  if (name === 'query_order' || name === 'list_orders' || name === 'list_buyer_orders') return Package
  if (name === 'query_shipping') return Truck
  if (name === 'query_invoice' || name === 'request_invoice' || name === 'red_flush_invoice') return Search
  if (name === 'escalate_to_human') return UserCheck
  if (name.includes('search') || name.includes('query')) return Search
  return Wrench
}

/** Borderless WorkLogRow disclosure for assistant verification steps. */
export function WorkLogRow({
  toolSteps,
  reasoning,
  latencyMs,
  defaultOpen = false,
  hideInternal = false,
}: {
  toolSteps?: ToolStepMeta[]
  reasoning?: string
  latencyMs?: number
  defaultOpen?: boolean
  hideInternal?: boolean
}) {
  const { locale } = useI18n()
  const [open, setOpen] = useState(defaultOpen)
  const steps = normalizeToolSteps(toolSteps, hideInternal)
  const hasReasoning = Boolean(reasoning && reasoning.trim())
  if (steps.length === 0 && !hasReasoning) return null

  const running = steps.find((s) => s.status === 'running')
  const summaryLabel = running
    ? getToolStepLabel(running, locale, true)
    : buildWorkSummaryTitle(steps, locale)

  return (
    <div className="mb-1.5">
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        className="group inline-flex max-w-full cursor-pointer items-center gap-1.5 rounded-md py-0.5 text-[12.5px] text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--ring)]/40"
      >
        {running ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-[var(--primary)]" />
        ) : (
          <Sparkles className="h-3.5 w-3.5 shrink-0 opacity-75 transition-opacity group-hover:opacity-100" />
        )}
        <span className={cn('truncate', running && 'live-tool-shine')}>{summaryLabel}</span>
        {typeof latencyMs === 'number' && latencyMs > 0 && (
          <span className="shrink-0 text-[11px] opacity-70 tabular-nums">
            · {(latencyMs / 1000).toFixed(1)}s
          </span>
        )}
        <ChevronRight
          className={cn(
            'h-3 w-3 shrink-0 opacity-60 transition-transform duration-150',
            open && 'rotate-90',
          )}
        />
      </button>

      {open && (
        <div className="mt-1.5 ml-1.5 space-y-1.5 border-l border-[var(--border)] pl-3.5 text-[12px]">
          {steps.map((s, idx) => {
            const key = (s.name || s.tool || '').trim()
            const isRunning = s.status === 'running'
            const label = getToolStepLabel(s, locale, isRunning)
            const Icon = stepIcon(key)
            const detail = s.summary || s.target
            return (
              <div key={s.call_id || idx} className="flex items-start justify-between gap-3 py-0.5">
                <div className="flex min-w-0 items-start gap-2">
                  {isRunning ? (
                    <Loader2 className="mt-0.5 h-3.5 w-3.5 shrink-0 animate-spin text-[var(--primary)]" />
                  ) : (
                    <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--success)]" />
                  )}
                  <div className="min-w-0">
                    <div
                      className={cn(
                        'flex items-center gap-1.5 font-medium text-[var(--foreground)]',
                        isRunning && 'live-tool-shine',
                      )}
                    >
                      <Icon className="h-3 w-3 shrink-0 text-[var(--muted-foreground)]" />
                      <span>{label}</span>
                    </div>
                    {detail && (
                      <div className="mt-0.5 truncate text-[11px] text-[var(--muted-foreground)]">
                        {detail}
                      </div>
                    )}
                  </div>
                </div>
                {typeof s.duration_ms === 'number' && s.duration_ms > 0 && (
                  <span className="shrink-0 font-mono text-[10px] text-[var(--muted-foreground)] tabular-nums">
                    {s.duration_ms} ms
                  </span>
                )}
              </div>
            )
          })}
          {hasReasoning && (
            <p className="whitespace-pre-wrap pt-0.5 text-[11.5px] leading-relaxed text-[var(--muted-foreground)]">
              {reasoning!.trim()}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

export function MessageCopyButton({
  text,
  className,
}: {
  text: string
  className?: string
}) {
  const { locale } = useI18n()
  const [copied, setCopied] = useState(false)

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      // ignore clipboard errors
    }
  }

  const label = copied
    ? locale === 'en'
      ? 'Copied'
      : '已复制'
    : locale === 'en'
      ? 'Copy'
      : '复制内容'

  return (
    <button
      type="button"
      onClick={() => void handleCopy()}
      title={label}
      aria-label={label}
      className={cn(
        'inline-flex h-6 cursor-pointer items-center gap-1 rounded-md px-1.5 text-[11px] text-[var(--muted-foreground)] transition-colors hover:bg-[var(--accent)] hover:text-[var(--foreground)] active:scale-[0.96]',
        className,
      )}
    >
      {copied ? (
        <>
          <Check className="h-3 w-3 text-[var(--success)]" />
          <span className="text-[var(--success-foreground)]">{label}</span>
        </>
      ) : (
        <Copy className="h-3 w-3" />
      )}
    </button>
  )
}

export function MessageMetaBar({
  text,
  createdAt,
  latencyMs,
  citations,
  align = 'left',
  onSelectCitation,
}: {
  text: string
  createdAt?: string
  latencyMs?: number
  citations?: CitationMeta[]
  align?: 'left' | 'right'
  onSelectCitation?: (citation: CitationMeta) => void
}) {
  const { locale } = useI18n()
  const cites = Array.isArray(citations) ? citations.filter((c) => c?.title) : []
  return (
    <div
      className={cn(
        'mt-1.5 flex flex-wrap items-center gap-2',
        align === 'right' ? 'justify-end' : 'justify-between',
      )}
    >
      {cites.length > 0 && align === 'left' && (
        <div className="flex flex-wrap items-center gap-1.5">
          {cites.map((c, idx) => (
            <button
              key={c.chunk_id || c.doc_id || idx}
              type="button"
              onClick={() => onSelectCitation?.(c)}
              title={locale === 'en' ? 'Click to view cited policy excerpt' : '点击查看引用政策原文'}
              className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--card)] px-2 py-0.5 text-[11px] font-medium text-[var(--muted-foreground)] transition-colors hover:border-[var(--input)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
            >
              <BookOpen className="h-2.5 w-2.5 opacity-70" />
              <span>{c.title}</span>
              {typeof c.score === 'number' && (
                <span className="font-mono text-[9px] opacity-60 tabular-nums">
                  {c.score.toFixed(2)}
                </span>
              )}
            </button>
          ))}
        </div>
      )}
      <div className="flex items-center gap-1.5 opacity-0 transition-opacity duration-150 group-hover/msg:opacity-100 focus-within:opacity-100">
        {createdAt && (
          <span className="text-[10.5px] text-[var(--muted-foreground)] tabular-nums">
            {formatTime(createdAt)}
          </span>
        )}
        {typeof latencyMs === 'number' && latencyMs > 0 && (
          <span className="text-[10.5px] text-[var(--muted-foreground)] opacity-70 tabular-nums">
            · {(latencyMs / 1000).toFixed(1)}s
          </span>
        )}
        <MessageCopyButton text={text} />
      </div>
    </div>
  )
}

export function ScrollToBottomButton({
  visible,
  onClick,
}: {
  visible: boolean
  onClick: () => void
}) {
  const { locale } = useI18n()
  if (!visible) return null
  return (
    <div className="pointer-events-none sticky bottom-3 z-20 flex justify-center">
      <button
        type="button"
        onClick={onClick}
        className="vera-glass-popover pointer-events-auto inline-flex cursor-pointer items-center gap-1.5 rounded-full px-3 py-1.5 text-[11px] font-medium text-[var(--muted-foreground)] transition-colors hover:text-[var(--foreground)] active:scale-[0.97]"
      >
        <ArrowDown className="h-3 w-3" />
        {locale === 'en' ? 'Back to latest' : '回到底部'}
      </button>
    </div>
  )
}
