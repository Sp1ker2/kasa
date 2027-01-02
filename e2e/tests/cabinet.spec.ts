import { expect, test } from '@playwright/test'
import { buy, cabinetOf, site, testEvent } from './kit'
import { stateOf } from './setup'

test.describe('the organizer', () => {
  test.use({ storageState: stateOf('owner') })

  test('creates an event, adds tickets, publishes it, and it is on sale', async ({ page }) => {
    const cabinet = await cabinetOf(page)
    const title = `Тестовий концерт ${Date.now() % 100000}`
    await page.goto(`${cabinet}/events/new`)
    await page.getByLabel('Назва').fill(title)
    await page.getByLabel('Одним реченням').fill('Перевірка кабінету')
    await page.getByLabel('Початок').fill('2031-05-20T19:00')
    await page.getByLabel('Місце').fill('Тестова зала')
    await page.getByLabel('Місто').fill('Київ')
    await page.getByRole('button', { name: /Створити/ }).click()
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(title)

    // Without tickets there is nothing to sell.
    await page.getByRole('button', { name: 'Опублікувати' }).click()
    await expect(page.getByRole('alert')).toContainText('Додайте хоча б один вид квитків')

    await page.getByRole('button', { name: 'Додати вид квитків' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Назва').fill('Партер')
    await dialog.getByLabel('Ціна, ₴').fill('5') // cheaper than a payment costs
    await dialog.getByLabel('Кількість').fill('40')
    await dialog.getByRole('button', { name: 'Зберегти' }).click()
    await expect(dialog.getByText('Ціна: 0 або від 10')).toBeVisible()
    await dialog.getByLabel('Ціна, ₴').fill('320')
    await dialog.getByRole('button', { name: 'Зберегти' }).click()
    await expect(page.getByRole('cell', { name: '320 ₴' })).toBeVisible()

    await page.getByRole('button', { name: 'Опублікувати' }).click()
    await expect(page.getByText('У продажу').first()).toBeVisible()

    await page.goto(site)
    await page.getByRole('link', { name: new RegExp(title) }).click()
    await expect(page.getByText('20 травня, вівторок, 19:00')).toBeVisible() // Kyiv time, as typed
    await expect(page.getByText('320 ₴')).toBeVisible()
  })

  test('draws a hall with the mouse: seats, an aisle, and it is saved', async ({ page }) => {
    const cabinet = await cabinetOf(page)
    await page.goto(`${cabinet}/events`)
    await page.getByRole('link', { name: testEvent }).first().click()
    await expect(page.getByRole('heading', { name: 'Зала' })).toBeVisible()
    const cell = (x: number, y: number) => page.locator(`[data-cell="${x},${y}"]`)
    const zone = page.getByRole('toolbar', { name: 'Чим малювати' }).getByRole('button', { name: /Партер/ })
    const drag = async (from: [number, number], to: [number, number]) => {
      await cell(...to).scrollIntoViewIfNeeded()
      await cell(...from).scrollIntoViewIfNeeded()
      const [a, b] = [(await cell(...from).boundingBox())!, (await cell(...to).boundingBox())!]
      await page.mouse.move(a.x + a.width / 2, a.y + a.height / 2)
      await page.mouse.down()
      await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2, { steps: 8 })
      await page.mouse.up()
    }
    // Whatever an earlier run has left in this corner is wiped with a rectangle.
    const box = page.getByLabel('Прямокутником')
    await page.getByRole('button', { name: 'Гумка' }).click()
    await box.check()
    await drag([1, 15], [9, 16])
    await box.uncheck()
    const save = page.getByRole('button', { name: 'Зберегти залу' })
    if (await save.isEnabled()) {
      await save.click()
      await expect(save).toBeDisabled()
    }
    const before = Number((await zone.textContent())!.match(/\d+/)![0])

    // A new row behind the hall: three seats, an aisle, three seats.
    await zone.click()
    await drag([2, 16], [8, 16])
    await expect(zone).toContainText(String(before + 7))
    await page.getByRole('button', { name: 'Гумка' }).click()
    await cell(5, 16).click()
    await expect(zone).toContainText(String(before + 6))
    // The count goes on over the aisle: the seat after it is the fourth.
    await expect(cell(6, 16)).toHaveText('4')
    await expect(cell(6, 16)).toHaveAccessibleName(/Партер, ряд 15, місце 4/)

    await save.click()
    await expect(page.getByText('Залу збережено').first()).toBeVisible()
    await expect(save).toBeDisabled()
    await page.reload()
    await expect(cell(6, 16)).toHaveText('4')

    // The buyer sees the new row at once.
    await page.goto(site)
    await page.getByRole('link', { name: new RegExp(testEvent) }).first().click()
    await expect(page.getByRole('button', { name: /Партер, ряд 15, місце 4/ })).toBeVisible()

    // Wipe the row with a rectangle and undo a slip of the hand, so the next run starts clean.
    await page.goto(`${cabinet}/events`)
    await page.getByRole('link', { name: testEvent }).first().click()
    await page.getByRole('button', { name: 'Гумка' }).click()
    await box.check()
    await drag([1, 15], [9, 16])
    await expect(zone).toContainText(String(before))
    await page.getByRole('button', { name: 'Скасувати крок' }).click()
    await expect(zone).toContainText(String(before + 6))
    await drag([1, 15], [9, 16])
    await save.click()
    await expect(page.getByText('Залу збережено').first()).toBeVisible()
    await expect(save).toBeDisabled()
  })

  test('returns the money for an order; the buyer sees it', async ({ page, browser }) => {
    const buyer = await (await browser.newContext()).newPage()
    const orderUrl = await buy(buyer, testEvent, 'Вхідний', 1, 'Повернення Тест')
    const number = (await buyer.locator('#main').getByText(/Замовлення K-/).textContent())!.match(/K-\w+/)![0]

    const cabinet = await cabinetOf(page)
    await page.goto(`${cabinet}/orders`)
    await page.getByPlaceholder('Номер, ім’я або пошта').fill(number)
    await page.getByRole('link', { name: number }).click()
    await page.getByRole('button', { name: 'Повернути гроші' }).click()
    await page.getByLabel('Причина').fill('Перевірка повернення')
    await page.getByRole('dialog').getByRole('button', { name: 'Повернути' }).click()
    await expect(page.getByText('Повернуто').first()).toBeVisible({ timeout: 15_000 })

    await buyer.goto(orderUrl)
    await expect(buyer.getByRole('heading', { name: 'Гроші повернуто' })).toBeVisible()
    await buyer.context().close()
  })

  test('sees where the money is and asks for a payout', async ({ page }) => {
    const cabinet = await cabinetOf(page)
    await page.goto(`${cabinet}/finance`)
    await page.getByLabel('Сума, ₴').fill('99999999')
    await page.getByRole('button', { name: 'Запросити виплату' }).click()
    await expect(page.getByText('На балансі менше')).toBeVisible()
    await page.getByLabel('Сума, ₴').fill('500')
    await page.getByRole('button', { name: 'Запросити виплату' }).click()
    await expect(page.getByText('Запит на виплату надіслано')).toBeVisible()
    await expect(page.getByRole('cell', { name: 'Запит на виплату' }).first()).toBeVisible()
  })

  test('connects a domain after proving it with a DNS record', async ({ page }) => {
    const cabinet = await cabinetOf(page)
    await page.goto(`${cabinet}/domains`)
    // A name on the real internet has no record of ours: it stays pending.
    const foreign = `kvytky-${Date.now() % 100000}.example.com`
    await page.getByLabel('Домен').fill(foreign)
    await page.getByRole('button', { name: 'Додати' }).click()
    const card = page.locator('section', { hasText: foreign })
    await expect(card.getByText(`_kasa.${foreign}`)).toBeVisible()
    await card.getByRole('button', { name: 'Перевірити' }).click()
    await expect(card.getByText(/Запис TXT .* не знайдено/)).toBeVisible()
    const res = await page.request.get(`/api/site?host=${foreign}`)
    expect(res.status()).toBe(404) // and the site does not answer at it
    await card.getByRole('button', { name: `Прибрати ${foreign}` }).click()
    await expect(page.locator('section', { hasText: foreign })).toHaveCount(0)
  })

  test('downloads orders as a table that a spreadsheet will not run', async ({ page }) => {
    const cabinet = await cabinetOf(page)
    const res = await page.request.get(`/api${cabinet}/orders.csv`)
    expect(res.headers()['content-type']).toContain('text/csv')
    const text = await res.text()
    expect(text).toContain('Номер;Дата;Подія')
    for (const line of text.split('\n')) for (const cell of line.split(';')) expect(cell).not.toMatch(/^[=+@]/)
  })
})

test.describe('the person at the door', () => {
  test.use({ storageState: stateOf('door') })

  test('lets a ticket in once and sees nothing but the door', async ({ page, browser }) => {
    const buyer = await (await browser.newContext()).newPage()
    await buy(buyer, testEvent, 'Вхідний', 1, 'Гість На Вході')
    const code = (await buyer.locator('.pass code').first().textContent())!
    await buyer.context().close()

    await page.goto('/admin')
    await page.waitForURL(/\/checkin/) // a checker lands at the door
    await expect(page.getByRole('link', { name: 'Гроші' })).toHaveCount(0)
    await expect(page.getByRole('link', { name: 'Замовлення' })).toHaveCount(0)
    const option = await page.locator('#event option', { hasText: testEvent }).getAttribute('value')
    await page.getByLabel('Подія').selectOption(option!)

    await page.getByLabel('Код квитка').fill(code)
    await page.getByRole('button', { name: 'Перевірити' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Проходьте!' })).toBeVisible()
    await expect(page.getByText('Гість На Вході · Вхідний')).toBeVisible()

    await page.waitForTimeout(4100) // the scanner ignores the same code for a few seconds
    await page.getByLabel('Код квитка').fill(code)
    await page.getByRole('button', { name: 'Перевірити' }).click()
    await expect(page.getByRole('status').filter({ hasText: 'Квиток уже використано' })).toBeVisible()

    // The server refuses too, not only the menu.
    const cabinet = page.url().match(/\/admin\/[0-9a-f-]{36}/)![0]
    expect((await page.request.get(`/api${cabinet}/finance`)).status()).toBe(403)
    expect((await page.request.get(`/api${cabinet}/orders`)).status()).toBe(403)
  })
})

test.describe('another organizer', () => {
  test.use({ storageState: stateOf('theatre') })

  test('cannot open a cabinet that is not theirs', async ({ page, browser }) => {
    const owner = await browser.newContext({ storageState: stateOf('owner') })
    const foreign = await cabinetOf(await owner.newPage())
    await owner.close()

    await page.goto(`${foreign}/orders`)
    await expect(page.getByRole('heading', { name: 'Кабінет не знайдено' })).toBeVisible()
    for (const path of ['', '/orders', '/finance', '/team', '/events']) {
      expect((await page.request.get(`/api${foreign}${path}`)).status(), path).toBe(404)
    }
  })
})
