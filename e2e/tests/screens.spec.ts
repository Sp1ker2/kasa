import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import { site } from './kit'
import { stateOf } from './setup'

// Every public page and the main cabinet pages: no accessibility
// violations (WCAG 2.2 AA), nothing wider than the screen, in both themes.
const publicPages = [
  ['the catalogue', 'http://kasa.localhost:3000/'],
  ['for organizers', 'http://kasa.localhost:3000/start'],
  ['sign in', 'http://kasa.localhost:3000/login'],
  ['an organizer', site],
  ['an event', `${site}/e/vinil-i-vyno`],
  ['an event with a hall', 'http://mala-scena.kasa.localhost:3000/e/kaydasheva-simya-perezavantazhennya'],
] as const

async function check(page: import('@playwright/test').Page, theme: 'light' | 'dark') {
  await page.waitForLoadState('networkidle')
  await page.waitForTimeout(700) // entrance animations end; colours settle
  const results = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
  expect(results.violations.map((v) => `${theme}: ${v.id}: ${v.nodes.map((n) => n.target).join(' | ')}`)).toEqual([])
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow, 'the page is wider than the screen').toBeLessThanOrEqual(0)
}

for (const theme of ['light', 'dark'] as const) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme })
    for (const [name, url] of publicPages) {
      test(`${name} is accessible and fits the screen`, async ({ page }) => {
        await page.goto(url)
        await check(page, theme)
      })
    }

    test.describe('the cabinet', () => {
      test.use({ storageState: stateOf('owner') })
      test('is accessible and fits the screen', async ({ page }) => {
        await page.goto('/admin')
        await page.waitForURL(/\/admin\/[0-9a-f-]{36}/)
        const cabinet = page.url()
        for (const path of ['', '/events', '/orders', '/checkin', '/finance', '/team', '/domains', '/settings', '/promos']) {
          await page.goto(cabinet + path)
          await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
          await check(page, theme)
        }
        // An event, with the editor of its hall.
        await page.goto(cabinet + '/events')
        await page.getByRole('link', { name: 'Тестова вистава' }).first().click()
        await expect(page.getByRole('heading', { name: 'Зала' })).toBeVisible()
        await check(page, theme)
      })
    })

    test.describe('the platform', () => {
      test.use({ storageState: stateOf('admin') })
      test('is accessible and fits the screen', async ({ page }) => {
        for (const path of ['', '/organizers', '/payouts', '/webhooks', '/jobs', '/emails']) {
          await page.goto('/platform' + path)
          await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
          await check(page, theme)
        }
      })
    })
  })
}

test('the organizer\'s own domain shows the same shop, an unknown host shows nothing', async ({ page }) => {
  await page.goto('http://jazz.localhost:3000/')
  await expect(page.getByRole('heading', { level: 1, name: 'Джаз на даху' })).toBeVisible()
  const res = await page.goto('http://nobody.kasa.localhost:3000/')
  expect(res!.status()).toBe(404)
})

test('the event page is rendered on the server, with data for search engines', async ({ request }) => {
  const html = await (await request.get(`${site}/e/vinil-i-vyno`)).text()
  expect(html).toContain('<h1') // no JavaScript ran: the text is in the HTML itself
  expect(html).toContain('Вініл і вино')
  expect(html).toContain('"@type":"Event"')
  expect(html).toContain('"priceCurrency":"UAH"')
})
