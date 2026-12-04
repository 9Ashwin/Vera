import { test, expect } from '@playwright/test'

const DESK_URL = process.env.VERA_DESK_URL || 'http://127.0.0.1:5174'
const API_URL = process.env.VERA_API_URL || 'http://127.0.0.1:8088'

async function authenticateDesk(
  page: import('@playwright/test').Page,
  request: import('@playwright/test').APIRequestContext,
  workspaceSlug: 'global-flagship' | 'default',
  locale: 'en' | 'zh',
) {
  const res = await request.post(`${API_URL}/api/v1/auth/login`, {
    data: {
      email: 'admin@vera.local',
      password: 'vera-admin-123',
    },
  })
  expect(res.ok()).toBeTruthy()
  let data = await res.json()

  if (workspaceSlug !== 'default') {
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

  await page.goto(`${DESK_URL}/login`, { waitUntil: 'domcontentloaded' })
  await page.evaluate(
    ({ tok, op, loc }) => {
      localStorage.setItem('vera_token', tok)
      localStorage.setItem('vera_operator', JSON.stringify(op))
      localStorage.setItem('vera_locale', loc)
    },
    { tok: data.access_token, op: data.operator, loc: locale },
  )
}

test.describe('Operator Desk E2E (English Global Store)', () => {
  test('navigates Workbench, Runtime & Channels (Models, Outbox, ADK/A2A), Knowledge + SOP Playbooks, Settings -> Agent Profiles, Evals, Tickets, and Metrics with zero errors', async ({
    page,
    request,
  }) => {
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.on('console', (m) => {
      if (m.type() === 'error') errors.push(m.text())
    })

    await authenticateDesk(page, request, 'global-flagship', 'en')

    // 1. Workbench (/desk)
    await page.goto(`${DESK_URL}/desk`, { waitUntil: 'networkidle' })
    await expect(page.getByText('Conversations').first()).toBeVisible()

    // 2. Runtime & Channels (/desk/runtime)
    await page.goto(`${DESK_URL}/desk/runtime`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Runtime & Channels' })).toBeVisible()

    // 2a. Models & routing tab
    await expect(page.getByText('Active routing tiers')).toBeVisible()
    await expect(page.getByText('Curated model catalog')).toBeVisible()

    // 2b. Channel outbox tab
    await page.getByRole('button', { name: 'Channel outbox' }).click()
    await expect(page.getByText('Durable channel outbox')).toBeVisible()

    // 2c. ADK & A2A Discovery tab
    await page.getByRole('button', { name: 'ADK & A2A' }).click()
    await expect(page.getByText('ADK runtime registry')).toBeVisible()
    await expect(page.getByText('A2A agent discovery')).toBeVisible()
    await expect(page.getByText('vera', { exact: true }).first()).toBeVisible()
    await expect(page.getByText('vera_support_agent').first()).toBeVisible()

    // 3. Knowledge Base + Editable SOP Playbooks
    await page.goto(`${DESK_URL}/desk/knowledge`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Knowledge Base' })).toBeVisible()
    await page.getByRole('button', { name: /SOP Playbooks/ }).click()
    await expect(page.getByText('Editable Workspace SOP Playbooks')).toBeVisible()

    // 4. Settings -> Declarative Agent Profiles (Zero Code/Shell Sandbox Boundary)
    await page.goto(`${DESK_URL}/desk/settings`, { waitUntil: 'networkidle' })
    await page.getByRole('button', { name: 'Agent Profiles' }).click()
    await expect(page.getByText('Zero Code/Shell Sandbox Boundary')).toBeVisible()
    await expect(page.getByText('General Support Concierge')).toBeVisible()

    // 5. Eval Studio (Populated English dataset & zero stray Chinese)
    await page.goto(`${DESK_URL}/desk/evals`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Eval Studio' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Run Eval' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Add Case' })).toBeVisible()
    await expect(
      page.getByText(/en-policy-7day-return|taubench-retail-01|bitext-check-refund-policy-01/).first(),
    ).toBeVisible()

    // 6. Tickets & Metrics
    await page.goto(`${DESK_URL}/desk/tickets`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Tickets' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New Ticket' })).toBeVisible()

    await page.goto(`${DESK_URL}/desk/metrics`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Metrics & Auto-QA' })).toBeVisible()

    expect(errors).toEqual([])
  })
})
