import { requestJSON } from '@/lib/http'
import type { ChatMessage, UploadedAttachment } from './types'

export function uploadDeskAttachment(
  token: string,
  file: File,
  conversationId?: string,
): Promise<UploadedAttachment> {
  const fd = new FormData()
  fd.append('file', file)
  if (conversationId) fd.append('conversation_id', conversationId)
  return requestJSON<UploadedAttachment>('/api/v1/desk/attachments', {
    method: 'POST',
    headers: { Authorization: `Bearer ${token}` },
    body: fd,
  })
}

export function replyDeskWithAttachments(
  token: string,
  convId: string,
  content: string,
  attachments?: UploadedAttachment[],
): Promise<ChatMessage> {
  return requestJSON<ChatMessage>(`/api/v1/desk/conversations/${convId}/reply`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify({
      content,
      ...(attachments && attachments.length > 0 ? { attachments } : {}),
    }),
  })
}
