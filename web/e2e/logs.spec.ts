import { expect, test, type Page } from '@playwright/test'

/** Open the shop project, select the web service and switch to its Logs tab. */
async function reachLogs(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Projects' }).click()
  await page.getByRole('link', { name: /shop/i }).click()
  await expect(page.getByTestId('project-canvas')).toBeVisible()
  await page.getByText('web', { exact: true }).first().click()
  const panel = page.getByRole('complementary', { name: /web panel/i })
  await expect(panel).toBeVisible()
  await panel.getByRole('tab', { name: 'Logs' }).click()
  await expect(panel.getByRole('tab', { name: 'Logs' })).toHaveAttribute('data-state', 'active')
  return panel
}

test.describe('service logs (VITE_MOCK=1)', () => {
  test('live viewer shows timestamped, streamed lines and can pause', async ({ page }) => {
    const panel = await reachLogs(page)
    const viewer = panel.getByRole('log', { name: 'Application logs' })
    await expect(viewer).toBeVisible()

    const lines = viewer.locator('[data-testid="log-line"]')
    await expect(lines.first()).toBeVisible()
    await expect(lines.first()).toContainText(/\d{2}:\d{2}:\d{2}\.\d{3}/)
    await expect(viewer.getByText('stdout').first()).toBeVisible()
    await expect(panel.getByText('Archive retained for 30 days', { exact: false })).toBeVisible()
    await expect(panel.getByText('Live · following')).toBeVisible()

    // Live follow keeps appending lines.
    const initial = await lines.count()
    await expect.poll(async () => lines.count(), { timeout: 10_000 }).toBeGreaterThan(initial)

    await panel.getByRole('button', { name: 'Pause log follow' }).click()
    await expect(panel.getByText('Live · paused')).toBeVisible()
    await expect(panel.getByRole('button', { name: 'Follow logs' })).toBeVisible()
  })

  test('replays a past deployment and searches the archive with highlighting', async ({ page }) => {
    const panel = await reachLogs(page)
    const deployment = panel.getByLabel('Deployment', { exact: true })

    const past = deployment.locator('option[value="dep_web_2"]')
    await expect(past).toContainText(/c04f7e2/)
    await deployment.selectOption('dep_web_2')
    await expect(deployment).toHaveValue('dep_web_2')

    // Historical replay is a snapshot of the retained archive.
    await expect(panel.getByText(/Snapshot/)).toBeVisible()
    const replay = panel.getByRole('log', { name: 'Application logs' })
    await expect(replay.locator('[data-testid="log-line"]').first()).toBeVisible()
    await expect(replay.locator('[data-testid="log-line"]').first()).toContainText(/\d{2}:\d{2}:\d{2}\.\d{3}/)
    await expect(replay.locator('[data-severity="warning"]').first()).toBeVisible()
    await expect(replay.locator('[data-severity="error"]').first()).toBeVisible()

    // Search the selected deployment and highlight matches.
    await panel.getByLabel('Search logs').fill('cart')
    await panel.getByRole('button', { name: 'Search' }).click()
    await expect(panel.getByTestId('log-result-count')).toHaveText(/[1-9]\d* results?/)
    const results = panel.getByRole('log', { name: 'Search results' })
    await expect(results.locator('mark').first()).toBeVisible()
    await expect(results.locator('mark').first()).toHaveText(/cart/i)

    // A query with no matches explains the empty state.
    await panel.getByLabel('Search logs').fill('no-such-line-xyz')
    await panel.getByRole('button', { name: 'Search' }).click()
    await expect(panel.getByText(/No matches for/)).toBeVisible()

    // And there is a way back to live.
    await panel.getByRole('button', { name: 'Back to live logs' }).click()
    await expect(deployment).toHaveValue('live')
    await expect(panel.getByText('Live · following')).toBeVisible()
  })
})
