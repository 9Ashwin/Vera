import Markdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { CheckCircle2, ChevronRight, FileText, Loader2, Sparkles } from 'lucide-react'
import type { Citation, ToolStep } from '@/lib/types'
import { cn } from '@/components/ui'
import { useI18n } from '@/i18n'
import {
  buildWorkSummaryTitle,
  getToolStepLabel,
  normalizeToolSteps,
} from './ConversationTimeline'

export function MarkdownBody({ content, inverted = false }: { content: string; inverted?: boolean }) {
  return (
    <div
      className={cn(
        'text-[14px] leading-[1.7] text-[var(--foreground)] [&>*:first-child]:mt-0 [&>*:last-child]:mb-0',
        '[&_p]:my-2 [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-0.5',
        '[&_h1]:mt-3.5 [&_h1]:mb-1.5 [&_h1]:text-[15px] [&_h1]:font-semibold',
        '[&_h2]:mt-3 [&_h2]:mb-1 [&_h2]:text-sm [&_h2]:font-semibold',
        '[&_h3]:mt-2.5 [&_h3]:mb-1 [&_h3]:text-sm [&_h3]:font-medium',
        '[&_strong]:font-semibold',
        '[&_table]:my-2.5 [&_table]:w-full [&_table]:border-collapse [&_table]:overflow-hidden [&_table]:rounded-lg [&_table]:text-xs',
        '[&_th]:border [&_th]:border-[var(--border)] [&_th]:bg-[var(--secondary)] [&_th]:px-2.5 [&_th]:py-1.5 [&_th]:text-left [&_th]:font-medium [&_th]:text-[var(--muted-foreground)]',
        '[&_td]:border [&_td]:border-[var(--border)] [&_td]:px-2.5 [&_td]:py-1.5',
        inverted
          ? 'text-white [&_code]:rounded [&_code]:bg-white/15 [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs'
          : '[&_code]:rounded [&_code]:bg-[var(--code-background)] [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-xs [&_code]:text-[var(--foreground)]',
        '[&_pre]:my-2.5 [&_pre]:overflow-x-auto [&_pre]:rounded-xl [&_pre]:border [&_pre]:border-[var(--border)] [&_pre]:bg-[#0D0D10] [&_pre]:p-3.5 [&_pre]:text-zinc-100 [&_pre_code]:bg-transparent [&_pre_code]:p-0 [&_pre_code]:text-zinc-100',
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
    <details open={defaultOpen} className="group mb-2 text-[12.5px] text-[var(--muted-foreground)]">
      <summary className="inline-flex max-w-full cursor-pointer list-none items-center gap-1.5 rounded-md py-0.5 font-normal text-[var(--muted-foreground)] transition-colors select-none hover:text-[var(--foreground)] [&::-webkit-details-marker]:hidden">
        {runningStep ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-[var(--primary)]" />
        ) : (
          <Sparkles className="h-3.5 w-3.5 shrink-0 text-[var(--muted-foreground)] transition-colors group-hover:text-[var(--foreground)]" />
        )}
        <span className={cn('truncate', runningStep && 'live-tool-shine')}>{title}</span>
        <ChevronRight className="h-3 w-3 shrink-0 opacity-60 transition-transform duration-150 group-open:rotate-90" />
      </summary>
      <div className="mt-1.5 ml-1.5 space-y-1.5 border-l border-[var(--border)] pl-3.5">
        {steps.length > 0 && (
          <div className="space-y-1">
            {steps.map((step, idx) => (
              <div
                key={`${step.call_id ?? idx}-${idx}`}
                className="flex items-start justify-between gap-2 py-0.5 text-[12px]"
              >
                <div className="flex min-w-0 items-start gap-2">
                  {step.status === 'running' ? (
                    <Loader2 className="mt-0.5 h-3 w-3 shrink-0 animate-spin text-[var(--primary)]" />
                  ) : (
                    <CheckCircle2 className="mt-0.5 h-3 w-3 shrink-0 text-[var(--success)]" />
                  )}
                  <div className="min-w-0">
                    <div
                      className={cn(
                        'font-medium text-[var(--foreground)]',
                        step.status === 'running' && 'live-tool-shine',
                      )}
                    >
                      {getToolStepLabel(step, locale, step.status === 'running')}
                    </div>
                    {(step.summary || step.target) && (
                      <div className="mt-0.5 truncate text-[11px] text-[var(--muted-foreground)]">
                        {step.summary || step.target}
                      </div>
                    )}
                  </div>
                </div>
                {typeof step.duration_ms === 'number' && step.duration_ms > 0 && (
                  <span className="shrink-0 font-mono text-[10px] text-[var(--muted-foreground)] tabular-nums">
                    {step.duration_ms}ms
                  </span>
                )}
              </div>
            ))}
          </div>
        )}
        {hasReasoning && (
          <p className="whitespace-pre-wrap pt-0.5 text-[11.5px] leading-relaxed text-[var(--muted-foreground)]">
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
    <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
      <span className="text-[11px] text-[var(--muted-foreground)]">
        {locale === 'en' ? 'Sources' : '参考来源'}
      </span>
      {citations.map((c, idx) => (
        <button
          key={`${c.chunk_id}-${idx}`}
          type="button"
          onClick={() => onSelect(c)}
          className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-[var(--border)] bg-[var(--card)] px-2 py-0.5 text-[11.5px] font-medium text-[var(--muted-foreground)] transition-colors hover:border-[var(--input)] hover:bg-[var(--accent)] hover:text-[var(--foreground)]"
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
