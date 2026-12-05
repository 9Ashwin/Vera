import { test, expect } from '@playwright/test'
import {
  API_URL,
  DESK_URL,
  attachErrorCollector,
  loginDeskAPI,
  provisionOperatorAPI,
} from './helpers'

test.describe('Desk Operator Role RBAC & Admin Route Guard', () => {
  test('restricts provisioned operator role from admin nav links, /desk/runtime UI, and admin APIs', async ({
    browser,
    request,
  }) => {
    const adminAuth = await loginDeskAPI(request, 'admin@vera.local', 'vera-admin-123', 'default')
    const suffix = Date.now().toString(36)
    const opEmail = `e2e-op-${suffix}@vera.local`
    const provisioned = await provisionOperatorAPI(request, adminAuth.access_token, {
      email: opEmail,
      name: `Support Agent ${suffix}`,
      role: 'operator',
    })
    expect(provisioned.initial_password).toBeTruthy()

    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } })
    const page = await context.newPage()
    const collector = attachErrorCollector(page)

    try {
      await page.goto(`${DESK_URL}/desk/login`, { waitUntil: 'networkidle' })
      await page.evaluate(() => localStorage.setItem('vera_locale', 'en'))
      await page.reload({ waitUntil: 'networkidle' })

      await page.locator('#vera-login-email').fill(opEmail)
      await page.locator('#vera-login-password').fill(provisioned.initial_password)
      await page.locator('button[type="submit"]').click()

      await page.waitForURL(/\/desk/, { timeout: 15_000 })
      await expect(page.getByText(/You are using an initial or reset password|初始或重置密码/)).toBeVisible()

      // Operational routes remain accessible; Admin-only links must be hidden in sidebar.
      await expect(page.locator('[data-tour="nav-inbox"]')).toBeVisible()
      await expect(page.locator('[data-tour="nav-tickets"]')).toBeVisible()
      await expect(page.locator('[data-tour="nav-approvals"]')).toBeVisible()
      await expect(page.locator('[data-tour="nav-knowledge"]')).toBeVisible()
      await expect(page.locator('[data-tour="nav-evals"]')).toHaveCount(0)
      await expect(page.locator('[data-tour="nav-runtime"]')).toHaveCount(0)

      // Direct navigation to admin-only /desk/runtime shows the restriction guard.
      await page.goto(`${DESK_URL}/desk/runtime`, { waitUntil: 'networkidle' })
      await expect(page.getByText('Platform Runtime is restricted to Admins')).toBeVisible()

      // Direct API calls to admin-only / owner-only endpoints must fail with 403 Forbidden.
      const opToken = await page.evaluate(() => localStorage.getItem('vera_token') || '')
      expect(opToken).toBeTruthy()
      const authHeaders = { Authorization: `Bearer ${opToken}` }
      const auditRes = await request.get(`${API_URL}/api/v1/desk/audit-logs`, { headers: authHeaders })
      expect(auditRes.status()).toBe(403)
      const inviteRes = await request.get(`${API_URL}/api/v1/desk/invitations`, { headers: authHeaders })
      expect(inviteRes.status()).toBe(403)
      const apiKeysRes = await request.get(`${API_URL}/api/v1/desk/api-keys`, { headers: authHeaders })
      expect(apiKeysRes.status()).toBe(403)

      collector.assertZeroErrors()
    } finally {
      await context.close()
    }
  })
})
