import { chromium, type BrowserContext, type FullConfig } from '@playwright/test'

// Each role signs in once; the tests reuse the saved cookies. Signing in
// before every test would be slower and would trip the login rate limit.
export const roles = {
  owner: ['demo@kasa.localhost', 'demo-demo-demo'],
  door: ['door@kasa.localhost', 'demo-demo-demo'],
  theatre: ['teatr@kasa.localhost', 'demo-demo-demo'],
  admin: ['admin@kasa.localhost', 'admin-admin-admin'],
} as const

export const stateOf = (role: keyof typeof roles) => `.auth/${role}.json`

export default async function setup(config: FullConfig) {
  const baseURL = config.projects[0]!.use.baseURL!
  const browser = await chromium.launch()
  for (const [role, [email, password]] of Object.entries(roles)) {
    const context = await browser.newContext({ baseURL })
    const res = await context.request.post('/api/auth/login', { data: { email, password } })
    if (!res.ok()) throw new Error(`Cannot sign in as ${role} (${res.status()}). Is the stack running with demo data? ./dev.sh demo`)
    await context.storageState({ path: stateOf(role as keyof typeof roles) })
    await context.close()
  }
  await fixture(await browser.newContext({ baseURL, storageState: stateOf('owner') }))
  await browser.close()
}

// The tests buy from their own event with plenty of seats, so they can run
// again and again without selling out the demo.
export const testEvent = 'Тестова вистава'

async function fixture(context: BrowserContext) {
  const api = context.request
  const me = await (await api.get('/api/auth/me')).json()
  const base = `/api/admin/${me.organizers[0].id}`
  const events: { title: string }[] = await (await api.get(`${base}/events`)).json()
  if (!events.some((e) => e.title === testEvent)) {
    const created = await api.post(`${base}/events`, {
      data: { title: testEvent, summary: 'Подія для автоматичних перевірок', description: '', category: 'theatre', venue: 'Тестова зала', city: 'Київ', starts_at: '2031-09-01T16:00:00Z', ends_at: null, cover: 'p3' },
    })
    if (!created.ok()) throw new Error(`Cannot create the test event: ${await created.text()}`)
    const event = await created.json()
    const types = [
      { name: 'Вхідний', price: 38000, capacity: 5000 },
      { name: 'Вільний вхід', price: 0, capacity: 5000 },
      // A zone of the hall: its seats are drawn below.
      { name: 'Партер', price: 45000, capacity: 0 },
    ]
    let parterre = ''
    for (const [position, type] of types.entries()) {
      const made = await api.post(`${base}/events/${event.id}/types`, { data: { ...type, description: '', max_per_order: 10, position } })
      parterre = (await made.json()).id
    }
    // A hall with an aisle in the middle, big enough for many runs of the tests.
    const seats = []
    for (let y = 0; y < 14; y++) for (let x = 0; x < 21; x++) if (x !== 10) seats.push({ type_id: parterre, x, y })
    const hall = await api.put(`${base}/events/${event.id}/hall`, { data: { seats } })
    if (!hall.ok()) throw new Error(`Cannot draw the test hall: ${await hall.text()}`)
    await api.post(`${base}/events/${event.id}/status`, { data: { status: 'published' } })
  }
  await context.close()
}
