export async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  const text = await res.text()
  let parsed: unknown
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      // ignore non-JSON body
    }
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`
    if (parsed && typeof parsed === 'object') {
      const body = parsed as { error?: { message?: string } | string; message?: string }
      if (typeof body.error === 'string' && body.error) {
        msg = body.error
      } else if (typeof body.error === 'object' && body.error?.message) {
        msg = body.error.message
      } else if (body.message) {
        msg = body.message
      }
    }
    throw new Error(msg)
  }
  return (parsed ?? {}) as T
}
