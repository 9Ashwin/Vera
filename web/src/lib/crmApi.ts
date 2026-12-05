import type { CRMRevealRequest, CRMRevealResponse } from '@/lib/commerceTypes'

export async function revealConversationCRMPII(
  token: string,
  convId: string,
  payload: CRMRevealRequest,
): Promise<CRMRevealResponse> {
  const res = await fetch(`/api/v1/desk/conversations/${encodeURIComponent(convId)}/crm/reveal`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(payload),
  })
  const text = await res.text()
  let parsed: Record<string, unknown> = {}
  if (text) {
    try {
      parsed = JSON.parse(text) as Record<string, unknown>
    } catch {
      /* ignore non-JSON upstream error body */
    }
  }
  if (!res.ok) {
    const errObj = parsed.error as { message?: string } | string | undefined
    const msg =
      typeof errObj === 'string'
        ? errObj
        : errObj?.message || `HTTP ${res.status}`
    throw new Error(msg)
  }
  return parsed as unknown as CRMRevealResponse
}
