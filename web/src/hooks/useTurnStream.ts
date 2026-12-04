import { useCallback, useRef, useState } from 'react'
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

      const handleEvent = (evt: AGUIEvent) => {
        if (streamAbortRef.current !== ac) return
        if (evt.type === 'TEXT_MESSAGE_CONTENT') {
          accumulated += evt.delta
          setStreamingText(accumulated)
          opts.onDelta?.(evt.delta, accumulated)
        } else if (evt.type === 'TOOL_CALL_START') {
          const target = evt.value && typeof evt.value.target === 'string' ? evt.value.target : undefined
          setLiveSteps((prev) => [
            ...prev,
            {
              call_id: evt.toolCallId ?? String(prev.length),
              name: evt.toolCallName,
              target,
              internal: INTERNAL_SKILL_TOOLS.has(evt.toolCallName),
              status: 'running',
            },
          ])
        } else if (evt.type === 'TOOL_CALL_END') {
          const summary = evt.value && typeof evt.value.summary === 'string' ? evt.value.summary : undefined
          setLiveSteps((prev) =>
            prev.map((s) =>
              s.call_id === evt.toolCallId || s.status === 'running'
                ? { ...s, status: 'done', ...(summary ? { summary } : {}) }
                : s,
            ),
          )
        } else if (evt.type === 'CUSTOM') {
          if (evt.name === 'REASONING_DELTA' && evt.delta) {
            setStreamingReasoning((prev) => prev + evt.delta)
          } else if (evt.name === 'CITATIONS' && Array.isArray(evt.value?.citations)) {
            setLiveCitations(evt.value.citations as Citation[])
          } else if ((evt.name === 'RICH_CARD' || evt.name === 'ORDER_CARD') && evt.value) {
            setLiveCards((prev) => [...prev, evt.value as unknown as RichCard])
          } else if (evt.name === 'HANDOFF_CREATED') {
            opts.onHandoffCreated?.(evt.value)
          } else if (evt.name === 'ROUTED_TO_OPERATOR') {
            opts.onRoutedToOperator?.()
          } else if (evt.name === 'RUN_CANCELED') {
            const reason = typeof evt.value?.reason === 'string' ? evt.value.reason : undefined
            opts.onRunCanceled?.(reason)
          }
        } else if (evt.type === 'RUN_ERROR') {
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
          streamAbortRef.current = null
          clearLiveState()
          await opts.onComplete?.({ text: accumulated.trim(), aborted, errored })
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
