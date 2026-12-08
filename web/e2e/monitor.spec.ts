import { expect, test, type Page } from '@playwright/test'

async function reachMonitor(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Monitor' }).click()
  await expect(page.getByRole('heading', { name: 'Monitor' })).toBeVisible()
}

function appRows(page: Page) {
  return page.getByRole('table', { name: 'App resource usage' }).locator('tbody tr')
}

test.describe('monitor (VITE_MOCK=1)', () => {
  test('shows overall cluster resources and every app', async ({ page }) => {
    await reachMonitor(page)

    await expect(page.getByText('Cluster CPU', { exact: true })).toBeVisible()
    await expect(page.getByText('Workloads', { exact: true })).toBeVisible()
    await expect(page.getByText('6/7')).toBeVisible()
    await expect(page.getByText('5 apps · 2/3 nodes online')).toBeVisible()

    const rows = appRows(page)
    await expect(rows).toHaveCount(5)
    // Default sort is CPU descending: web has the most usage in mock mode.
    await expect(rows.first()).toContainText('web')
    const appTable = page.getByRole('table', { name: 'App resource usage' })
    await expect(appTable.getByRole('columnheader', { name: 'CPU' })).toHaveAttribute('aria-sort', 'descending')

    const daemons = page.getByRole('table', { name: 'aetherixd process usage' })
    await expect(daemons.locator('tbody tr')).toHaveCount(3)
    await expect(daemons).toContainText('node-1')
    await expect(daemons).toContainText('31m')
    await expect(daemons).toContainText('38m')
    await expect(page.getByText('2 of 3 nodes reporting')).toBeVisible()
  })

  test('sorts by memory and network', async ({ page }) => {
    await reachMonitor(page)
    const rows = appRows(page)
    const appTable = page.getByRole('table', { name: 'App resource usage' })

    await page.getByRole('button', { name: 'Memory' }).click()
    await expect(appTable.getByRole('columnheader', { name: 'Memory' })).toHaveAttribute('aria-sort', 'descending')
    await expect(rows.first()).toContainText('web')
    await expect(rows.nth(1)).toContainText('worker')

    await page.getByRole('button', { name: 'Network' }).click()
    await expect(appTable.getByRole('columnheader', { name: 'Network' })).toHaveAttribute('aria-sort', 'descending')
    await expect(rows.first()).toContainText('api')

    await page.getByRole('button', { name: 'Network' }).click()
    await expect(appTable.getByRole('columnheader', { name: 'Network' })).toHaveAttribute('aria-sort', 'ascending')
    await expect(rows.first()).toContainText('postgres')
  })

  test('filters apps by node and project', async ({ page }) => {
    await reachMonitor(page)
    const rows = appRows(page)
    const daemons = page.getByRole('table', { name: 'aetherixd process usage' })

    await page.getByRole('combobox', { name: 'Filter by node' }).selectOption({ label: 'node-3 (down)' })
    await expect(rows).toHaveCount(1)
    await expect(rows.first()).toContainText('postgres')
    await expect(page.getByText('1 of 5 apps')).toBeVisible()
    await expect(daemons.locator('tbody tr')).toHaveCount(1)
    await expect(daemons).toContainText('node-3')

    await page.getByRole('button', { name: 'Clear' }).click()
    await expect(rows).toHaveCount(5)
    await expect(daemons.locator('tbody tr')).toHaveCount(3)

    await page.getByRole('combobox', { name: 'Filter by project' }).selectOption({ label: 'blog' })
    await expect(page.getByText('No apps match these filters')).toBeVisible()

    await page.getByRole('combobox', { name: 'Filter by project' }).selectOption({ label: 'shop' })
    await expect(rows).toHaveCount(5)
    await page.getByRole('textbox', { name: 'Search apps' }).fill('api')
    await expect(rows).toHaveCount(1)
    await expect(rows.first()).toContainText('api')
  })
})
