import { expect, test, type Page } from '@playwright/test'

async function reachProjects(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Projects' }).click()
  await expect(page.getByRole('heading', { name: 'Projects' })).toBeVisible()
}

test.describe('project resource widget (VITE_MOCK=1)', () => {
  test('shows live usage per project and an idle state', async ({ page }) => {
    await reachProjects(page)

    const shop = page.locator('a[href$="/projects/prj_shop"]')
    await expect(shop.getByText('resources')).toBeVisible()
    await expect(shop.getByText('live · 60s')).toBeVisible()
    await expect(shop.getByText('20%')).toBeVisible()
    await expect(shop.getByText('4%')).toBeVisible()
    await expect(shop.locator('svg[data-sparkline]')).toHaveCount(2)

    const blog = page.locator('a[href$="/projects/prj_blog"]')
    await expect(blog.getByText('idle')).toBeVisible()

    // The card remains a single click target, so filtering still works.
    await page.getByLabel('Filter projects').fill('blog')
    await expect(page.locator('a[href$="/projects/prj_shop"]')).toHaveCount(0)
    await expect(blog).toBeVisible()
  })
})
