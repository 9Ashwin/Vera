import { requestJSON } from '@/lib/http'
import { postAGUIStream } from './aguiStream'
import type {
  AGUIEvent,
  ChatMessage,
  Conversation,
  HandoffPackage,
  OrderCard,
} from '@/lib/types'

export const embedPublicApi = {
  getConfig: (channelId: string, embedToken: string) =>
    requestJSON<import('@/lib/types').EmbedChannelPublicConfig>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/config`,
      { headers: { Authorization: `Embed ${embedToken}` } },
    ),

  createSession: (
    channelId: string,
    embedToken: string,
    payload: { visitor_id?: string; display_name?: string; context?: Record<string, unknown> },
  ) =>
    requestJSON<import('@/lib/types').EmbedSessionCreateResponse>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Embed ${embedToken}`,
        },
        body: JSON.stringify(payload),
      },
    ),

  verifySession: (channelId: string, embedToken: string, convId: string, sig: string) =>
    requestJSON<{ valid: boolean; conversation: Conversation; messages: ChatMessage[] }>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/verify`,
      {
        method: 'POST',
        headers: {
          Authorization: `Embed ${embedToken}`,
          'X-Embed-Session': sig,
        },
      },
    ),

  streamMessage: async (
    channelId: string,
    embedToken: string,
    convId: string,
    sig: string,
    content: string,
    onEvent: (evt: AGUIEvent) => void,
    options?: { card?: OrderCard; context?: Record<string, unknown>; signal?: AbortSignal },
  ): Promise<void> => {
    const payload: Record<string, unknown> = { content }
    if (options?.card) payload.card = options.card
    if (options?.context && Object.keys(options.context).length > 0) payload.context = options.context
    await postAGUIStream(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/messages`,
      {
        'Content-Type': 'application/json',
        Authorization: `Embed ${embedToken}`,
        'X-Embed-Session': sig,
      },
      payload,
      onEvent,
      options?.signal,
    )
  },

  requestHandoff: (channelId: string, embedToken: string, convId: string, sig: string, reason = '') =>
    requestJSON<{ status: string; handoff_package: HandoffPackage }>(
      `/api/v1/embed/${encodeURIComponent(channelId)}/sessions/${encodeURIComponent(convId)}/handoff`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Embed ${embedToken}`,
          'X-Embed-Session': sig,
        },
        body: JSON.stringify({ reason }),
      },
    ),
}
