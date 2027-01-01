<script setup lang="ts">
import type { EventCard } from '~/utils/types'

const site = await useSite()
const api = useApi()
const route = useRoute()
const router = useRouter()
const organizer = site.value.organizer
const rootDomain = useRuntimeConfig().public.rootDomain
const protocol = useRequestURL().protocol

// On the platform: every event, with search. On an organizer's site: theirs.
const filters = computed(() => ({
  q: String(route.query.q ?? ''),
  category: String(route.query.category ?? ''),
  city: String(route.query.city ?? ''),
}))

const { data: events, pending } = await useAsyncData(
  'events',
  () => (organizer ? api<EventCard[]>(`/api/o/${organizer.slug}/events`) : api<EventCard[]>('/api/events', { query: filters.value })),
  { watch: [filters], default: () => [] as EventCard[] },
)

const hrefOf = (event: EventCard) => (organizer ? `/e/${event.slug}` : `${protocol}//${event.organizer_slug}.${rootDomain}/e/${event.slug}`)
const isPast = (event: EventCard) => new Date(event.ends_at ?? event.starts_at).getTime() < Date.now() - 3 * 3600 * 1000
const upcoming = computed(() => events.value.filter((e) => !isPast(e)))
const past = computed(() => events.value.filter(isPast))

const search = ref(filters.value.q)
let timer: ReturnType<typeof setTimeout>
function setFilter(patch: Record<string, string>) {
  const query: Record<string, string> = { ...filters.value, ...patch }
  for (const key of Object.keys(query)) if (!query[key]) delete query[key]
  router.replace({ query })
}
watch(search, (q) => {
  clearTimeout(timer)
  timer = setTimeout(() => setFilter({ q: q.trim() }), 300)
})
const cities = ['Київ', 'Львів', 'Харків', 'Одеса']

useSeoMeta({
  title: organizer ? `${organizer.name}: афіша і квитки` : 'Каса: квитки на концерти, вистави й стендап',
  description: organizer?.description || 'Афіша подій незалежних організаторів України. Квитки з QR-кодом одразу на пошту.',
  ogType: 'website',
})
</script>

<template>
  <div class="wrap stack" style="--gap: 2rem">
    <section v-if="organizer" class="hero rise">
      <h1>{{ organizer.name }}</h1>
      <p class="lead">{{ organizer.description }}</p>
    </section>
    <section v-else class="hero rise">
      <h1>Квитки на події, які <em>варто не пропустити</em></h1>
      <p class="lead">Концерти на дахах, малі сцени й стендап у підвалах. Квиток із QR-кодом приходить на пошту за хвилину.</p>
      <form class="search" role="search" @submit.prevent>
        <label class="visually-hidden" for="q">Пошук подій</label>
        <input id="q" v-model="search" class="input" type="search" placeholder="Назва, місце або організатор" autocomplete="off" />
        <label class="visually-hidden" for="city">Місто</label>
        <select id="city" class="input city" :value="filters.city" @change="setFilter({ city: ($event.target as HTMLSelectElement).value })">
          <option value="">Усі міста</option>
          <option v-for="city in cities" :key="city">{{ city }}</option>
        </select>
      </form>
      <div class="chips" role="group" aria-label="Категорія">
        <button class="chip" type="button" :aria-pressed="!filters.category" @click="setFilter({ category: '' })">Усе</button>
        <button v-for="(name, key) in categories" :key="key" class="chip" type="button" :aria-pressed="filters.category === key" @click="setFilter({ category: key })">
          {{ name }}
        </button>
      </div>
    </section>

    <section aria-labelledby="soon">
      <h2 id="soon" class="visually-hidden">Найближчі події</h2>
      <div v-if="upcoming.length" class="grid" :class="{ loading: pending }">
        <EventTicket v-for="(event, i) in upcoming" :key="event.id" :event="event" :href="hrefOf(event)" :show-organizer="!organizer" :index="i" />
      </div>
      <div v-else class="card empty">
        <template v-if="organizer">Найближчим часом подій немає. Загляньте пізніше.</template>
        <template v-else>Нічого не знайшлося. Спробуйте інше місто чи слово.</template>
      </div>
    </section>

    <section v-if="organizer && past.length" class="stack">
      <h2>Уже відбулися</h2>
      <div class="grid">
        <EventTicket v-for="event in past" :key="event.id" :event="event" :href="hrefOf(event)" />
      </div>
    </section>
  </div>
</template>

<style scoped>
.hero {
  display: grid;
  gap: 1rem;
  max-width: 46rem;
}
.hero em {
  font-style: normal;
  color: var(--accent-text);
}
.lead {
  font-size: clamp(1rem, 0.95rem + 0.4vw, 1.2rem);
  color: var(--mute);
  max-width: 38rem;
  white-space: pre-line;
}
.search {
  display: flex;
  gap: 0.5rem;
  margin-top: 0.5rem;
}
.search .city {
  flex: 0 0 9.5rem;
}
.chips {
  display: flex;
  gap: 0.4rem;
  flex-wrap: wrap;
}
.chip {
  min-height: 36px;
  padding: 0.3rem 0.85rem;
  border: 1px solid var(--line-strong);
  border-radius: 99px;
  background: transparent;
  font-weight: 700;
  font-size: 0.9375rem;
  cursor: pointer;
  transition: background-color 0.15s, color 0.15s, border-color 0.15s;
}
.chip:hover {
  background: var(--surface);
}
.chip[aria-pressed='true'] {
  background: var(--ink);
  color: var(--paper);
  border-color: var(--ink);
}
.grid {
  display: grid;
  gap: 1.25rem;
  grid-template-columns: repeat(auto-fill, minmax(min(100%, 17.5rem), 1fr));
  transition: opacity 0.2s;
}
.grid.loading {
  opacity: 0.5;
}
@media (max-width: 480px) {
  .search {
    flex-direction: column;
  }
  .search .city {
    flex: none;
  }
}
</style>
