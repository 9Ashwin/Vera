import type { ChatMessage, UploadedAttachment } from './types'

async function postFormOrJSON<T>(url: string, init: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    try {
      const body = (await res.json()) as { error?: { message?: string } }
      if (body.error?.message) msg = body.error.message
    } catch {
      // ignore non-json error body
    }
    throw new Error(msg)
  }
  return (await res.json()) as T
}

export function uploadDeskAttachment(
  token: string,
  file: File,
  conversationId?: string,
): Promise<UploadedAttachment> {
  const fd = new FormData()
  fd.append('file', file)
  if (conversationId) fd.append('conversation_id', conversationId)
  return postFormOrJSON<UploadedAttachment>('/api/v1/desk/attachments', {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}` },
    body: fd,
  })
}

export function replyDeskWithAttachments(
  token: string,
  convId: string,
  content: string,
  visibility: 'public' | 'internal',
  attachments?: UploadedAttachment[],
): Promise<ChatMessage> {
  return postFormOrJSON<ChatMessage>(`/api/v1/desk/conversations/${convId}/reply`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify({
      content,
      visibility,
      ...(attachments && attachments.length > 0 ? { attachments } : {}),
    }),
  })
}
