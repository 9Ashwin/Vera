import { test, expect } from '@playwright/test'
import { DESK_URL, VISITOR_URL, attachErrorCollector, authenticateDeskPage } from './helpers'

test.describe('Mobile Responsive Viewports (390x844)', () => {
  test('renders Storefront, /embed, and Desk mobile navigation cleanly with zero horizontal overflow', async ({
    page,
    request,
  }) => {
    const collector = attachErrorCollector(page)

    const assertNoOverflow = async (label: string) => {
      const dims = await page.evaluate(() => ({
        scrollWidth: document.documentElement.scrollWidth,
        innerWidth: window.innerWidth,
      }))
      expect(dims.scrollWidth, `${label} horizontal overflow`).toBeLessThanOrEqual(dims.innerWidth + 1)
    }

    // 1. Mobile Storefront + floating support drawer toggle
    await page.goto(`${VISITOR_URL}/?lang=zh`, { waitUntil: 'networkidle' })
    await assertNoOverflow('Storefront mobile')
    await page.locator('button[aria-label="打开在线客服"]').click()
    await expect(page.getByPlaceholder(/输入问题、订单号/)).toBeVisible()
    await assertNoOverflow('Storefront mobile chat open')
    await page.locator('button[aria-label="收起客服挂件"]').first().click()

    // 2. Mobile frameless /embed
    await page.goto(`${VISITOR_URL}/embed?lang=zh`, { waitUntil: 'networkidle' })
    await expect(page.getByPlaceholder(/输入问题、订单号/)).toBeVisible()
    await assertNoOverflow('/embed mobile')

    // 3. Mobile Desk workbench + slide-over navigation drawer
    await authenticateDeskPage(page, request, 'default', 'zh')
    await page.goto(`${DESK_URL}/desk`, { waitUntil: 'networkidle' })
    await assertNoOverflow('Desk mobile workbench')

    const navMenuBtn = page.locator('button[aria-label="打开导航菜单"]')
    await expect(navMenuBtn).toBeVisible()
    await navMenuBtn.click()
    await expect(page.getByRole('link', { name: '工单' })).toBeVisible()

    collector.assertZeroErrors()
  })
})
