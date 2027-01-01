import { expect, type Page } from '@playwright/test'

export { testEvent } from './setup'
export const site = 'http://dakh.kasa.localhost:3000'
export const bank = 'http://bank.localhost:8310'
export const cards = { ok: '4242 4242 4242 4242', declined: '4000 0000 0000 0002', sms: '4000 0000 0000 3220' }

// ready waits until the page drawn by the server has come alive in the browser.
export const ready = (page: Page) => page.locator('html[data-ready]').waitFor()

// chooseTickets opens an event on the organizer's site and fills the form.
export async function chooseTickets(page: Page, event: string, type: string, quantity: number, buyer = 'Тест Покупець') {
  await page.goto(site)
  await ready(page)
  await page.getByRole('link', { name: new RegExp(event) }).first().click()
  await expect(page.getByRole('heading', { level: 1 })).toContainText(event)
  await ready(page) // the link loads a whole new page
  for (let i = 0; i < quantity; i++) await page.getByRole('button', { name: `Більше: ${type}` }).click()
  await page.getByLabel('Ім’я та прізвище').fill(buyer)
  await page.getByLabel('Електронна пошта').fill('buyer@example.com')
}

export async function payAtBank(page: Page, card: string) {
  await page.waitForURL(/bank\.localhost.*\/pay\//)
  await page.getByLabel('Номер картки').fill(card)
  await page.getByRole('button', { name: /Сплатити/ }).click()
}

// buy goes all the way to the page with tickets and returns its address.
export async function buy(page: Page, event: string, type: string, quantity: number, buyer?: string) {
  await chooseTickets(page, event, type, quantity, buyer)
  await page.getByRole('button', { name: /До оплати/ }).click()
  await payAtBank(page, cards.ok)
  await page.waitForURL(/\/order\//)
  await expect(page.getByText('Оплачено')).toBeVisible()
  return page.url()
}

export async function setChaos(page: Page, chaos: { twice?: boolean; delay?: number; drop?: number }) {
  await page.goto(bank)
  await page.getByLabel('Надсилати кожне повідомлення двічі').setChecked(!!chaos.twice)
  await page.locator('input[name=delay]').fill(String(chaos.delay ?? 0))
  await page.locator('input[name=drop]').fill(String(chaos.drop ?? 0))
  await page.getByRole('button', { name: 'Зберегти' }).click()
}

export async function cabinetOf(page: Page) {
  await page.goto('/admin')
  await page.waitForURL(/\/admin\/[0-9a-f-]{36}/)
  return page.url().match(/\/admin\/[0-9a-f-]{36}/)![0]
}
