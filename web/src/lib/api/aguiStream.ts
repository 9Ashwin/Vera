import { EventType, type BaseEvent } from '@ag-ui/core'
import { enforceEvents, runHttpRequest, transformHttpEventStream } from '@ag-ui/client'
import type { AGUIEvent } from '@/lib/types'

async function consumeAGUISSE(
  res: Response,
  onEvent: (evt: AGUIEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  if (!res.body) {
    throw new Error(`Stream failed (${res.status})`)
  }
  if (signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError')
  }
  await new Promise<void>((resolve, reject) => {
    let settled = false
    const stream$ = enforceEvents(false)(
      transformHttpEventStream(runHttpRequest(() => Promise.resolve(res)), false),
    )
    const sub = stream$.subscribe({
      next: (evt: BaseEvent) => {
        if (signal?.aborted) {
          onAbort()
          return
        }
        const rawCode = (evt as { code?: unknown }).code
        if (evt.type === EventType.RUN_ERROR && rawCode === 'abort') {
          onAbort()
          return
        }
        onEvent(evt as AGUIEvent)
      },
      error: (err: unknown) => {
        if (settled) return
        settled = true
        signal?.removeEventListener('abort', onAbort)
        if (signal?.aborted || (err instanceof Error && err.name === 'AbortError')) {
          reject(new DOMException('Aborted', 'AbortError'))
          return
        }
        reject(err)
      },
      complete: () => {
        if (settled) return
        settled = true
        signal?.removeEventListener('abort', onAbort)
        if (signal?.aborted) {
          reject(new DOMException('Aborted', 'AbortError'))
          return
        }
        resolve()
      },
    })
    function onAbort() {
      if (settled) return
      settled = true
      sub.unsubscribe()
      reject(new DOMException('Aborted', 'AbortError'))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}

export async function postAGUIStream(
  url: string,
  headers: HeadersInit,
  body: Record<string, unknown>,
  onEvent: (evt: AGUIEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const res = await fetch(url, {
    method: 'POST',
    headers,
    body: JSON.stringify(body),
    signal,
  })
  if (!res.ok || !res.body) {
    throw new Error(`Stream failed (${res.status})`)
  }
  await consumeAGUISSE(res, onEvent, signal)
}
