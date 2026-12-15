import { expect, test, type Page } from '@playwright/test'

/** Boot the mock dashboard, open the shop canvas and the web service Settings tab. */
async function openWebSleepSettings(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
  await expect(page.getByText('mock', { exact: true })).toBeVisible()

  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Projects' }).click()
  await expect(page.getByRole('heading', { name: 'Projects' })).toBeVisible({ timeout: 20_000 })
  await page.getByRole('link', { name: /shop/i }).click()
  await expect(page.getByTestId('project-canvas')).toBeVisible()

  await page.getByText('web', { exact: true }).first().click()
  const panel = page.getByRole('complementary', { name: /web panel/i })
  await expect(panel).toBeVisible()
  await panel.getByRole('tab', { name: 'Settings' }).click()

  const sleep = panel.getByTestId('sleep-section')
  await expect(sleep).toBeVisible()
  return { panel, sleep }
}

test.describe('sleeping apps (VITE_MOCK=1)', () => {
  test('enable sleep, sleep now, wake', async ({ page }) => {
    const { panel, sleep } = await openWebSleepSettings(page)

    // Policy form: off by default, idle window defaults to 15 minutes.
    const toggle = sleep.getByRole('switch', { name: 'Scale to zero when idle' })
    await expect(toggle).toHaveAttribute('aria-checked', 'false')
    const idle = sleep.getByRole('spinbutton', { name: 'Idle minutes' })
    await expect(idle).toHaveValue('15')

    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-checked', 'true')
    await idle.fill('30')
    const save = sleep.getByRole('button', { name: 'Save sleep settings' })
    await expect(save).toBeEnabled()
    await save.click()
    await expect(page.getByText('Settings saved')).toBeVisible()
    await expect(sleep.getByRole('status', { name: 'Sleep state' })).toContainText('Awake')

    // Sleep now: header badge, settings state and canvas card agree.
    await sleep.getByRole('button', { name: 'Sleep now' }).click()
    await expect(sleep.getByRole('status', { name: 'Sleep state' })).toContainText('Sleeping', { timeout: 15_000 })
    await expect(panel.getByRole('status', { name: 'Sleeping' })).toBeVisible()
    await expect(page.getByTestId('service-status-svc_web')).toContainText('sleeping')

    // Wake: everything returns to the awake state.
    await sleep.getByRole('button', { name: 'Wake' }).click()
    await expect(sleep.getByRole('status', { name: 'Sleep state' })).toContainText('Awake', { timeout: 15_000 })
    await expect(panel.getByRole('status', { name: 'Sleeping' })).toHaveCount(0)
    await expect(page.getByTestId('service-status-svc_web')).toContainText('2/2 running')
  })

  test('deployments tab wakes a sleeping app instead of starting it', async ({ page }) => {
    const { panel, sleep } = await openWebSleepSettings(page)
    await sleep.getByRole('switch', { name: 'Scale to zero when idle' }).click()
    await sleep.getByRole('button', { name: 'Save sleep settings' }).click()
    await expect(page.getByText('Settings saved')).toBeVisible()
    await sleep.getByRole('button', { name: 'Sleep now' }).click()
    await expect(panel.getByRole('status', { name: 'Sleeping' })).toBeVisible()

    await panel.getByRole('tab', { name: 'Deployments' }).click()
    // Sleep must not be treated as "stopped": Start becomes Wake and Stop is disabled.
    await expect(panel.getByRole('button', { name: 'Start app' })).toHaveCount(0)
    const wake = panel.getByRole('button', { name: 'Wake app' })
    await expect(wake).toBeVisible()
    await expect(panel.getByRole('button', { name: 'Stop app' })).toBeDisabled()

    await wake.click()
    await expect(page.getByTestId('service-status-svc_web')).toContainText('2/2 running', { timeout: 15_000 })
    await expect(panel.getByRole('status', { name: 'Sleeping' })).toHaveCount(0)
    await expect(panel.getByRole('button', { name: 'Start app' })).toBeVisible()
  })
})

test.describe('stopped apps (VITE_MOCK=1)', () => {
  test('stopped deployment is not shown as active or serving traffic', async ({ page }) => {
    const { panel } = await openWebSleepSettings(page)
    await panel.getByRole('tab', { name: 'Deployments' }).click()

    await panel.getByRole('button', { name: 'Stop app' }).click()
    await expect(page.getByTestId('service-status-svc_web')).toContainText('stopped', { timeout: 15_000 })
    await expect(panel.getByText('stopped', { exact: true })).toBeVisible()
    await expect(panel.getByText('current', { exact: true })).toHaveCount(0)
    await expect(panel.getByText('Serving traffic')).toHaveCount(0)
    await expect(panel.getByText('This app is stopped. Start it to serve traffic.')).toBeVisible()

    await panel.getByRole('button', { name: 'Start app' }).click()
    await expect(page.getByTestId('service-status-svc_web')).toContainText('2/2 running', { timeout: 15_000 })
    await expect(panel.getByText('Serving traffic')).toBeVisible()
    await expect(panel.getByText('current', { exact: true })).toBeVisible()
  })
})

test.describe('monitor and sleeping apps (VITE_MOCK=1)', () => {
  test('a sleeping app is labelled sleeping, not down', async ({ page }) => {
    const { sleep } = await openWebSleepSettings(page)
    await sleep.getByRole('switch', { name: 'Scale to zero when idle' }).click()
    await sleep.getByRole('button', { name: 'Save sleep settings' }).click()
    await expect(page.getByText('Settings saved')).toBeVisible()
    await sleep.getByRole('button', { name: 'Sleep now' }).click()
    await expect(sleep.getByRole('status', { name: 'Sleep state' })).toContainText('Sleeping')

    await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Monitor' }).click()
    const row = page.getByRole('row').filter({ hasText: 'web' }).first()
    await expect(row.getByText('sleeping')).toBeVisible()
    await expect(row.getByText('down', { exact: true })).toHaveCount(0)
  })
})
