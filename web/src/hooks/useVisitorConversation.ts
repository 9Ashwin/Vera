import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { MessageKey, TranslationParams } from '@/i18n'
import { visitorApi } from '@/lib/api'
import { useTurnStream } from '@/hooks/useTurnStream'
import { usePendingLocalImages } from '@/hooks/usePendingLocalImages'
import type {
  ApprovalRecord,
  ChatMessage,
  Conversation,
  OrderCard,
  Principal,
  ProactivePromptsResponse,
  UploadedAttachment,
  VisitorQueueStatus,
} from '@/lib/types'
import {
  pendingToOptimisticAttachments,
  revokePendingLocalImages,
} from '@/lib/imageFiles'
import {
  appendArchivedSegment,
  selectPriorResolvedConversations,
  type ArchivedConversationSegment,
} from '@/lib/visitorThread'

interface UseVisitorConversationOptions {
  embedMode: boolean
  postToHost: (event: string, payload?: Record<string, unknown>) => void
  onSyncOrders: (tok: string) => Promise<void> | void
  t: (key: MessageKey, params?: TranslationParams) => string
}

export function useVisitorConversation({
  embedMode,
  postToHost,
  onSyncOrders,
  t,
}: UseVisitorConversationOptions) {
  const [token, setToken] = useState('')
  const [visitor, setVisitor] = useState<Principal | null>(null)
  const [archivedSegments, setArchivedSegments] = useState<ArchivedConversationSegment[]>([])
  const [activeConv, setActiveConv] = useState<Conversation | null>(null)
  const [liveOperatorName, setLiveOperatorName] = useState('')
  const [queueStatus, setQueueStatus] = useState<VisitorQueueStatus | null>(null)
  const [leavingMsg, setLeavingMsg] = useState(false)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [approvals, setApprovals] = useState<ApprovalRecord[]>([])
  const [proactive, setProactive] = useState<ProactivePromptsResponse | null>(null)
  const [input, setInput] = useState('')
  const {
    pendingImages,
    setPendingImages,
    addPendingImages,
    removePendingImage,
    clearPendingImages,
  } = usePendingLocalImages()
  const [notice, setNotice] = useState<string | null>(null)
  const [csatOpen, setCsatOpen] = useState(false)
  const [csatScore, setCsatScore] = useState(5)
  const [csatTags, setCsatTags] = useState<string[]>([])
  const [csatComment, setCsatComment] = useState('')
  const [csatSubmitted, setCsatSubmitted] = useState(false)
  const [csatSubmitting, setCsatSubmitting] = useState(false)
  const [decidingApprovalId, setDecidingApprovalId] = useState<string | null>(null)
  const [actedCardActions, setActedCardActions] = useState<Record<string, string>>({})
  const [feedbackMap, setFeedbackMap] = useState<Record<string, 'up' | 'down'>>({})
  const [downModalMsgId, setDownModalMsgId] = useState<string | null>(null)
  const [downTags, setDownTags] = useState<string[]>([])
  const [downReason, setDownReason] = useState('')
  const [lightboxUrl, setLightboxUrl] = useState<string | null>(null)

  const feedRef = useRef<HTMLDivElement>(null)
  const sessionEpochRef = useRef(0)
  const messagesRef = useRef<ChatMessage[]>([])
  useEffect(() => {
    messagesRef.current = messages
  }, [messages])
  const onSyncOrdersRef = useRef(onSyncOrders)
  useEffect(() => {
    onSyncOrdersRef.current = onSyncOrders
  }, [onSyncOrders])

  const stream = useTurnStream()

  const scrollToBottom = useCallback(() => {
    requestAnimationFrame(() => {
      feedRef.current?.scrollTo({ top: feedRef.current.scrollHeight, behavior: 'smooth' })
    })
  }, [])

  const loadConversation = useCallback(
    async (tok: string, convId: string, silent = false) => {
      const [detail, apps, csat] = await Promise.all([
        visitorApi.getMessages(tok, convId),
        visitorApi.listApprovals(tok, convId),
        visitorApi.getCSAT(tok, convId).catch(() => null),
      ])
      setActiveConv(detail.conversation)
      const nextMsgs = detail.messages ?? []
      setMessages((prev) => {
        if (!silent || nextMsgs.length !== prev.length) {
          scrollToBottom()
        }
        return nextMsgs
      })
      setApprovals(apps)
      if (csat) {
        setCsatSubmitted(Boolean(csat.submitted))
        if (csat.submitted && typeof csat.score === 'number') setCsatScore(csat.score)
        if (csat.submitted && typeof csat.comment === 'string') setCsatComment(csat.comment)
      } else if (!silent) {
        setCsatSubmitted(false)
      }
      if (detail.conversation.status === 'human_handling') {
        const opMsg = [...nextMsgs]
          .reverse()
          .find(
            (m) =>
              (m.role === 'operator' || (m.role === 'system' && m.metadata?.event === 'operator_claimed')) &&
              typeof m.metadata?.operator_name === 'string' &&
              m.metadata.operator_name.trim() !== '',
          )
        if (opMsg && typeof opMsg.metadata?.operator_name === 'string') {
          setLiveOperatorName(opMsg.metadata.operator_name)
        }
      } else {
        setLiveOperatorName('')
      }
      if (detail.conversation.status === 'human_handling' && !detail.conversation.assigned_operator_id) {
        visitorApi.getQueueStatus(tok, convId).then(setQueueStatus).catch(() => {})
      } else {
        setQueueStatus(null)
      }
    },
    [scrollToBottom],
  )

  const applyVisitorSession = useCallback(
    async (tok: string, vis: Principal, loadOrders = false) => {
      sessionEpochRef.current += 1
      const epoch = sessionEpochRef.current
      // Clear stale conversation/SSE state synchronously before async fetch so EventSource
      // closes immediately and never connects to a prior guest/buyer ID using the new token.
      setActiveConv(null)
      setArchivedSegments([])
      messagesRef.current = []
      setMessages([])
      setApprovals([])
      setQueueStatus(null)
      setLiveOperatorName('')
      setToken(tok)
      setVisitor(vis)
      clearPendingImages()
      setActedCardActions({})
      setCsatSubmitted(false)
      const [convs, pro] = await Promise.all([
        visitorApi.listConversations(tok),
        visitorApi.getProactivePrompts(tok).catch(() => null),
      ])
      if (sessionEpochRef.current !== epoch) return
      setProactive(pro)
      if (convs.length > 0) {
        const prior = selectPriorResolvedConversations(convs)
        const [, loadedSegments] = await Promise.all([
          loadConversation(tok, convs[0].id),
          Promise.all(
            prior.map(async (c): Promise<ArchivedConversationSegment | null> => {
              try {
                const detail = await visitorApi.getMessages(tok, c.id)
                const msgs = detail.messages ?? []
                if (msgs.length === 0) return null
                return {
                  id: c.id,
                  endedAt: detail.conversation?.updated_at ?? c.updated_at,
                  messages: msgs,
                }
              } catch {
                return null
              }
            }),
          ),
        ])
        if (sessionEpochRef.current === epoch) {
          setArchivedSegments(
            loadedSegments.filter((s): s is ArchivedConversationSegment => s !== null),
          )
        }
      } else {
        const created = await visitorApi.createConversation(tok, embedMode ? 'web_widget' : 'web')
        if (sessionEpochRef.current !== epoch) return
        await loadConversation(tok, created.id)
      }
      if (loadOrders && !embedMode && sessionEpochRef.current === epoch) {
        await onSyncOrdersRef.current(tok)
      }
    },
    [clearPendingImages, embedMode, loadConversation],
  )

  useEffect(() => {
    if (!token || !activeConv?.id) return
    const convId = activeConv.id
    const es = new EventSource(
      `/api/v1/visitor/conversations/${convId}/events?token=${encodeURIComponent(token)}`,
    )
    es.onmessage = (ev) => {
      try {
        const parsed = JSON.parse(ev.data) as {
          type?: string
          payload?: { status?: string; operator_id?: string; operator_name?: string }
        }
        if (!parsed.type || parsed.type === 'CONNECTED') return
        if (parsed.type === 'STATUS_CHANGED' && parsed.payload) {
          const { status, operator_id, operator_name } = parsed.payload
          if (operator_name) setLiveOperatorName(operator_name)
          if (status) {
            setActiveConv((prev) =>
              prev
                ? {
                    ...prev,
                    status: status as Conversation['status'],
                    assigned_operator_id:
                      status === 'human_handling' ? (operator_id ?? prev.assigned_operator_id) : undefined,
                  }
                : prev,
            )
          }
        }
        if (parsed.type === 'CONVERSATION_RESOLVED') setCsatOpen(true)
        void loadConversation(token, convId, true)
      } catch {
        // ignore keepalive comments
      }
    }
    return () => es.close()
  }, [token, activeConv?.id, loadConversation])

  useEffect(() => {
    if (!token || !activeConv?.id) return
    const needsLivePoll =
      activeConv.status === 'human_handling' ||
      activeConv.status === 'awaiting_approval' ||
      approvals.some((a) => a.status === 'pending')
    if (!needsLivePoll) return
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void loadConversation(token, activeConv.id, true)
      }
    }, 3500)
    return () => window.clearInterval(timer)
  }, [token, activeConv?.id, activeConv?.status, approvals, loadConversation])

  const startFreshConversation = useCallback(
    async (tokenOverride?: string) => {
      const activeTok = tokenOverride || token
      if (!activeTok) return undefined
      sessionEpochRef.current += 1
      stream.reset()
      const created = await visitorApi.createConversation(activeTok, embedMode ? 'web_widget' : 'web')
      setArchivedSegments([])
      setActiveConv(created)
      messagesRef.current = []
      setMessages([])
      setApprovals([])
      clearPendingImages()
      setActedCardActions({})
      setCsatSubmitted(false)
      setLiveOperatorName('')
      setQueueStatus(null)
      return created
    },
    [clearPendingImages, embedMode, stream, token],
  )

  const ensureOpenConversation = useCallback(
    async (activeTok: string, targetConv: Conversation): Promise<Conversation> => {
      if (targetConv.status !== 'resolved') return targetConv
      const prevMessages = messagesRef.current
      setArchivedSegments((prev) => appendArchivedSegment(prev, targetConv, prevMessages))
      const created = await visitorApi.createConversation(activeTok, embedMode ? 'web_widget' : 'web')
      setActiveConv(created)
      messagesRef.current = []
      setMessages([])
      setApprovals([])
      setActedCardActions({})
      setCsatSubmitted(false)
      setLiveOperatorName('')
      setQueueStatus(null)
      return created
    },
    [embedMode],
  )

  const handleSend = useCallback(
    async (textOverride?: string, cardOverride?: OrderCard, convOverride?: Conversation, tokenOverride?: string) => {
      const activeTok = tokenOverride || token
      let targetConv = convOverride ?? activeConv
      const text = (textOverride ?? input).trim()
      const localImages = textOverride === undefined ? pendingImages : []
      if ((!text && !cardOverride && localImages.length === 0) || !activeTok || !targetConv) return

      if (!convOverride && targetConv.status === 'resolved') {
        try {
          targetConv = await ensureOpenConversation(activeTok, targetConv)
        } catch {
          setNotice(t('visitor.sendFailedNotice'))
          return
        }
      }

      const content =
        text ||
        (cardOverride
          ? t('visitor.defaultCardPrompt', {
              orderId: cardOverride.order_id,
              itemName: cardOverride.item_name,
            })
          : t('visitor.defaultAttachmentPrompt', { count: localImages.length }))

      if (textOverride === undefined) {
        setInput('')
        setPendingImages([])
      }
      setNotice(null)

      const tempId = `temp-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`
      const optimisticAtts =
        localImages.length > 0 ? pendingToOptimisticAttachments(localImages) : []
      const optimisticMsg: ChatMessage = {
        id: tempId,
        conversation_id: targetConv.id,
        role: 'visitor',
        sender_id: visitor?.subject_id ?? '',
        content,
        metadata: {
          ...(cardOverride ? { card: cardOverride } : {}),
          ...(optimisticAtts.length > 0 ? { attachments: optimisticAtts } : {}),
        },
        created_at: new Date().toISOString(),
      }
      setMessages((prev) => [...prev, optimisticMsg])
      scrollToBottom()

      let uploadedAtts: UploadedAttachment[] | undefined
      if (localImages.length > 0) {
        try {
          uploadedAtts = await Promise.all(
            localImages.map((img) => visitorApi.uploadAttachment(activeTok, img.file, targetConv.id)),
          )
        } catch (err: unknown) {
          setMessages((prev) => prev.filter((m) => m.id !== tempId))
          if (textOverride === undefined) {
            setPendingImages((cur) => [...localImages, ...cur])
            if (text) setInput((cur) => cur || text)
          }
          setNotice(err instanceof Error ? err.message : t('visitor.uploadFailedNotice'))
          return
        }
      }

      await stream.startTurn({
        transport: (onEvent, signal) =>
          visitorApi.streamMessage(
            activeTok,
            targetConv.id,
            content,
            onEvent,
            cardOverride,
            uploadedAtts,
            signal,
          ),
        onDelta: () => scrollToBottom(),
        onHandoffCreated: (payload) => {
          setActiveConv((prev) =>
            prev ? { ...prev, status: 'human_handling', assigned_operator_id: undefined } : prev,
          )
          postToHost('handoff', payload)
        },
        onRoutedToOperator: () => setNotice(t('visitor.routedToOperatorNotice')),
        onRunError: (msg) => setNotice(msg),
        onError: (err) => setNotice(err instanceof Error ? err.message : t('visitor.sendFailedNotice')),
        onComplete: async () => {
          await loadConversation(activeTok, targetConv.id)
          revokePendingLocalImages(localImages)
          if (!embedMode) {
            await onSyncOrdersRef.current(activeTok)
          }
        },
      })
    },
    [
      activeConv,
      embedMode,
      ensureOpenConversation,
      input,
      loadConversation,
      pendingImages,
      postToHost,
      scrollToBottom,
      setPendingImages,
      stream,
      t,
      token,
      visitor?.subject_id,
    ],
  )

  const handleDirectHandoff = useCallback(async () => {
    if (!token || !activeConv) return
    await stream.abort()
    let targetConv = activeConv
    if (targetConv.status === 'resolved') {
      try {
        targetConv = await ensureOpenConversation(token, targetConv)
      } catch (err: unknown) {
        setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
        return
      }
    }
    try {
      await visitorApi.requestHumanHandoff(token, targetConv.id, t('visitor.requestHumanReason'))
      setActiveConv((prev) =>
        prev && prev.id === targetConv.id
          ? { ...prev, status: 'human_handling', assigned_operator_id: undefined }
          : prev,
      )
      setNotice(null)
      postToHost('handoff', { conversation_id: targetConv.id })
      await loadConversation(token, targetConv.id)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.requestHumanFailed'))
    }
  }, [activeConv, ensureOpenConversation, loadConversation, postToHost, stream, t, token])

  const handleLeaveOfflineMessage = async () => {
    if (!token || !activeConv || leavingMsg) return
    setLeavingMsg(true)
    try {
      await visitorApi.createOfflineLeaveMessage(token, activeConv.id)
      setNotice(t('visitor.offlineMessageSuccess'))
      await loadConversation(token, activeConv.id, true)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.offlineMessageFailed'))
    } finally {
      setLeavingMsg(false)
    }
  }

  const refreshProactive = useCallback(
    async (tokOverride?: string) => {
      const targetToken = tokOverride || token
      if (!targetToken) return
      const pro = await visitorApi.getProactivePrompts(targetToken).catch(() => null)
      if (pro) setProactive(pro)
    },
    [token],
  )

  const markCardActed = useCallback((cardKey: string, actionValue: string) => {
    setActedCardActions((prev) => ({ ...prev, [cardKey]: actionValue }))
  }, [])

  const handleConfirmApproval = async (approvalId: string, approve: boolean) => {
    if (!token || !activeConv || decidingApprovalId) return
    setDecidingApprovalId(approvalId)
    try {
      await visitorApi.decideConfirmation(token, approvalId, approve)
      setNotice(approve ? t('visitor.approvalConfirmedNotice') : t('visitor.approvalCanceledNotice'))
      await loadConversation(token, activeConv.id)
      await refreshProactive(token)
      if (!embedMode) await onSyncOrdersRef.current(token)
    } catch (err: unknown) {
      setNotice(err instanceof Error ? err.message : t('visitor.approvalActionFailed'))
    } finally {
      setDecidingApprovalId(null)
    }
  }

  const handleSubmitCSAT = async () => {
    if (!token || !activeConv || csatSubmitting) return
    setCsatSubmitting(true)
    try {
      const commentText = [csatTags.join(', '), csatComment.trim()].filter(Boolean).join('; ')
      await visitorApi.submitCSAT(token, activeConv.id, csatScore, commentText)
      setCsatSubmitted(true)
      setCsatOpen(false)
      setNotice(t('visitor.csatThanksNotice'))
      postToHost('satisfaction', { score: csatScore, comment: commentText })
    } finally {
      setCsatSubmitting(false)
    }
  }

  const handleThumb = async (msgId: string, rating: 'up' | 'down') => {
    if (!token || !activeConv) return
    if (rating === 'down') {
      setDownModalMsgId(msgId)
      setDownTags([])
      setDownReason('')
      return
    }
    await visitorApi.submitMessageFeedback(token, activeConv.id, msgId, 'up')
    setFeedbackMap((prev) => ({ ...prev, [msgId]: 'up' }))
  }

  const submitDownFeedback = async () => {
    if (!token || !activeConv || !downModalMsgId) return
    const combined = [...downTags, downReason.trim()].filter(Boolean).join('；')
    await visitorApi.submitMessageFeedback(token, activeConv.id, downModalMsgId, 'down', combined)
    setFeedbackMap((prev) => ({ ...prev, [downModalMsgId]: 'down' }))
    setDownModalMsgId(null)
    setDownTags([])
    setNotice(t('visitor.feedbackReceivedNotice'))
  }

  const statusText = useMemo(() => {
    if (activeConv?.status === 'human_handling') {
      if (activeConv.assigned_operator_id) {
        return t('visitor.statusOperatorConnected', {
          name: liveOperatorName ? ` · ${liveOperatorName}` : '',
        })
      }
      return t('visitor.statusConnecting')
    }
    if (activeConv?.status === 'awaiting_approval') return t('visitor.statusUnderReview')
    if (activeConv?.status === 'resolved') return t('visitor.statusResolved')
    return t('visitor.onlineService')
  }, [activeConv?.assigned_operator_id, activeConv?.status, liveOperatorName, t])

  const statusDotClass =
    activeConv?.status === 'human_handling' && !activeConv.assigned_operator_id
      ? 'bg-[var(--warning)]'
      : activeConv?.status === 'awaiting_approval'
        ? 'bg-[var(--warning)]'
        : activeConv?.status === 'resolved'
          ? 'bg-[var(--muted-foreground)]'
          : activeConv?.status === 'human_handling'
            ? 'bg-[var(--primary)]'
            : 'bg-[var(--success)]'

  return {
    feedRef,
    token,
    visitor,
    archivedSegments,
    activeConv,
    liveOperatorName,
    queueStatus,
    leavingMsg,
    messages,
    approvals,
    proactive,
    input,
    setInput,
    pendingImages,
    addPendingImages,
    removePendingImage,
    notice,
    setNotice,
    stream,
    statusText,
    statusDotClass,
    csatOpen,
    setCsatOpen,
    csatScore,
    setCsatScore,
    csatTags,
    setCsatTags,
    csatComment,
    setCsatComment,
    csatSubmitted,
    csatSubmitting,
    decidingApprovalId,
    actedCardActions,
    markCardActed,
    refreshProactive,
    feedbackMap,
    downModalMsgId,
    setDownModalMsgId,
    downTags,
    setDownTags,
    downReason,
    setDownReason,
    lightboxUrl,
    setLightboxUrl,
    loadConversation,
    applyVisitorSession,
    startFreshConversation,
    handleSend,
    handleDirectHandoff,
    handleLeaveOfflineMessage,
    handleConfirmApproval,
    handleSubmitCSAT,
    handleThumb,
    submitDownFeedback,
  }
}
