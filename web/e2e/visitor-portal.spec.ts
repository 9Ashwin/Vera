import { test, expect } from '@playwright/test'

const VISITOR_URL = process.env.VERA_VISITOR_URL || 'http://127.0.0.1:5173'
const API_URL = process.env.VERA_API_URL || 'http://127.0.0.1:8088'

test.describe('Customer Portal & Redis Stream Resume', () => {
  test('renders English Global Store H5 portal and Storefront Widget with zero console errors', async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', (e) => errors.push(e.message))
    page.on('console', (m) => {
      if (m.type() === 'error') errors.push(m.text())
    })

    await page.goto(`${VISITOR_URL}/?workspace=global-flagship&lang=en`, { waitUntil: 'networkidle' })
    await expect(page.getByText('Customer Portal')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Storefront Widget' })).toBeVisible()

    // Switch to Storefront Widget preview and verify launcher exists
    await page.getByRole('button', { name: 'Storefront Widget' }).click()
    await expect(page.getByText('Vera Flagship Digital Store')).toBeVisible()

    expect(errors).toEqual([])
  })

  test('streams a visitor turn and replays buffered events via Redis stream resume API', async ({ request }) => {
    const tokRes = await request.post(`${API_URL}/api/v1/visitor/token`, {
      data: {
        workspace_slug: 'global-flagship',
        external_id: 'buyer-e2e-stream-resume',
        display_name: 'E2E Stream Visitor',
      },
    })
    expect(tokRes.ok()).toBeTruthy()
    const { token } = await tokRes.json()

    const convRes = await request.post(`${API_URL}/api/v1/visitor/conversations`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { channel_kind: 'web' },
    })
    expect(convRes.ok()).toBeTruthy()
    const conv = await convRes.json()

    // Trigger deterministic handoff turn (fast, no LLM latency dependency)
    const msgRes = await request.post(`${API_URL}/api/v1/visitor/conversations/${conv.id}/messages`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { content: 'Transfer me to a human support agent right now' },
    })
    expect(msgRes.ok()).toBeTruthy()
    const runID = msgRes.headers()['x-vera-run-id']
    expect(runID).toBeTruthy()

    // Replay buffered SSE events from offset=0 via Redis StreamBuffer
    const resumeRes = await request.get(
      `${API_URL}/api/v1/visitor/conversations/${conv.id}/stream/resume?run_id=${encodeURIComponent(runID)}&offset=0`,
      { headers: { Authorization: `Bearer ${token}` } },
    )
    expect(resumeRes.ok()).toBeTruthy()
    const replay = await resumeRes.json()
    expect(replay.run_id).toBe(runID)
    expect(replay.active).toBe(false)
    expect(Array.isArray(replay.events)).toBeTruthy()
    expect(replay.events.length).toBeGreaterThanOrEqual(2)
    expect(replay.events.some((e: { type?: string }) => e.type === 'RUN_FINISHED')).toBeTruthy()
  })
})
