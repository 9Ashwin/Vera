import { test, expect } from '@playwright/test'
import { API_URL, VISITOR_URL, attachErrorCollector } from './helpers'

test.describe('Storefront, /embed Chat, Tool Approval Cards & SSE Resume', () => {
  test('registers a quick friend account, places a storefront order, and lists it under My Orders', async ({
    page,
  }) => {
    const collector = attachErrorCollector(page)

    await page.goto(`${VISITOR_URL}/?lang=zh`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('tab', { name: '商品馆' })).toBeVisible()
    await expect(page.getByRole('button', { name: '立即购买' }).first()).toBeVisible()

    // Register via the One-Click Friend Account flow inside StorefrontAuthModal.
    await page.getByRole('button', { name: '登录 / 注册' }).click()
    await page.getByRole('button', { name: '一键生成朋友体验账号' }).click()
    await expect(page.getByText(/friend_/).first()).toBeVisible()

    // Buy the first catalog product and complete simulated checkout.
    await page.getByRole('button', { name: '立即购买' }).first().click()
    await expect(page.getByRole('button', { name: '确认下单（模拟支付）' })).toBeVisible()
    await page.getByRole('button', { name: '确认下单（模拟支付）' }).click()

    await expect(page.getByRole('heading', { name: '下单成功（模拟支付已完成）' })).toBeVisible()
    const orderBadge = page.locator('span.font-mono', { hasText: /ORD-[A-Z0-9-]+/ }).first()
    await expect(orderBadge).toBeVisible()
    const createdOrderId = (await orderBadge.innerText()).trim()

    // Navigate to My Orders and verify the newly created SF-* order renders.
    await page.getByRole('button', { name: /前往我的订单/ }).click()
    await expect(page.getByRole('heading', { name: '我的订单' })).toBeVisible()
    await expect(page.getByText(createdOrderId)).toBeVisible()

    collector.assertZeroErrors()
  })

  test('executes mock LLM create_refund in /embed, renders OrderCard & Confirmation Card, and buyer confirms', async ({
    page,
  }) => {
    const collector = attachErrorCollector(page)

    await page.goto(`${VISITOR_URL}/embed?lang=zh`, { waitUntil: 'networkidle' })
    await expect(page.getByText(/林晓雨/)).toBeVisible()

    const composer = page.getByPlaceholder(/输入问题、订单号/)
    await expect(composer).toBeVisible()
    // Turn 1: ambiguous refund intent emits clickable candidate OrderCards + short 1-sentence disambiguation.
    await composer.fill('你好，我前几天买的东西不想要了，帮我退了吧。')
    await composer.press('Enter')

    await expect(page.getByText('请问您要退下方哪一笔订单？直接点选对应卡片或回复订单号即可。')).toBeVisible({
      timeout: 20_000,
    })
    await expect(page.getByText('已超7天无理由')).toBeVisible()
    await expect(page.getByRole('button', { name: /ORD-10086.*选择此订单/ })).toBeVisible()
    await expect(page.getByRole('button', { name: /ORD-10087.*选择此订单/ })).toBeVisible()
    await expect(page.getByRole('button', { name: /ORD-30001.*选择此订单/ })).toBeVisible()
    await expect(page.getByText(/参考来源|Sources/)).toHaveCount(0)

    // Click ORD-10086 OrderCard directly -> triggers create_refund + interactive buyer Confirmation Card.
    await page.getByRole('button', { name: /ORD-10086.*选择此订单/ }).click()
    const confirmBtn = page.getByRole('button', { name: '确认申请' })
    await expect(confirmBtn).toBeVisible({ timeout: 20_000 })
    await expect(page.getByText(/参考来源|Sources/)).toHaveCount(0)

    await confirmBtn.click()
    await expect(page.getByText(/售后审核已通过|已通过/).first()).toBeVisible()

    collector.assertZeroErrors()
  })

  test('renders frameless /embed English Global Store and replays SSE events via Redis stream resume API', async ({
    page,
    request,
  }) => {
    const collector = attachErrorCollector(page)

    await page.goto(`${VISITOR_URL}/embed?workspace=global-flagship&lang=en`, { waitUntil: 'networkidle' })
    await expect(page.getByPlaceholder(/Ask a question/)).toBeVisible()
    await expect(page.getByRole('tab', { name: /Catalog|Storefront/ })).toHaveCount(0)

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

    const msgRes = await request.post(`${API_URL}/api/v1/visitor/conversations/${conv.id}/messages`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { content: 'Transfer me to a human support agent right now' },
    })
    expect(msgRes.ok()).toBeTruthy()
    const runID = msgRes.headers()['x-vera-run-id']
    expect(runID).toBeTruthy()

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

    collector.assertZeroErrors()
  })
})
