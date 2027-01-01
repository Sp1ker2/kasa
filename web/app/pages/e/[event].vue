<script setup lang="ts">
import type { EventCard, PublicType } from '~/utils/types'

interface Quote {
  subtotal: number
  discount: number
  total: number
  percent: number
}

const site = await useSite()
const organizer = site.value.organizer
if (!organizer) throw createError({ statusCode: 404, message: 'Сторінку не знайдено', fatal: true })

const api = useApi()
const route = useRoute()
const { data, error, refresh } = await useAsyncData(`event:${route.params.event}`, () =>
  api<{ event: EventCard; types: PublicType[] }>(`/api/o/${organizer.slug}/events/${route.params.event}`),
)
if (error.value || !data.value) throw createError({ statusCode: 404, message: 'Такої події немає', fatal: true })

const event = computed(() => data.value!.event)
const types = computed(() => data.value!.types)
const onSale = computed(() => types.value.some((t) => t.on_sale))
const over = computed(() => new Date(event.value.starts_at).getTime() < Date.now())

// ── The basket ──────────────────────────────────────────────────────────
const count = reactive<Record<string, number>>({})
const items = computed(() =>
  types.value.filter((t) => (count[t.id] ?? 0) > 0).map((t) => ({ ticket_type_id: t.id, quantity: count[t.id]! })),
)
const chosen = computed(() => items.value.reduce((n, i) => n + i.quantity, 0))
const localTotal = computed(() => types.value.reduce((sum, t) => sum + t.price * (count[t.id] ?? 0), 0))

function step(type: PublicType, by: number) {
  count[type.id] = Math.min(Math.max((count[type.id] ?? 0) + by, 0), type.available)
}

// The server prices the basket: the promo code and its limits live there.
const promo = ref('')
const promoOpen = ref(false)
const promoError = ref('')
const quote = ref<Quote | null>(null)
let quoteTimer: ReturnType<typeof setTimeout>
watch([items, promo], () => {
  clearTimeout(quoteTimer)
  promoError.value = ''
  if (!chosen.value) return (quote.value = null)
  quoteTimer = setTimeout(async () => {
    try {
      quote.value = await api<Quote>(`/api/o/${organizer.slug}/quote`, {
        method: 'POST',
        body: { event_id: event.value.id, items: items.value, promo: promo.value },
      })
    } catch (e) {
      const problem = problemOf(e)
      promoError.value = problem.fields?.promo ?? ''
      quote.value = null
    }
  }, 250)
})
const total = computed(() => quote.value?.total ?? localTotal.value)

// ── Checkout ────────────────────────────────────────────────────────────
const buyer = reactive({ name: '', email: '' })
const { busy, errors, message, submit } = useForm()

async function buy() {
  await submit(async () => {
    const order = await api<{ id: string; key: string; status: string }>(`/api/o/${organizer!.slug}/orders`, {
      method: 'POST',
      body: { event_id: event.value.id, items: items.value, promo: promo.value, ...buyer },
    })
    const page = `/order/${order.id}?key=${order.key}`
    if (order.status === 'paid') return navigateTo(page) // free tickets
    try {
      const pay = await api<{ checkout_url: string }>(`/api/orders/${order.id}/pay?key=${order.key}`, {
        method: 'POST',
        body: { origin: location.origin },
      })
      location.href = pay.checkout_url
      await new Promise(() => {}) // keep the button busy until the bank's page opens
    } catch {
      // The order exists and holds the seats; its page offers to pay again.
      return navigateTo(page)
    }
  })
  if (message.value || Object.keys(errors.value).length) await refresh() // perhaps the seats are gone
}

useSeoMeta({
  title: `${event.value.title}: квитки · ${organizer.name}`,
  description: event.value.summary || `${event.value.title}, ${fmt.when(event.value.starts_at)}, ${event.value.venue}`,
  ogTitle: event.value.title,
  ogType: 'website',
})
// Search engines show the date, the place and the price from this.
useHead({
  script: [
    {
      type: 'application/ld+json',
      innerHTML: JSON.stringify({
        '@context': 'https://schema.org',
        '@type': 'Event',
        name: event.value.title,
        description: event.value.summary,
        startDate: event.value.starts_at,
        endDate: event.value.ends_at ?? undefined,
        location: { '@type': 'Place', name: event.value.venue, address: event.value.city },
        organizer: { '@type': 'Organization', name: organizer.name, url: organizer.url },
        offers: types.value.map((t) => ({
          '@type': 'Offer',
          name: t.name,
          price: (t.price / 100).toFixed(2),
          priceCurrency: 'UAH',
          availability: t.on_sale ? 'https://schema.org/InStock' : 'https://schema.org/SoldOut',
        })),
      }).replace(/</g, '\\u003c'),
    },
  ],
})
</script>

<template>
  <div class="wrap stack" style="--gap: 1.5rem">
    <EventPoster class="rise" large :cover="event.cover" :title="event.title" :starts-at="event.starts_at" />
    <div class="columns">
      <article class="stack rise" style="--i: 1">
        <div class="small mute">{{ categories[event.category] }}</div>
        <h1>{{ event.title }}</h1>
        <dl class="facts">
          <div><dt>Коли</dt><dd>{{ fmt.when(event.starts_at) }}</dd></div>
          <div><dt>Де</dt><dd>{{ event.venue }}, {{ event.city }}</dd></div>
        </dl>
        <p v-if="event.summary" class="summary">{{ event.summary }}</p>
        <p class="pre">{{ event.description }}</p>
      </article>

      <aside class="buy card rise" style="--i: 2" aria-labelledby="buy-title">
        <h2 id="buy-title">Квитки</h2>
        <p v-if="over" class="notice">Подія вже відбулася.</p>
        <p v-else-if="!onSale" class="notice warn">Усі квитки розкуплено.</p>

        <form class="stack" novalidate @submit.prevent="buy">
          <ul class="types">
            <li v-for="type in types" :key="type.id" :class="{ off: !type.on_sale }">
              <div class="grow">
                <b>{{ type.name }}</b>
                <div v-if="type.description" class="small mute">{{ type.description }}</div>
                <div class="small" :class="type.on_sale ? 'mute' : 'gone'">
                  <template v-if="!type.on_sale">Немає</template>
                  <template v-else-if="type.available < type.max_per_order">Залишилося {{ type.available }}</template>
                  <template v-else>до {{ type.max_per_order }} в одні руки</template>
                </div>
              </div>
              <div class="price num">{{ type.price ? money(type.price) : 'Вільний' }}</div>
              <div v-if="type.on_sale" class="stepper" role="group" :aria-label="`Кількість: ${type.name}`">
                <button type="button" :disabled="!(count[type.id] ?? 0)" :aria-label="`Менше: ${type.name}`" @click="step(type, -1)">−</button>
                <output class="num" aria-live="polite">{{ count[type.id] ?? 0 }}</output>
                <button type="button" :disabled="(count[type.id] ?? 0) >= type.available" :aria-label="`Більше: ${type.name}`" @click="step(type, 1)">+</button>
              </div>
            </li>
          </ul>

          <Transition name="open">
            <div v-if="chosen" class="stack checkout">
              <button v-if="!promoOpen" class="btn quiet small" type="button" @click="promoOpen = true">Маю промокод</button>
              <FormField v-else v-slot="f" label="Промокод" :error="promoError || errors.promo">
                <input :id="f.id" v-model.trim="promo" autocomplete="off" autocapitalize="characters" :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
              </FormField>

              <FormField v-slot="f" label="Ім’я та прізвище" :error="errors.name">
                <input :id="f.id" v-model="buyer.name" autocomplete="name" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
              </FormField>
              <FormField v-slot="f" label="Електронна пошта" hint="На неї прийдуть квитки" :error="errors.email">
                <input :id="f.id" v-model="buyer.email" type="email" autocomplete="email" inputmode="email" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
              </FormField>

              <dl class="sum num">
                <template v-if="quote?.discount">
                  <div><dt>Квитки</dt><dd>{{ money(quote.subtotal) }}</dd></div>
                  <div class="ok"><dt>Знижка {{ quote.percent }}%</dt><dd>−{{ money(quote.discount) }}</dd></div>
                </template>
                <div class="total"><dt>Разом</dt><dd>{{ money(total) }}</dd></div>
              </dl>

              <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
              <button class="btn block" :disabled="busy">
                <span v-if="busy" class="spinner" aria-hidden="true" />
                {{ total ? `До оплати · ${money(total)}` : `Отримати ${ticketsWord(chosen)}` }}
              </button>
              <p class="small mute">Місця за вами 15 хвилин після натискання. Оплата на сторінці банку.</p>
            </div>
          </Transition>
        </form>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.columns {
  display: grid;
  gap: 2rem;
  grid-template-columns: minmax(0, 1fr) minmax(0, 25rem);
  align-items: start;
}
.facts {
  display: grid;
  gap: 0.5rem;
  margin: 0;
}
.facts div {
  display: grid;
  grid-template-columns: 4rem 1fr;
}
.facts dt {
  color: var(--mute);
}
.facts dd {
  margin: 0;
  font-weight: 700;
}
.summary {
  font-size: 1.15rem;
  font-weight: 600;
}
.buy {
  position: sticky;
  top: 5rem;
  display: grid;
  gap: 1rem;
  box-shadow: var(--shadow);
}
.types {
  list-style: none;
  margin: 0;
  padding: 0;
}
.types li {
  display: flex;
  align-items: center;
  gap: 0.75rem;
  padding: 0.85rem 0;
  border-bottom: 1px dashed var(--line-strong);
}
.types li:first-child {
  padding-top: 0;
}
.types .off {
  opacity: 0.6;
}
.gone {
  color: var(--bad);
  font-weight: 700;
}
.price {
  font-weight: 800;
  white-space: nowrap;
}
.stepper {
  display: flex;
  align-items: center;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-s);
  background: var(--raised);
}
.stepper button {
  width: 44px;
  height: 44px;
  border: 0;
  background: none;
  font-size: 1.25rem;
  font-weight: 700;
  cursor: pointer;
  border-radius: var(--radius-s);
}
.stepper button:hover:not(:disabled) {
  background: var(--accent-soft);
}
.stepper button:disabled {
  opacity: 0.3;
  cursor: default;
}
.stepper output {
  width: 1.75rem;
  text-align: center;
  font-weight: 800;
}
.sum {
  margin: 0;
  display: grid;
  gap: 0.25rem;
}
.sum div {
  display: flex;
  justify-content: space-between;
}
.sum dd {
  margin: 0;
}
.sum .ok {
  color: var(--ok);
}
.sum .total {
  font-size: 1.25rem;
  font-weight: 800;
  padding-top: 0.5rem;
  border-top: 1px solid var(--line);
}
.open-enter-active {
  transition: opacity 0.3s, transform 0.3s var(--ease);
}
.open-enter-from {
  opacity: 0;
  transform: translateY(-8px);
}
@media (max-width: 860px) {
  .columns {
    grid-template-columns: 1fr;
  }
  .buy {
    position: static;
  }
}
</style>
