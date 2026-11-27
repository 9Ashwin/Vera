import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { CheckCircle2, ChevronRight, FileText, Sparkles, Wrench } from 'lucide-react'
import type { Citation, ToolStep } from '@/lib/types'
import { cn } from '@/components/ui'

const TOOL_DISPLAY: Record<string, string> = {
  query_order: '查询订单详情',
  query_shipping: '查询物流轨迹',
  create_refund: '发起退款申请',
  create_return: '发起退货申请',
  escalate_to_human: '转接人工坐席',
  load_skill: '加载标准作业规程 (SOP)',
}

export function MarkdownBody({ content, inverted = false }: { content: string; inverted?: boolean }) {
  return (
    <div
      className={cn(
        'text-sm leading-relaxed [&>*:first-child]:mt-0 [&>*:last-child]:mb-0',
        '[&_p]:my-1.5 [&_ul]:my-1.5 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-1.5 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5',
        '[&_h1]:mt-3 [&_h1]:mb-1.5 [&_h1]:text-base [&_h1]:font-semibold',
        '[&_h2]:mt-2.5 [&_h2]:mb-1 [&_h2]:text-sm [&_h2]:font-semibold',
        '[&_h3]:mt-2 [&_h3]:mb-1 [&_h3]:text-sm [&_h3]:font-medium',
        '[&_strong]:font-semibold',
        '[&_table]:my-2 [&_table]:w-full [&_table]:border-collapse [&_table]:text-xs',
        '[&_th]:border [&_th]:border-slate-200 [&_th]:bg-slate-50 [&_th]:px-2 [&_th]:py-1 [&_th]:text-left',
        '[&_td]:border [&_td]:border-slate-200 [&_td]:px-2 [&_td]:py-1',
        inverted
          ? '[&_code]:rounded [&_code]:bg-white/15 [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs'
          : '[&_code]:rounded [&_code]:bg-slate-100 [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs [&_code]:text-teal-800',
        '[&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-slate-900 [&_pre]:p-3 [&_pre]:text-slate-100 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_pre_code]:text-slate-100',
      )}
    >
      <Markdown remarkPlugins={[remarkGfm]}>{content}</Markdown>
    </div>
  )
}

export function ExecutionTraceBlock({
  reasoning,
  toolSteps,
  defaultOpen = false,
}: {
  reasoning?: string
  toolSteps?: ToolStep[]
  defaultOpen?: boolean
}) {
  const hasReasoning = Boolean(reasoning && reasoning.trim().length > 0)
  const hasTools = Boolean(toolSteps && toolSteps.length > 0)
  if (!hasReasoning && !hasTools) return null

  return (
    <details
      open={defaultOpen}
      className="group mb-2.5 rounded-xl border border-slate-200/80 bg-slate-50/80 px-3 py-2 text-xs text-slate-600"
    >
      <summary className="flex cursor-pointer list-none items-center gap-1.5 font-medium text-slate-700 select-none">
        <ChevronRight className="h-3.5 w-3.5 text-slate-400 transition-transform group-open:rotate-90" />
        <Sparkles className="h-3.5 w-3.5 text-teal-700" />
        <span>
          {hasTools ? `执行轨迹（${toolSteps!.length} 步工具调用）` : '思考过程'}
        </span>
      </summary>
      <div className="mt-2 space-y-2 border-t border-slate-200/70 pt-2">
        {hasTools && (
          <div className="space-y-1">
            {toolSteps!.map((step, idx) => (
              <div
                key={`${step.call_id}-${idx}`}
                className="flex items-center justify-between rounded-lg bg-white px-2.5 py-1.5 text-[11px] ring-1 ring-slate-200/70"
              >
                <span className="flex items-center gap-1.5 font-medium text-slate-700">
                  {step.status === 'running' ? (
                    <Wrench className="h-3 w-3 animate-spin text-teal-700" />
                  ) : (
                    <CheckCircle2 className="h-3 w-3 text-emerald-600" />
                  )}
                  {TOOL_DISPLAY[step.name] ?? step.name}
                  <span className="font-mono text-[10px] text-slate-400">{step.name}</span>
                </span>
                {typeof step.duration_ms === 'number' && (
                  <span className="font-mono text-[10px] text-slate-400 tabular-nums">
                    {step.duration_ms}ms
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
        {hasReasoning && (
          <p className="whitespace-pre-wrap text-[11px] leading-relaxed text-slate-500">
            {reasoning}
          </p>
        )}
      </div>
    </details>
  )
}

export function CitationPills({
  citations,
  onSelect,
}: {
  citations?: Citation[]
  onSelect: (c: Citation) => void
}) {
  if (!citations || citations.length === 0) return null
  return (
    <div className="mt-2 flex flex-wrap items-center gap-1.5 border-t border-slate-100 pt-2">
      <span className="text-[11px] text-slate-400">政策依据：</span>
      {citations.map((c, idx) => (
        <button
          key={`${c.chunk_id}-${idx}`}
          type="button"
          onClick={() => onSelect(c)}
          className="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-700 transition-colors hover:border-teal-600 hover:bg-teal-50 hover:text-teal-800"
        >
          <FileText className="h-3 w-3 text-teal-700" />
          <span>{c.title}</span>
          <span className="font-mono text-[10px] text-slate-400 tabular-nums">
            [{idx + 1}]
          </span>
        </button>
      ))}
    </div>
  )
}
