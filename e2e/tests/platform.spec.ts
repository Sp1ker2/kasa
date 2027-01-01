import { expect, test } from '@playwright/test'
import { stateOf } from './setup'

test.use({ storageState: stateOf('admin') })

test('the books balance after everything the other tests did', async ({ page }) => {
  await page.goto('/platform')
  await expect(page.getByText('Усе сходиться')).toBeVisible()
  await expect(page.getByRole('cell', { name: 'Ні', exact: true })).toHaveCount(0)
})

test('an organizer sells only while the platform lets it', async ({ page }) => {
  const host = 'likhtari.kasa.localhost:3000'
  const open = async () => (await page.request.get(`/api/site?host=${host}`)).status()

  await page.goto('/platform/organizers')
  const row = page.getByRole('row', { name: /Фестиваль «Ліхтарі»/ })
  // New organizers wait for approval; after an earlier run this one is blocked.
  await expect(row).toBeVisible()
  if (await row.getByText('Працює').isVisible()) await row.getByRole('button', { name: /Заблокувати/ }).click()
  await expect(row.getByText(/Чекає перевірки|Заблоковано/)).toBeVisible()
  expect(await open()).toBe(404)

  await row.getByRole('button', { name: /Підтвердити|Розблокувати/ }).click()
  await expect(row.getByText('Працює')).toBeVisible()
  expect(await open()).toBe(200)

  await row.getByRole('button', { name: /Заблокувати/ }).click()
  await expect(row.getByText('Заблоковано')).toBeVisible()
  expect(await open()).toBe(404)
})

test('a payout is marked as sent exactly once', async ({ page }) => {
  await page.goto('/platform/payouts')
  const waiting = page.getByRole('row').filter({ hasText: 'Чекає' }).first()
  await waiting.getByRole('button', { name: 'Надіслано' }).click()
  await page.getByLabel('Примітка для організатора').fill('Переказ № 1')
  await page.getByRole('button', { name: 'Так, надіслано' }).click()
  await expect(page.getByText('Виплату позначено надісланою')).toBeVisible()
  await page.goto('/platform')
  await expect(page.getByText('Усе сходиться')).toBeVisible()
})

test('webhooks, jobs, letters and the audit log are on view', async ({ page }) => {
  await page.goto('/platform/webhooks')
  await expect(page.getByText('Оплата пройшла').first()).toBeVisible()
  await expect(page.getByText('Не оброблено')).toHaveCount(0)
  await page.goto('/platform/jobs')
  await expect(page.getByText('Надіслати лист').first()).toBeVisible()
  await page.goto('/platform/emails')
  await page.getByRole('button', { name: /Ваші квитки/ }).first().click()
  await expect(page.getByText('Покажіть QR-код із квитка на вході').first()).toBeVisible()
  await page.goto('/platform/audit')
  await expect(page.getByText('Рішення платформи').first()).toBeVisible()
})

test('an organizer is not let into the platform', async ({ browser }) => {
  const context = await browser.newContext({ storageState: stateOf('owner') })
  expect((await context.request.get('http://kasa.localhost:3000/api/platform/organizers')).status()).toBe(403)
  expect((await context.request.get('http://kasa.localhost:3000/api/platform/ledger')).status()).toBe(403)
  await context.close()
})
