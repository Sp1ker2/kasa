import type { Membership, User } from '~/utils/types'

interface Me {
  user: User
  organizers: Membership[]
}

// useAuth holds who is signed in. null: nobody; undefined: not asked yet.
export function useAuth() {
  const me = useState<Me | null | undefined>('me', () => undefined)
  const api = useApi()

  async function load(force = false) {
    if (me.value !== undefined && !force) return me.value
    try {
      me.value = await api<Me>('/api/auth/me')
    } catch {
      me.value = null
    }
    return me.value
  }

  async function logout() {
    await api('/api/auth/logout', { method: 'POST' })
    me.value = null
    await navigateTo('/login')
  }

  return { me, load, logout }
}
