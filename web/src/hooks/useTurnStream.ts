import { useCallback, useRef, useState } from 'react'
import { EventType } from '@ag-ui/core'
import type { AGUIEvent, Citation, RichCard, ToolStep } from '@/lib/types'

export interface TurnStreamOptions {
  transport: (onEvent: (evt: AGUIEvent) => void, signal: AbortSignal) => Promise<void>
  onDelta?: (delta: string, accumulated: string) => void
  onHandoffCreated?: (payload?: Record<string, unknown>) => void
  onRoutedToOperator?: () => void
  onRunCanceled?: (reason?: string) => void
  onRunError?: (message: string) => void
  onAborted?: () => void
  onError?: (err: unknown) => void
  onComplete?: (summary: { text: string; aborted: boolean; errored: boolean }) => Promise<void> | void
}

const INTERNAL_SKILL_TOOLS = new Set(['load_skill', 'list_skills', 'load_skill_resource'])

function extractToolTarget(parsed: Record<string, unknown>): string | undefined {
  for (const key of ['target', 'order_id', 'orderId', 'tracking_no', 'query', 'slug', 'name']) {
    const val = parsed[key]
    if (typeof val === 'string' && val.trim() !== '') {
      return val.trim()
    }
  }
  return undefined
}

export function useTurnStream() {
  const [sending, setSending] = useState(false)
  const [streamingText, setStreamingText] = useState('')
  const [streamingReasoning, setStreamingReasoning] = useState('')
  const [liveSteps, setLiveSteps] = useState<ToolStep[]>([])
  const [liveCitations, setLiveCitations] = useState<Citation[]>([])
  const [liveCards, setLiveCards] = useState<RichCard[]>([])

  const streamAbortRef = useRef<AbortController | null>(null)

  const clearLiveState = useCallback(() => {
    setSending(false)
    setStreamingText('')
    setStreamingReasoning('')
    setLiveSteps([])
    setLiveCitations([])
    setLiveCards([])
  }, [])

  const reset = useCallback(() => {
    if (streamAbortRef.current) {
      streamAbortRef.current.abort()
      streamAbortRef.current = null
    }
    clearLiveState()
  }, [clearLiveState])

  const abort = useCallback(async (cancelOnServer?: () => Promise<void>) => {
    streamAbortRef.current?.abort()
    if (cancelOnServer) {
      try {
        await cancelOnServer()
      } catch {
        // Best-effort server-side cancel alongside client stream abort.
      }
    }
  }, [])

  const startTurn = useCallback(
    async (opts: TurnStreamOptions) => {
      if (streamAbortRef.current) {
        streamAbortRef.current.abort()
      }

      const ac = new AbortController()
      streamAbortRef.current = ac

      setSending(true)
      setStreamingText('')
      setStreamingReasoning('')
      setLiveSteps([])
      setLiveCitations([])
      setLiveCards([])

      let accumulated = ''
      let aborted = false
      let errored = false
      const toolArgs = new Map<string, string>()

      const handleEvent = (evt: AGUIEvent) => {
        if (streamAbortRef.current !== ac) return
        if (evt.type === EventType.TEXT_MESSAGE_CONTENT) {
          accumulated += evt.delta
          setStreamingText(accumulated)
          opts.onDelta?.(evt.delta, accumulated)
        } else if (evt.type === EventType.REASONING_MESSAGE_CONTENT) {
          setStreamingReasoning((prev) => prev + evt.delta)
        } else if (evt.type === EventType.TOOL_CALL_START) {
          setLiveSteps((prev) => [
            ...prev,
            {
              call_id: evt.toolCallId,
              name: evt.toolCallName,
              internal: INTERNAL_SKILL_TOOLS.has(evt.toolCallName),
              status: 'running',
            },
          ])
        } else if (evt.type === EventType.TOOL_CALL_ARGS) {
          const nextArgs = (toolArgs.get(evt.toolCallId) ?? '') + evt.delta
          toolArgs.set(evt.toolCallId, nextArgs)
          try {
            const parsed = JSON.parse(nextArgs) as Record<string, unknown>
            if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
              const target = extractToolTarget(parsed)
              if (target) {
                setLiveSteps((prev) =>
                  prev.map((s) => (s.call_id === evt.toolCallId ? { ...s, target } : s)),
                )
              }
            }
          } catch {
            // Partial JSON arguments chunk; wait for subsequent chunks.
          }
        } else if (evt.type === EventType.TOOL_CALL_END) {
          setLiveSteps((prev) =>
            prev.map((s) =>
              s.call_id === evt.toolCallId ? { ...s, status: 'done' } : s,
            ),
          )
        } else if (evt.type === EventType.TOOL_CALL_RESULT) {
          const summary =
            typeof evt.content === 'string'
              ? evt.content
              : Array.isArray(evt.content)
                ? evt.content
                    .map((p) =>
                      p && typeof p === 'object' && 'text' in p && typeof p.text === 'string'
                        ? p.text
                        : '',
                    )
                    .filter(Boolean)
                    .join(' ')
                : ''
          setLiveSteps((prev) =>
            prev.map((s) =>
              s.call_id === evt.toolCallId
                ? { ...s, status: 'done', ...(summary ? { summary } : {}) }
                : s,
            ),
          )
        } else if (evt.type === EventType.CUSTOM) {
          const val =
            evt.value && typeof evt.value === 'object'
              ? (evt.value as Record<string, unknown>)
              : undefined
          if (evt.name === 'CITATIONS' && Array.isArray(val?.citations)) {
            setLiveCitations(val.citations as Citation[])
          } else if (evt.name === 'RICH_CARD' && val) {
            setLiveCards((prev) => [...prev, val as unknown as RichCard])
          } else if (evt.name === 'HANDOFF_CREATED') {
            opts.onHandoffCreated?.(val)
          } else if (evt.name === 'ROUTED_TO_OPERATOR') {
            opts.onRoutedToOperator?.()
          } else if (evt.name === 'RUN_CANCELED') {
            const reason = typeof val?.reason === 'string' ? val.reason : undefined
            opts.onRunCanceled?.(reason)
          }
        } else if (evt.type === EventType.RUN_ERROR) {
          errored = true
          opts.onRunError?.(evt.message)
        }
      }

      try {
        await opts.transport(handleEvent, ac.signal)
      } catch (err: unknown) {
        if (streamAbortRef.current !== ac) return
        if (err instanceof DOMException && err.name === 'AbortError') {
          aborted = true
          opts.onAborted?.()
        } else {
          errored = true
          opts.onError?.(err)
        }
      } finally {
        if (streamAbortRef.current === ac) {
          try {
            await opts.onComplete?.({ text: accumulated.trim(), aborted, errored })
          } finally {
            if (streamAbortRef.current === ac) {
              streamAbortRef.current = null
              clearLiveState()
            }
          }
        }
      }
    },
    [clearLiveState],
  )

  return {
    sending,
    streamingText,
    streamingReasoning,
    liveSteps,
    liveCitations,
    liveCards,
    startTurn,
    abort,
    reset,
  }
}
