import { memo, useCallback, useEffect, useRef, useState } from 'react'
import type { ChatMessage } from '@/lib/types'
import { useI18n } from '@/i18n'
import { cn, formatTime } from '@vera/ui'

export interface TimelineTurnSummary {
  id: string
  messageId: string
  userText: string
  assistantText: string
  createdAt: string
}

const MAX_MARKS = 40

/**
 * Group a flat conversation message list into dialogue turns:
 * each visible visitor message paired with the first following assistant/operator reply.
 */
export function buildTimelineTurns(messages: ChatMessage[]): TimelineTurnSummary[] {
  const turns: TimelineTurnSummary[] = []
  for (let i = 0; i < messages.length; i++) {
    const m = messages[i]
    const meta = (m.metadata ?? {}) as Record<string, unknown>
    if (meta.visibility === 'internal') continue
    if (m.role !== 'visitor') continue

    let replyText = ''
    for (let j = i + 1; j < messages.length; j++) {
      const next = messages[j]
      const nextMeta = (next.metadata ?? {}) as Record<string, unknown>
      if (nextMeta.visibility === 'internal') continue
      if (next.role === 'visitor') break
      if (next.role === 'assistant' || next.role === 'operator') {
        replyText = stripMarkdownLite(next.content)
        break
      }
    }

    turns.push({
      id: `turn-${m.id}`,
      messageId: m.id,
      userText: stripMarkdownLite(m.content) || '[Media / Card]',
      assistantText: replyText,
      createdAt: m.created_at,
    })
  }
  return turns
}

function stripMarkdownLite(text: string): string {
  return text
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/[#>*_`~-]{1,3}\s?/g, '')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/\s+/g, ' ')
    .trim()
}

function fisheyeScaleClass(distance: number | null): string {
  if (distance === null) return 'scale-x-[0.333]'
  if (distance === 0) return 'scale-x-100'
  if (distance === 1) return 'scale-x-[0.667]'
  if (distance === 2) return 'scale-x-[0.417]'
  return 'scale-x-[0.333]'
}

export const TimelineMinimap = memo(function TimelineMinimap({
  turns,
  activeTurnId,
  onSelectTurn,
  noReplyLabel,
}: {
  turns: TimelineTurnSummary[]
  activeTurnId: string | null
  onSelectTurn: (turnId: string) => void
  noReplyLabel?: string
}) {
  const { locale } = useI18n()
  const resolvedNoReply = noReplyLabel ?? (locale === 'en' ? 'Awaiting reply...' : '等待回复...')
  const railRef = useRef<HTMLDivElement>(null)
  const [hoveredIdx, setHoveredIdx] = useState<number | null>(null)
  const [focusedIdx, setFocusedIdx] = useState<number | null>(null)

  const visibleTurns = turns.length > MAX_MARKS ? turns.slice(-MAX_MARKS) : turns
  const activePreviewIdx = hoveredIdx ?? focusedIdx
  const previewTurn = activePreviewIdx !== null ? visibleTurns[activePreviewIdx] ?? null : null

  const indexFromClientY = useCallback(
    (clientY: number): number | null => {
      const rail = railRef.current
      if (!rail || visibleTurns.length === 0) return null
      const rect = rail.getBoundingClientRect()
      if (rect.height <= 0) return null
      const ratio = Math.min(1, Math.max(0, (clientY - rect.top) / rect.height))
      return Math.min(visibleTurns.length - 1, Math.floor(ratio * visibleTurns.length))
    },
    [visibleTurns.length],
  )

  useEffect(() => {
    setHoveredIdx(null)
    setFocusedIdx(null)
  }, [visibleTurns.length])

  if (visibleTurns.length < 2) return null

  const previewPercent =
    activePreviewIdx !== null && visibleTurns.length > 1
      ? Math.min(88, Math.max(12, ((activePreviewIdx + 0.5) / visibleTurns.length) * 100))
      : 50

  return (
    <div
      className="pointer-events-auto absolute top-1/2 left-2 z-20 -translate-y-1/2 select-none"
      onMouseLeave={() => setHoveredIdx(null)}
    >
      <div
        ref={railRef}
        role="navigation"
        aria-label={locale === 'en' ? 'Conversation timeline' : '对话时间线'}
        onMouseMove={(e) => setHoveredIdx(indexFromClientY(e.clientY))}
        onClick={(e) => {
          const idx = indexFromClientY(e.clientY)
          if (idx !== null && visibleTurns[idx]) {
            onSelectTurn(visibleTurns[idx].id)
          }
        }}
        className="flex cursor-pointer flex-col items-start py-2 pr-2 pl-0.5"
      >
        {visibleTurns.map((turn, idx) => {
          const isActive = activeTurnId === turn.id
          const distance = activePreviewIdx !== null ? Math.abs(idx - activePreviewIdx) : null
          const isExact = distance === 0

          return (
            <button
              key={turn.id}
              type="button"
              tabIndex={0}
              aria-label={
                locale === 'en'
                  ? `Jump to turn ${idx + 1}: ${turn.userText.slice(0, 32)}`
                  : `跳转到第 ${idx + 1} 轮：${turn.userText.slice(0, 32)}`
              }
              onFocus={() => setFocusedIdx(idx)}
              onBlur={() => setFocusedIdx((cur) => (cur === idx ? null : cur))}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  onSelectTurn(turn.id)
                }
              }}
              onClick={(e) => {
                e.stopPropagation()
                onSelectTurn(turn.id)
              }}
              className="group flex h-2.5 w-7 items-center justify-start focus:outline-none"
            >
              <span
                className={cn(
                  'block h-[2px] w-6 origin-left rounded-full transition-transform duration-150 ease-out will-change-transform',
                  fisheyeScaleClass(distance),
                  isExact
                    ? 'bg-zinc-900'
                    : isActive
                      ? 'bg-zinc-600'
                      : 'bg-zinc-300/90 group-hover:bg-[var(--secondary)]0',
                )}
              />
            </button>
          )
        })}
      </div>

      {/* Frosted Glass Floating Turn Preview Card */}
      {previewTurn && (
        <div
          style={{ top: `${previewPercent}%` }}
          className="vera-glass-popover pointer-events-none absolute left-9 z-30 w-80 -translate-y-1/2 rounded-2xl px-3.5 py-2.5 transition-[top] duration-100 ease-out"
        >
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-[13px] font-semibold text-[var(--foreground)]">
              {previewTurn.userText}
            </span>
            <span className="shrink-0 text-[10px] text-[var(--muted-foreground)] tabular-nums">
              {formatTime(previewTurn.createdAt)}
            </span>
          </div>
          <p className="mt-1 line-clamp-3 text-xs leading-relaxed text-[var(--muted-foreground)]">
            {previewTurn.assistantText || resolvedNoReply}
          </p>
        </div>
      )}
    </div>
  )
})
