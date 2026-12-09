import { expect, test, type Page } from '@playwright/test'

/** Mock transport answers Me without a token, so the app boots already authed. */
async function reachDashboard(page: Page) {
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
  await expect(page.getByText('mock', { exact: true })).toBeVisible()
}

async function reachProjects(page: Page) {
  await reachDashboard(page)
  await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Projects' }).click()
  await expect(page.getByRole('heading', { name: 'Projects' })).toBeVisible({ timeout: 20_000 })
}

async function loginViaForm(page: Page) {
  await reachDashboard(page)
  await page.getByRole('button', { name: 'Sign out' }).click()
  await expect(page.getByRole('heading', { name: 'Sign in' })).toBeVisible()
  await page.locator('input[type="email"]').fill('admin@example.com')
  await page.locator('input[type="password"]').fill('demo')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible({ timeout: 20_000 })
}

test.describe('dashboard (VITE_MOCK=1)', () => {
  test('login lands on dashboard overview', async ({ page }) => {
    await loginViaForm(page)
    await expect(page.getByRole('heading', { name: 'Machines' })).toBeVisible()
    await expect(page.getByRole('link', { name: /shop/i }).first()).toBeVisible()
    await expect(page.getByRole('link', { name: /blog/i }).first()).toBeVisible()
  })

  test('project canvas and service panel tabs', async ({ page }) => {
    await reachProjects(page)
    await page.getByRole('link', { name: /shop/i }).click()
    await expect(page.getByTestId('project-canvas')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'shop' })).toBeVisible()

    // Open the web service node on the canvas.
    await page.getByText('web', { exact: true }).first().click()
    const panel = page.getByRole('complementary', { name: /web panel/i })
    await expect(panel).toBeVisible()
    await expect(panel.getByRole('heading', { name: 'web' })).toBeVisible()

    await panel.getByRole('tab', { name: 'Variables' }).click()
    await expect(panel.getByRole('tab', { name: 'Variables' })).toHaveAttribute('data-state', 'active')
    await panel.getByRole('tab', { name: 'Settings' }).click()
    await expect(panel.getByRole('tab', { name: 'Settings' })).toHaveAttribute('data-state', 'active')
    await panel.getByRole('tab', { name: 'Deployments' }).click()
    await expect(panel.getByRole('tab', { name: 'Deployments' })).toHaveAttribute('data-state', 'active')

    await panel.getByRole('button', { name: 'Close panel' }).click()
    await expect(panel).toHaveCount(0)
  })

  test('edit project renames and updates description', async ({ page }) => {
    await reachProjects(page)
    await page.getByRole('link', { name: /shop/i }).click()
    await expect(page.getByRole('heading', { name: 'shop' })).toBeVisible()
    await page.getByRole('button', { name: 'Edit project' }).click()
    const dialog = page.getByRole('dialog', { name: 'Edit project' })
    await expect(dialog).toBeVisible()
    await dialog.locator('input').nth(0).fill('storefront')
    await dialog.locator('input').nth(1).fill('Renamed shop')
    await dialog.getByRole('button', { name: 'Save' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'storefront' })).toBeVisible()
    await expect(page.getByText('Renamed shop')).toBeVisible()
  })

  test('new service wizard opens on the source step', async ({ page }) => {
    await reachProjects(page)
    await page.getByRole('link', { name: /shop/i }).click()
    await expect(page.getByRole('heading', { name: 'shop' })).toBeVisible()
    await page.getByRole('button', { name: 'New' }).click()
    const dialog = page.getByRole('dialog', { name: 'New service' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByRole('button', { name: /GitHub repo/ })).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Docker image/ })).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Template/ })).toBeVisible()
    await expect(dialog.getByText('Service name')).toHaveCount(0)
    await dialog.getByRole('button', { name: 'Continue' }).click()
    await expect(dialog.getByText('Service name')).toBeVisible()
  })

  test('github repo picker searches inline and sorts by activity', async ({ page }) => {
    await reachProjects(page)
    await page.getByRole('link', { name: /shop/i }).click()
    await page.getByRole('button', { name: 'New' }).click()
    const dialog = page.getByRole('dialog', { name: 'New service' })
    await dialog.getByRole('button', { name: 'Continue' }).click()

    const picker = dialog.getByRole('combobox', { name: 'Repository' })
    await expect(picker).toBeVisible()
    await picker.click()
    const options = dialog.getByRole('option')
    await expect(options).toHaveCount(5)
    // Mock timestamps: shop-web was pushed most recently.
    await expect(options.first()).toHaveAttribute('title', 'acme/shop-web')

    await picker.fill('shop-api')
    await expect(options).toHaveCount(1)
    await expect(options.first()).toHaveAttribute('title', 'acme/shop-api')
    await options.first().click()
    await expect(picker).toHaveValue('acme/shop-api')

    // The branch field becomes a dropdown of GitHub branches, defaulting to the repo default branch.
    const branch = dialog.getByRole('combobox', { name: 'Branch' })
    await expect(branch).toHaveValue('develop')
    await branch.click()
    const branchList = page.getByRole('listbox', { name: 'Branch' })
    await expect(branchList.getByRole('option')).toHaveText(['main', 'develop', 'feature/search'])
    await branchList.getByRole('option', { name: 'feature/search' }).click()
    await expect(branch).toHaveValue('feature/search')

    await expect(dialog.getByRole('textbox').last()).toHaveValue('shop-api')

    // The chosen branch flows into the review step.
    await dialog.getByRole('button', { name: 'Continue' }).click()
    await dialog.getByRole('button', { name: 'Continue' }).click()
    await dialog.getByRole('button', { name: 'Continue' }).click()
    await expect(dialog.getByText('acme/shop-api@feature/search')).toBeVisible()
  })

  test('settings source branch dropdown lists branches and saves a rebuild', async ({ page }) => {
    await reachProjects(page)
    await page.getByRole('link', { name: /shop/i }).click()
    await page.getByText('web', { exact: true }).first().click()
    const panel = page.getByRole('complementary', { name: /web panel/i })
    await panel.getByRole('tab', { name: 'Settings' }).click()

    const branch = panel.getByRole('combobox', { name: 'Branch' })
    await expect(branch).toHaveValue('main')
    await branch.click()
    const branchList = page.getByRole('listbox', { name: 'Branch' })
    await expect(branchList.getByRole('option')).toHaveText(['main', 'develop', 'feature/search'])

    const save = panel.getByRole('button', { name: 'Save branch & rebuild' })
    await expect(save).toBeDisabled()
    await branchList.getByRole('option', { name: 'develop' }).click()
    await expect(save).toBeEnabled()
    await save.click()
    await expect(page.getByText('Settings saved')).toBeVisible()
  })

  test('updates page shows status-first layout', async ({ page }) => {
    await reachDashboard(page)
    await page.getByRole('link', { name: /Updates/i }).first().click()
    await expect(page.getByRole('heading', { name: 'Updates' })).toBeVisible()
    await expect(page.getByRole('heading', { name: /is available|Up to date|Checking|Cluster updates|Upgrading/i })).toBeVisible()
    await expect(page.getByRole('button', { name: /Check again/i })).toBeVisible()
    await expect(page.getByText('Machines', { exact: true })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Options' })).toBeVisible()
    await page.getByRole('button', { name: 'Options' }).click()
    await expect(page.getByText('Target version')).toBeVisible()
  })

  test('cluster machine map', async ({ page }) => {
    await reachDashboard(page)
    await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Cluster' }).click()
    await expect(page.getByRole('heading', { name: 'Cluster' })).toBeVisible()
    const map = page.getByLabel('Machine map')
    await expect(map).toBeVisible()
    await expect(map.getByRole('link', { name: /node-1/ })).toBeVisible()
    await expect(map.getByRole('link', { name: /node-2/ })).toBeVisible()
    await map.getByRole('link', { name: /node-1/ }).click()
    await expect(page.getByRole('heading', { name: 'node-1' })).toBeVisible()
  })
})
