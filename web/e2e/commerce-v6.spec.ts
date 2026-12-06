import { test, expect } from '@playwright/test'
import { API_URL, DESK_URL, VISITOR_URL, attachErrorCollector, authenticateDeskPage } from './helpers'

test.describe('Milestone 006: Realistic Commerce Operations & Audited CRM PII', () => {
  test('renders 6-tab order picker, multi-parcel ORD-50001 snapshot, and split-parcel logistics card', async ({
    page,
  }) => {
    const collector = attachErrorCollector(page)

    await page.goto(`${VISITOR_URL}/embed?lang=zh`, { waitUntil: 'networkidle' })
    await expect(page.getByText(/林晓雨/)).toBeVisible()

    // Open Order Picker from VisitorComposer ("发订单")
    await page.getByRole('button', { name: '发订单' }).click()
    await expect(page.getByRole('heading', { name: '选择要咨询的订单' })).toBeVisible()

    // Verify 6-tab filter strip + live service hours hint
    await expect(page.getByRole('button', { name: '待发货/核验' })).toBeVisible()
    await expect(page.getByRole('button', { name: '可开票' })).toBeVisible()
    await expect(page.getByText(/人工客服在线时段/)).toBeVisible()

    // Verify ORD-50001 shows composite pay badge, split-parcel summary, and expandable frozen snapshot
    await expect(page.getByText('ORD-50001').first()).toBeVisible()
    await expect(page.getByText(/拆单 2 包裹/).first()).toBeVisible()
    await expect(page.getByText(/实付 ¥498/).first()).toBeVisible()

    const snapshotSummary = page.locator('summary', { hasText: '查看下单快照' }).first()
    await expect(snapshotSummary).toBeVisible()
    await snapshotSummary.click()
    await expect(page.getByText(/支持 7 天无理由退货/).first()).toBeVisible()

    // Close modal and query ORD-50001 multi-parcel shipping in live chat
    await page.getByRole('button', { name: '关闭' }).click()
    const composer = page.getByPlaceholder(/输入问题、订单号/)
    await composer.fill('帮我查一下拆单订单 ORD-50001 的两个包裹物流进度')
    await composer.press('Enter')

    await expect(page.getByText('SF500010001').first()).toBeVisible({ timeout: 20_000 })
    await expect(page.getByText('JD500010002').first()).toBeVisible()
    // Ensure live indicator settles (onComplete finished) and the scrollable feed remains pinned to bottom.
    await expect(page.getByText(/正在查询订单与政策|Checking orders & policy/)).toHaveCount(0, {
      timeout: 10_000,
    })
    await expect
      .poll(
        () =>
          page.evaluate(() => {
            const feed = document.querySelector('div.topbar-scroll-fade.overflow-y-auto')
            if (!feed || feed.scrollHeight <= feed.clientHeight) return 0
            return feed.scrollHeight - feed.scrollTop - feed.clientHeight
          }),
        { timeout: 3000 },
      )
      .toBeLessThanOrEqual(4)

    collector.assertZeroErrors()
  })

  test('confirms electronic invoice on ORD-10086 and enforces check-first guard on fulfillment_uncertain ORD-50002', async ({
    page,
    request,
  }) => {
    const collector = attachErrorCollector(page)

    // 1. Electronic invoice issuance confirmation card on ORD-10086
    await page.goto(`${VISITOR_URL}/embed?lang=zh`, { waitUntil: 'networkidle' })
    await expect(page.getByText(/林晓雨/)).toBeVisible()

    const composer = page.getByPlaceholder(/输入问题、订单号/)
    await composer.fill('帮我给订单 ORD-10086 开具个人电子普通发票')
    await composer.press('Enter')

    const confirmBtn = page.getByRole('button', { name: '确认申请' })
    await expect(confirmBtn).toBeVisible({ timeout: 20_000 })
    await confirmBtn.click()
    await expect(page.getByText(/售后审核已通过|已通过/).first()).toBeVisible()

    // 2. Check-first guard on ORD-50002 (fulfillment_uncertain): must forbid auto-refund & instruct NOT to pay again
    const tokRes = await request.post(`${API_URL}/api/v1/visitor/token`, {
      data: {
        workspace_slug: 'default',
        external_id: 'buyer-bob',
        display_name: '陈志明 (普通买家)',
      },
    })
    expect(tokRes.ok()).toBeTruthy()
    const { token: bobToken } = await tokRes.json()

    const convRes = await request.post(`${API_URL}/api/v1/visitor/conversations`, {
      headers: { Authorization: `Bearer ${bobToken}` },
      data: { channel_kind: 'web' },
    })
    expect(convRes.ok()).toBeTruthy()
    const bobConv = await convRes.json()

    const sseRes = await request.post(`${API_URL}/api/v1/visitor/conversations/${bobConv.id}/messages`, {
      headers: { Authorization: `Bearer ${bobToken}` },
      data: { content: '订单 ORD-50002 扣款成功没收到出库通知，帮我退款重买' },
    })
    expect(sseRes.ok()).toBeTruthy()
    const sseBody = await sseRes.text()
    expect(sseBody).toContain('请勿重复付款')

    // Ensure no approval/confirmation record was created for blocked fulfillment_uncertain refund
    const appsRes = await request.get(`${API_URL}/api/v1/visitor/conversations/${bobConv.id}/approvals`, {
      headers: { Authorization: `Bearer ${bobToken}` },
    })
    expect(appsRes.ok()).toBeTruthy()
    const appsBody = await appsRes.json()
    const list = Array.isArray(appsBody) ? appsBody : appsBody.approvals ?? []
    expect(list).toHaveLength(0)

    collector.assertZeroErrors()
  })

  test('masks buyer phone and shipping address in Desk CRM by default and audits 60s PII reveal', async ({
    page,
    request,
  }) => {
    const collector = attachErrorCollector(page)

    // Seed an active buyer-alice conversation via visitor API so Desk Workbench always has her thread
    const vTokRes = await request.post(`${API_URL}/api/v1/visitor/token`, {
      data: {
        workspace_slug: 'default',
        external_id: 'buyer-alice',
        display_name: '林晓雨 (VIP买家)',
      },
    })
    expect(vTokRes.ok()).toBeTruthy()
    const { token: vTok } = await vTokRes.json()

    const convRes = await request.post(`${API_URL}/api/v1/visitor/conversations`, {
      headers: { Authorization: `Bearer ${vTok}` },
      data: { channel_kind: 'web' },
    })
    expect(convRes.ok()).toBeTruthy()
    const conv = await convRes.json()

    const msgRes = await request.post(`${API_URL}/api/v1/visitor/conversations/${conv.id}/messages`, {
      headers: { Authorization: `Bearer ${vTok}` },
      data: { content: '帮我查一下订单 ORD-10086 状态' },
    })
    expect(msgRes.ok()).toBeTruthy()

    // Log in to Operator Desk and inspect this conversation's right-hand CRM drawer
    const deskAuth = await authenticateDeskPage(page, request, 'default', 'zh')
    await page.goto(`${DESK_URL}/desk?conversation=${conv.id}`, { waitUntil: 'networkidle' })

    // Default state: phone & detailed street address are masked; plaintext secrets are absent
    await expect(page.getByText('138****5678')).toBeVisible()
    await expect(page.getByText(/上海市浦东新区\*\*\*\*/).first()).toBeVisible()
    await expect(page.getByText('13812345678')).toHaveCount(0)
    await expect(page.getByText('张江高科园区 88 号 3 栋 1204 室')).toHaveCount(0)

    // Click "查看明文" for buyer phone and assert audited reveal API contract
    const revealPromise = page.waitForResponse(
      (res) =>
        res.url().includes(`/api/v1/desk/conversations/${conv.id}/crm/reveal`) &&
        res.request().method() === 'POST',
    )
    await page.getByRole('button', { name: '查看明文' }).first().click()
    const revealRes = await revealPromise
    expect(revealRes.status()).toBe(200)
    const revealJson = await revealRes.json()
    expect(revealJson.field).toBe('phone')
    expect(revealJson.value).toBe('13812345678')
    expect(revealJson.expires_in_seconds).toBe(60)
    await expect(page.getByText('13812345678')).toBeVisible()

    // Verify audit_logs contains crm.pii_revealed entry WITHOUT leaking plaintext PII into payload
    const auditRes = await request.get(`${API_URL}/api/v1/desk/audit-logs?limit=20`, {
      headers: { Authorization: `Bearer ${deskAuth.access_token}` },
    })
    expect(auditRes.ok()).toBeTruthy()
    const auditData = await auditRes.json()
    const piiEvent = (auditData.audit_logs ?? []).find(
      (row: { action?: string }) => row.action === 'crm.pii_revealed',
    )
    expect(piiEvent).toBeTruthy()
    expect(JSON.stringify(piiEvent)).not.toContain('13812345678')

    collector.assertZeroErrors()
  })

  test('launches 60s guided showcase scenario from fresh guest storefront and streams split-parcel card', async ({
    page,
  }) => {
    const collector = attachErrorCollector(page)

    await page.goto(`${VISITOR_URL}/?lang=zh`, { waitUntil: 'networkidle' })
    const showcaseCard = page.locator('[data-testid="showcase-card-01"]')
    await expect(showcaseCard).toBeVisible()
    await showcaseCard.click()

    await expect(page.getByText(/林晓雨/).first()).toBeVisible({ timeout: 15_000 })
    await expect(page.getByText('SF500010001').first()).toBeVisible({ timeout: 20_000 })
    await expect(page.getByText('JD500010002').first()).toBeVisible()
    // Ensure live indicator settles (onComplete finished) and the scrollable feed remains pinned to bottom.
    await expect(page.getByText(/正在查询订单与政策|Checking orders & policy/)).toHaveCount(0, {
      timeout: 10_000,
    })
    await expect
      .poll(
        () =>
          page.evaluate(() => {
            const feed = document.querySelector('div.topbar-scroll-fade.overflow-y-auto')
            if (!feed || feed.scrollHeight <= feed.clientHeight) return 0
            return feed.scrollHeight - feed.scrollTop - feed.clientHeight
          }),
        { timeout: 3000 },
      )
      .toBeLessThanOrEqual(4)

    collector.assertZeroErrors()
  })
})
