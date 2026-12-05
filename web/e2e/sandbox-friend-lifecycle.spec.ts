import { test, expect } from '@playwright/test'
import { API_URL, DESK_URL, attachErrorCollector, loginDeskAPI } from './helpers'

test.describe('Sandbox Friend Full-Lifecycle Experience & Tenant Isolation', () => {
  test('links Desk Sandbox to Storefront with isolated session key, completes human handoff roundtrip, and isolates from default workspace', async ({
    browser,
    request,
  }) => {
    const deskContext = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    const visitorContext = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    const deskPage = await deskContext.newPage()
    const visitorPage = await visitorContext.newPage()

    const deskCollector = attachErrorCollector(deskPage)
    const visitorCollector = attachErrorCollector(visitorPage)

    try {
      // 1. Friend launches an isolated sandbox from Desk login page.
      await deskPage.goto(`${DESK_URL}/desk/login`, { waitUntil: 'networkidle' })
      await deskPage.getByRole('button', { name: /一键创建独立体验空间|Launch Isolated Sandbox/ }).click()
      await deskPage.waitForURL(/\/desk/, { timeout: 20_000 })

      // Dismiss Onboarding Wizard if automatically shown for the new sandbox.
      const skipTourBtn = deskPage.locator('button[aria-label="暂时跳过"], button[aria-label="Skip for now"]')
      if (await skipTourBtn.isVisible({ timeout: 3_000 }).catch(() => false)) {
        await skipTourBtn.click()
      }

      // 2. Verify Sandbox Banner link carries `?workspace=sandbox-*`.
      const sandboxLink = deskPage.getByRole('link', { name: /打开沙盒访客端|Open Sandbox Storefront/ })
      await expect(sandboxLink).toBeVisible()
      const href = await sandboxLink.getAttribute('href')
      expect(href).toBeTruthy()
      const linkedUrl = new URL(href!, DESK_URL)
      const sandboxSlug = linkedUrl.searchParams.get('workspace') || ''
      expect(sandboxSlug).toMatch(/^sandbox-/)

      // 3. Open linked Storefront URL in visitor context and verify sandbox topbar badge.
      await visitorPage.goto(linkedUrl.toString(), { waitUntil: 'networkidle' })
      await expect(visitorPage.getByText(new RegExp(`(独立沙盒|Sandbox) · ${sandboxSlug}`))).toBeVisible()

      // 4. Seed default localStorage first to assert workspace-scoped key prevents cross-workspace bleed.
      await visitorPage.evaluate(() => {
        localStorage.setItem('vera:storefront:session:v2:default', JSON.stringify({ token: 'stale-default' }))
      })
      await visitorPage.getByRole('button', { name: /登录 \/ 注册|Sign in/ }).click()
      await visitorPage.getByRole('button', { name: /一键生成朋友体验账号|One-Click Friend Account/ }).click()
      const credsBanner = visitorPage.getByText(/friend_[a-z0-9]+/i).first()
      await expect(credsBanner).toBeVisible()
      const bannerText = await credsBanner.innerText()
      const handleMatch = bannerText.match(/friend_[a-z0-9]+/i)
      expect(handleMatch).toBeTruthy()
      const friendHandle = handleMatch![0]

      const storageState = await visitorPage.evaluate((slug) => {
        return {
          sandboxVal: localStorage.getItem(`vera:storefront:session:v2:${slug}`),
          defaultVal: localStorage.getItem('vera:storefront:session:v2:default'),
        }
      }, sandboxSlug)
      expect(storageState.sandboxVal).toContain(friendHandle)
      expect(storageState.defaultVal).toContain('stale-default')

      // 5. Friend opens chat widget and triggers human handoff via mock LLM escalate_to_human.
      await visitorPage
        .locator('button[aria-label="打开在线客服"], button[aria-label="Open customer support chat"]')
        .click()
      const visitorComposer = visitorPage.getByPlaceholder(/输入问题、订单号|Ask a question/)
      await expect(visitorComposer).toBeVisible()
      await visitorComposer.fill('转人工客服，沙盒全链路联调测试')
      await visitorComposer.press('Enter')

      await expect(
        visitorPage
          .getByText(/已为您转接人工坐席|已为您转接人工客服专员|transferred your request/)
          .first(),
      ).toBeVisible({
        timeout: 20_000,
      })

      // 6. Back in Sandbox Desk, pick up the new conversation, take over, and send an operator reply.
      await deskPage.goto(`${DESK_URL}/desk`, { waitUntil: 'networkidle' })
      const convRow = deskPage.locator('button', { hasText: /体验用户|friend_/ }).first()
      await expect(convRow).toBeVisible({ timeout: 20_000 })
      await convRow.click()

      const claimBtn = deskPage.getByRole('button', { name: /立即接入|接管会话|Accept Now|Take Over/ }).first()
      if (await claimBtn.isVisible({ timeout: 3_000 }).catch(() => false)) {
        await claimBtn.click()
      }

      const deskComposer = deskPage.getByPlaceholder(/回复访客|Reply to visitor/)
      await expect(deskComposer).toBeVisible()
      const operatorReply = `沙盒坐席已收到（${sandboxSlug}），正在为您跟进`
      await deskComposer.fill(operatorReply)
      await deskPage.locator('button[aria-label="公开回复"], button[aria-label="Public Reply"]').click()

      // 7. Visitor storefront chat widget displays the operator's reply live.
      await expect(visitorPage.getByText(operatorReply)).toBeVisible({ timeout: 20_000 })

      // 8. Tenant isolation check: default workspace must NOT contain the sandbox visitor's conversation.
      const defaultAdmin = await loginDeskAPI(request, 'admin@vera.local', 'vera-admin-123', 'default')
      const defaultConvsRes = await request.get(`${API_URL}/api/v1/desk/conversations?limit=50`, {
        headers: { Authorization: `Bearer ${defaultAdmin.access_token}` },
      })
      expect(defaultConvsRes.ok()).toBeTruthy()
      const defaultConvs = await defaultConvsRes.json()
      const leaked = (defaultConvs.conversations ?? []).some(
        (c: { visitor_external_id?: string }) => c.visitor_external_id === friendHandle,
      )
      expect(leaked).toBe(false)

      deskCollector.assertZeroErrors()
      visitorCollector.assertZeroErrors()
    } finally {
      await deskContext.close()
      await visitorContext.close()
    }
  })
})
