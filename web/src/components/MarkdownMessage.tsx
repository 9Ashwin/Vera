import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { CheckCircle2, ChevronRight, FileText, Loader2, Sparkles } from 'lucide-react'
import type { Citation, ToolStep } from '@/lib/types'
import { cn } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import {
  buildWorkSummaryTitle,
  getToolStepLabel,
  normalizeToolSteps,
} from './ConversationTimeline'

export function MarkdownBody({ content, inverted = false }: { content: string; inverted?: boolean }) {
  return (
    <div
      className={cn(
        'text-[14px] leading-[1.7] [&>*:first-child]:mt-0 [&>*:last-child]:mb-0',
        '[&_p]:my-2 [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5',
        '[&_h1]:mt-3.5 [&_h1]:mb-1.5 [&_h1]:text-[15px] [&_h1]:font-semibold',
        '[&_h2]:mt-3 [&_h2]:mb-1 [&_h2]:text-sm [&_h2]:font-semibold',
        '[&_h3]:mt-2.5 [&_h3]:mb-1 [&_h3]:text-sm [&_h3]:font-medium',
        '[&_strong]:font-semibold',
        '[&_table]:my-2.5 [&_table]:w-full [&_table]:border-collapse [&_table]:overflow-hidden [&_table]:rounded-lg [&_table]:text-xs',
        '[&_th]:border [&_th]:border-zinc-200/80 [&_th]:bg-zinc-50 [&_th]:px-2.5 [&_th]:py-1.5 [&_th]:text-left [&_th]:font-medium [&_th]:text-zinc-700',
        '[&_td]:border [&_td]:border-zinc-200/80 [&_td]:px-2.5 [&_td]:py-1.5',
        inverted
          ? '[&_code]:rounded [&_code]:bg-white/15 [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs'
          : '[&_code]:rounded [&_code]:bg-[#E6F3F2] [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs [&_code]:text-[#0D6E6E]',
        '[&_pre]:my-2.5 [&_pre]:overflow-x-auto [&_pre]:rounded-xl [&_pre]:bg-[#0F1E22] [&_pre]:p-3.5 [&_pre]:text-[#F4F7F8] [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_pre_code]:text-[#F4F7F8]',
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
  hideInternal = true,
}: {
  reasoning?: string
  toolSteps?: ToolStep[]
  defaultOpen?: boolean
  hideInternal?: boolean
}) {
  const { locale } = useI18n()
  const steps = normalizeToolSteps(toolSteps, hideInternal)
  const hasReasoning = Boolean(reasoning && reasoning.trim().length > 0)
  if (!hasReasoning && steps.length === 0) return null

  const runningStep = steps.find((s) => s.status === 'running')
  const title = runningStep
    ? getToolStepLabel(runningStep, locale, true)
    : buildWorkSummaryTitle(steps, locale)

  return (
    <details
      open={defaultOpen}
      className="group mb-2.5 rounded-xl border border-[rgba(16,27,30,0.09)] bg-white px-3 py-2 text-xs text-[#4A5A60] transition-colors"
    >
      <summary className="flex cursor-pointer list-none items-center gap-1.5 font-medium text-[#101B1E] select-none hover:text-[#0D6E6E]">
        {runningStep ? (
          <Loader2 className="h-3.5 w-3.5 animate-spin text-[#0D6E6E]" />
        ) : (
          <Sparkles className="h-3.5 w-3.5 text-[#0D6E6E]" />
        )}
        <span className="truncate">{title}</span>
        <ChevronRight className="ml-auto h-3.5 w-3.5 shrink-0 text-[#64767E] transition-transform group-open:rotate-90" />
      </summary>
      <div className="mt-2.5 ml-1.5 space-y-2 border-l border-[rgba(16,27,30,0.12)] pl-3.5">
        {steps.length > 0 && (
          <div className="space-y-1.5">
            {steps.map((step, idx) => (
              <div
                key={`${step.call_id ?? idx}-${idx}`}
                className="flex items-start justify-between gap-2 rounded-lg border border-[rgba(16,27,30,0.08)] bg-[#F6F7F9] px-2.5 py-1.5 text-[11px]"
              >
                <div className="flex min-w-0 items-start gap-1.5">
                  {step.status === 'running' ? (
                    <Loader2 className="mt-0.5 h-3 w-3 shrink-0 animate-spin text-[#0D6E6E]" />
                  ) : (
                    <CheckCircle2 className="mt-0.5 h-3 w-3 shrink-0 text-[#0F7B55]" />
                  )}
                  <div className="min-w-0">
                    <div className="font-medium text-zinc-800">
                      {getToolStepLabel(step, locale, step.status === 'running')}
                    </div>
                    {(step.summary || step.target) && (
                      <div className="mt-0.5 truncate text-[10px] text-zinc-500">
                        {step.summary || step.target}
                      </div>
                    )}
                  </div>
                </div>
                {typeof step.duration_ms === 'number' && step.duration_ms > 0 && (
                  <span className="shrink-0 font-mono text-[10px] text-zinc-400 tabular-nums">
                    {step.duration_ms}ms
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
        {hasReasoning && (
          <p className="whitespace-pre-wrap text-[11px] leading-relaxed text-zinc-500">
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
  const { locale } = useI18n()
  if (!citations || citations.length === 0) return null
  return (
    <div className="mt-3 flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] text-zinc-400">
        {locale === 'en' ? 'Sources' : '参考来源'}
      </span>
      {citations.map((c, idx) => (
        <button
          key={`${c.chunk_id}-${idx}`}
          type="button"
          onClick={() => onSelect(c)}
          className="inline-flex items-center gap-1 rounded-lg border border-[rgba(16,27,30,0.09)] bg-white px-2.5 py-1 text-[12px] font-medium text-[#4A5A60] transition-colors hover:border-[#B9DEDC] hover:bg-[#E6F3F2] hover:text-[#0D6E6E]"
        >
          <FileText className="h-3 w-3 opacity-70" />
          <span className="max-w-[180px] truncate">{c.title}</span>
          <span className="font-mono text-[10px] opacity-60 tabular-nums">
            [{idx + 1}]
          </span>
        </button>
      ))}
    </div>
  )
}
