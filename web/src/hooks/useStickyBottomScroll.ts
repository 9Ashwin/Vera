import { useCallback, useEffect, useLayoutEffect, useRef } from 'react'

interface UseStickyBottomScrollOptions {
  feedRef?: React.RefObject<HTMLDivElement | null>
  sending: boolean
  messageCount: number
  lastMessageRole?: string
  scrollSignature: string | number
  thresholdPx?: number
}

export function useStickyBottomScroll({
  feedRef: externalFeedRef,
  sending,
  messageCount,
  lastMessageRole,
  scrollSignature,
  thresholdPx = 80,
}: UseStickyBottomScrollOptions) {
  const internalFeedRef = useRef<HTMLDivElement>(null)
  const scrollRef = externalFeedRef ?? internalFeedRef
  const contentRef = useRef<HTMLDivElement>(null)
  const pinnedToBottomRef = useRef(true)
  const prevMsgCountRef = useRef(messageCount)
  const prevSendingRef = useRef(sending)

  useLayoutEffect(() => {
    const appendedVisitor =
      messageCount > prevMsgCountRef.current && lastMessageRole === 'visitor'
    const startedSending = sending && !prevSendingRef.current
    if (appendedVisitor || startedSending) {
      pinnedToBottomRef.current = true
    }
    prevMsgCountRef.current = messageCount
    prevSendingRef.current = sending

    if (pinnedToBottomRef.current && scrollRef.current) {
      scrollRef.current.scrollTop = scrollRef.current.scrollHeight
    }
  }, [lastMessageRole, messageCount, scrollRef, scrollSignature, sending])

  useEffect(() => {
    const contentEl = contentRef.current
    if (!contentEl || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (pinnedToBottomRef.current && scrollRef.current) {
        scrollRef.current.scrollTop = scrollRef.current.scrollHeight
      }
    })
    observer.observe(contentEl)
    return () => observer.disconnect()
  }, [scrollRef])

  const handleScroll = useCallback(
    (e: React.UIEvent<HTMLDivElement>) => {
      const el = e.currentTarget
      const distFromBottom = el.scrollHeight - el.scrollTop - el.clientHeight
      pinnedToBottomRef.current = distFromBottom <= thresholdPx
    },
    [thresholdPx],
  )

  return { scrollRef, contentRef, handleScroll }
}
