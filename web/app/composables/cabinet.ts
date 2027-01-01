import type { Organizer, Role } from '~/utils/types'

interface Cabinet {
  organizer: Organizer
  role: Role
  url: string
}

// loadCabinet asks the server who the visitor is in one cabinet. The
// "cabinet" middleware calls it before a page is shown, so pages and the
// layout can rely on the answer being there.
export async function loadCabinet(id: string, force = false) {
  const cabinet = useState<Cabinet | null>('cabinet', () => null)
  if (force || cabinet.value?.organizer.id !== id) cabinet.value = await useApi()<Cabinet>(`/api/admin/${id}`)
  return cabinet.value
}

// useCabinet is the organizer whose cabinet is open, and the role of the
// signed-in user in it. Pages use `base` as the start of every API path.
export function useCabinet() {
  const route = useRoute()
  const cabinet = useState<Cabinet | null>('cabinet', () => null)
  const org = computed(() => String(route.params.org))
  const base = computed(() => `/api/admin/${org.value}`)
  const isOwner = computed(() => cabinet.value?.role === 'owner')
  const isStaff = computed(() => cabinet.value?.role === 'owner' || cabinet.value?.role === 'manager')
  return { cabinet, org, base, isOwner, isStaff }
}

// useList loads a list for a cabinet page and keeps "loading" and "failed".
export function useList<T>(path: () => string, query: () => Record<string, string | number> = () => ({})) {
  const api = useApi()
  const items = ref<T[]>([]) as Ref<T[]>
  const loading = ref(true)
  const failed = ref('')
  async function load() {
    loading.value = true
    failed.value = ''
    try {
      items.value = await api<T[]>(path(), { query: query() })
    } catch (e) {
      failed.value = problemOf(e).message
    } finally {
      loading.value = false
    }
  }
  onMounted(load)
  return { items, loading, failed, load }
}
