import { requestJSON } from '@/lib/http'
import type { CRMRevealRequest, CRMRevealResponse } from '@/lib/commerceTypes'

export function revealConversationCRMPII(
  token: string,
  convId: string,
  payload: CRMRevealRequest,
): Promise<CRMRevealResponse> {
  return requestJSON<CRMRevealResponse>(
    `/api/v1/desk/conversations/${encodeURIComponent(convId)}/crm/reveal`,
    {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify(payload),
    },
  )
}
