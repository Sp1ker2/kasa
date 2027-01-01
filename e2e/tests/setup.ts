import { chromium, type FullConfig } from '@playwright/test'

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
  await browser.close()
}
