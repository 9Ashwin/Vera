import { expect, type APIRequestContext, type Page } from '@playwright/test'

export const VISITOR_URL = process.env.VERA_VISITOR_URL || 'http://127.0.0.1:15173'
export const DESK_URL = process.env.VERA_DESK_URL || 'http://127.0.0.1:15174'
export const API_URL = process.env.VERA_API_URL || 'http://127.0.0.1:18088'

export interface ErrorCollector {
  assertZeroErrors: () => void
  errors: () => string[]
}

export function attachErrorCollector(page: Page): ErrorCollector {
  const errs: string[] = []
  page.on('pageerror', (e) => errs.push(`pageerror: ${e.message}`))
  page.on('console', (m) => {
    if (m.type() === 'error') {
      errs.push(`console.error: ${m.text()}`)
    }
  })
  page.on('response', (res) => {
    const status = res.status()
    if (status >= 500) {
      errs.push(`http ${status}: ${res.request().method()} ${res.url()}`)
    }
  })
  return {
    assertZeroErrors: () => expect(errs).toEqual([]),
    errors: () => [...errs],
  }
}

export async function loginDeskAPI(
  request: APIRequestContext,
  email = 'admin@vera.local',
  password = 'vera-admin-123',
  workspaceSlug?: string,
): Promise<{ access_token: string; operator: Record<string, unknown> }> {
  const res = await request.post(`${API_URL}/api/v1/auth/login`, {
    data: { email, password },
  })
  expect(res.ok()).toBeTruthy()
  let data = await res.json()

  if (workspaceSlug && workspaceSlug !== 'default') {
    const wsRes = await request.get(`${API_URL}/api/v1/desk/workspaces`, {
      headers: { Authorization: `Bearer ${data.access_token}` },
    })
    expect(wsRes.ok()).toBeTruthy()
    const wsBody = await wsRes.json()
    const target = (wsBody.workspaces ?? []).find((w: { slug: string }) => w.slug === workspaceSlug)
    expect(target).toBeTruthy()
    const swRes = await request.post(`${API_URL}/api/v1/desk/workspaces/${target.id}/switch`, {
      headers: { Authorization: `Bearer ${data.access_token}` },
    })
    expect(swRes.ok()).toBeTruthy()
    data = await swRes.json()
  }

  return data
}

export async function authenticateDeskPage(
  page: Page,
  request: APIRequestContext,
  workspaceSlug: 'global-flagship' | 'default',
  locale: 'en' | 'zh',
) {
  const data = await loginDeskAPI(request, 'admin@vera.local', 'vera-admin-123', workspaceSlug)
  await page.goto(`${DESK_URL}/desk/login`, { waitUntil: 'domcontentloaded' })
  await page.evaluate(
    ({ tok, op, loc }) => {
      localStorage.setItem('vera_token', tok)
      localStorage.setItem('vera_operator', JSON.stringify(op))
      localStorage.setItem('vera_locale', loc)
      localStorage.setItem('vera_onboarding_dismissed', '1')
    },
    { tok: data.access_token, op: data.operator, loc: locale },
  )
  return data
}

export async function provisionOperatorAPI(
  request: APIRequestContext,
  adminToken: string,
  payload: { email: string; name: string; role: 'admin' | 'operator' | 'viewer' },
): Promise<{ initial_password: string; member: { id: string; email: string; role: string } }> {
  const res = await request.post(`${API_URL}/api/v1/desk/members`, {
    headers: { Authorization: `Bearer ${adminToken}` },
    data: payload,
  })
  expect(res.status()).toBe(201)
  return res.json()
}
