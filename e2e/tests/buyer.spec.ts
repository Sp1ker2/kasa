import { expect, test } from '@playwright/test'
import { buy, cards, chooseTickets, payAtBank, setChaos, site } from './kit'

test.afterAll(async ({ browser }) => {
  const page = await browser.newPage()
  await setChaos(page, {})
  await page.close()
})

test('a buyer picks tickets, pays at the bank and gets them with QR codes', async ({ page }) => {
  await buy(page, 'Вініл і вино', 'Вхідний', 2)
  await expect(page.getByRole('img', { name: /QR-код квитка/ })).toHaveCount(2)
  await expect(page.getByText('Разом').locator('..')).toContainText('760 ₴')

  // A ticket's own page opens from the address inside the QR code.
  const qr = await page.getByRole('img', { name: /QR-код квитка/ }).first().getAttribute('src')
  const [, code, key] = qr!.match(/tickets\/(\w+)\/qr\.png\?key=(.+)$/)!
  await page.goto(`/t/${code}?key=${key}`)
  await expect(page.getByText('Дійсний. Покажіть цей код на вході')).toBeVisible()
  // Somebody who only knows the code, not the link, sees nothing.
  await page.goto(`/t/${code}?key=guess`)
  await expect(page.getByRole('heading', { name: 'Квиток не знайдено' })).toBeVisible()
})

test('a declined card keeps the order; the next card pays it', async ({ page }) => {
  await chooseTickets(page, 'Вініл і вино', 'Вхідний', 1)
  await page.getByRole('button', { name: /До оплати/ }).click()
  await payAtBank(page, cards.declined)
  await expect(page.getByRole('alert')).toContainText('недостатньо коштів')
  await page.getByLabel('Номер картки').fill(cards.sms)
  await page.getByRole('button', { name: /Сплатити/ }).click()
  await page.getByLabel('Код із SMS').fill('111111')
  await page.getByRole('button', { name: 'Підтвердити' }).click()
  await page.waitForURL(/\/order\//)
  await expect(page.getByRole('img', { name: /QR-код квитка/ })).toHaveCount(1)
})

test('a promo code lowers the price, a wrong one says so', async ({ page }) => {
  await chooseTickets(page, 'Зимовий вечір', 'Стоячий', 2)
  await page.getByRole('button', { name: 'Маю промокод' }).click()
  await page.getByLabel('Промокод').fill('nope')
  await expect(page.getByText('Промокод не діє')).toBeVisible()
  await page.getByLabel('Промокод').fill('zyma10')
  await expect(page.getByText('Знижка 10%')).toBeVisible()
  await expect(page.getByRole('button', { name: /До оплати/ })).toContainText('810 ₴')
})

test('free tickets need no bank', async ({ page }) => {
  await chooseTickets(page, 'Колядки на даху', 'Вільний вхід', 2)
  await page.getByRole('button', { name: 'Отримати 2 квитки' }).click()
  await page.waitForURL(/\/order\//)
  await expect(page.getByRole('img', { name: /QR-код квитка/ })).toHaveCount(2)
})

test('the form explains what is wrong with it', async ({ page }) => {
  await chooseTickets(page, 'Вініл і вино', 'Вхідний', 1, 'Я')
  await page.getByLabel('Електронна пошта').fill('not-an-email')
  await page.getByRole('button', { name: /До оплати/ }).click()
  await expect(page.getByText('Ім’я: від 2 до 80 символів')).toBeVisible()
  await expect(page.getByText('Вкажіть справжню адресу')).toBeVisible()
  await expect(page).toHaveURL(/\/e\//) // nobody was sent to the bank
})

test('an unpaid order can be cancelled', async ({ page }) => {
  await chooseTickets(page, 'Вініл і вино', 'Вхідний', 1)
  // Catch the order's address on its way to the bank.
  const placed = page.waitForResponse((r) => r.url().includes('/orders') && r.request().method() === 'POST')
  await page.getByRole('button', { name: /До оплати/ }).click()
  const { id, key } = await (await placed).json()
  await page.waitForURL(/bank\.localhost/)
  await page.goto(`${site}/order/${id}?key=${key}`) // changed their mind at the bank
  await expect(page.getByText('Місця за вами ще')).toBeVisible()
  await page.getByRole('button', { name: 'Скасувати' }).click()
  await expect(page.getByRole('heading', { name: 'Замовлення скасовано' })).toBeVisible()
})

test('the bank may send every webhook twice and late: still one set of tickets', async ({ page }) => {
  await setChaos(page, { twice: true, delay: 3, drop: 1 })
  await chooseTickets(page, 'Вініл і вино', 'Вхідний', 1)
  await page.getByRole('button', { name: /До оплати/ }).click()
  await payAtBank(page, cards.ok)
  await page.waitForURL(/\/order\//)
  // The bank has not told the server yet: the page waits and then updates itself.
  await expect(page.getByText('Чекає оплати')).toBeVisible()
  await expect(page.getByText('Оплачено')).toBeVisible({ timeout: 20_000 })
  await expect(page.getByRole('img', { name: /QR-код квитка/ })).toHaveCount(1)
  await page.waitForTimeout(3000) // let the duplicate arrive
  await page.reload()
  await expect(page.getByRole('img', { name: /QR-код квитка/ })).toHaveCount(1)
})
