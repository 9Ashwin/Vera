import { test, expect } from '@playwright/test'
import { DESK_URL, attachErrorCollector, authenticateDeskPage } from './helpers'

test.describe('Operator Desk Full Admin Navigation (EN & ZH)', () => {
  test('walks every English Global Store Desk route with SOP Playbooks, ADK/A2A, Agent Profiles, Auto-QA, and zero errors', async ({
    page,
    request,
  }) => {
    const collector = attachErrorCollector(page)

    await authenticateDeskPage(page, request, 'global-flagship', 'en')

    // 1. Workbench
    await page.goto(`${DESK_URL}/desk`, { waitUntil: 'networkidle' })
    await expect(page.getByText('Conversations').first()).toBeVisible()

    // 2. Approvals
    await page.goto(`${DESK_URL}/desk/approvals`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Approvals' })).toBeVisible()

    // 3. Tickets
    await page.goto(`${DESK_URL}/desk/tickets`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Tickets' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'New Ticket' })).toBeVisible()

    // 4. Knowledge Base & auto-upgraded SOP Playbooks
    await page.goto(`${DESK_URL}/desk/knowledge`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Knowledge Base' })).toBeVisible()
    await page.getByRole('button', { name: /SOP Playbooks/ }).click()
    await expect(page.getByText('Editable Workspace SOP Playbooks')).toBeVisible()
    await expect(page.getByText('return-refund').first()).toBeVisible()
    await expect(page.getByText('product-recommendation').first()).toBeVisible()
    await expect(page.getByText('invoice').first()).toBeVisible()

    // 5. Eval Studio
    await page.goto(`${DESK_URL}/desk/evals`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Eval Studio' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Run Eval' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Add Case' })).toBeVisible()
    await expect(
      page.getByText(/en-policy-7day-return|taubench-retail-01|bitext-check-refund-policy-01|abcd-product-defect-01/).first(),
    ).toBeVisible()

    // 6. Metrics & Auto-QA tab
    await page.goto(`${DESK_URL}/desk/metrics`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Metrics & Auto-QA' })).toBeVisible()
    await page.getByRole('button', { name: /Auto-QA/ }).click()
    await expect(page.getByText('Inspected Chats')).toBeVisible()

    // 7. Runtime & Channels (Models, Channel outbox, ADK & A2A)
    await page.goto(`${DESK_URL}/desk/runtime`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: 'Runtime & Channels' })).toBeVisible()
    await expect(page.getByText('Active routing tiers')).toBeVisible()
    await expect(page.getByText('Curated model catalog')).toBeVisible()

    await page.getByRole('tab', { name: 'Channel outbox' }).click()
    await expect(page.getByText('Durable channel outbox')).toBeVisible()

    await page.getByRole('tab', { name: 'ADK & A2A' }).click()
    await expect(page.getByText('ADK runtime registry')).toBeVisible()
    await expect(page.getByText('A2A agent discovery')).toBeVisible()
    await expect(page.getByText('vera_support_agent').first()).toBeVisible()

    // 8. Settings -> Agent Profiles
    await page.goto(`${DESK_URL}/desk/settings`, { waitUntil: 'networkidle' })
    await page.getByRole('button', { name: 'Agent Profiles' }).click()
    await expect(page.getByText('Zero Code/Shell Sandbox Boundary')).toBeVisible()
    await expect(page.getByText('General Support Concierge')).toBeVisible()

    collector.assertZeroErrors()
  })

  test('renders default Chinese workspace Desk routes cleanly', async ({ page, request }) => {
    const collector = attachErrorCollector(page)

    await authenticateDeskPage(page, request, 'default', 'zh')

    await page.goto(`${DESK_URL}/desk`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: '会话' })).toBeVisible()

    await page.goto(`${DESK_URL}/desk/knowledge`, { waitUntil: 'networkidle' })
    await page.getByRole('button', { name: /服务流程/ }).click()
    await expect(page.getByText('return-refund').first()).toBeVisible()
    await expect(page.getByText('product-recommendation').first()).toBeVisible()

    await page.goto(`${DESK_URL}/desk/evals`, { waitUntil: 'networkidle' })
    await expect(page.getByRole('heading', { name: '服务质量评测' })).toBeVisible()

    collector.assertZeroErrors()
  })
})

for (const [workspace, locale, label, configure, save] of [
  ['default', 'zh', '七鱼桥接（实验性）', '配置凭据', '保存渠道配置'],
  ['global-flagship', 'en', 'Qiyu bridge (experimental)', 'Configure IM', 'Save Config'],
] as const) {
  test(`configures the experimental Qiyu bridge in ${locale}`, async ({ page, request }) => {
    const collector = attachErrorCollector(page)
    await authenticateDeskPage(page, request, workspace, locale)
    await page.goto(`${DESK_URL}/desk/settings?tab=channels`, { waitUntil: 'networkidle' })
    const form = page.locator('form').filter({ has: page.locator('option[value="qiyu"]') })
    await form.locator('select').selectOption({ label })
    const name = `Bridge ${locale} ${Date.now()}`
    await form.locator('input').fill(name)
    await form.locator('button[type="submit"]').click()
    const row = page.locator('div.p-3\\.5').filter({ hasText: name })
    await row.getByRole('button', { name: configure }).click()
    const submit = row.getByRole('button', { name: save })
    await expect(submit).toBeDisabled()
    await row.getByLabel('Verification Token').fill('mock-token')
    await submit.click()
    await expect(submit).toBeHidden()
    await page.reload({ waitUntil: 'networkidle' })
    await row.getByRole('button', { name: configure }).click()
    await expect(row.getByLabel('Verification Token')).toHaveValue('mock-token')
    collector.assertZeroErrors()
  })
}
