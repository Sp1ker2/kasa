<script setup lang="ts">
import type { OrderView } from '~/utils/types'

// The buyer's page of one order. There is no account: the "key" in the
// address is a signature that only our server can make.
const route = useRoute()
const api = useApi()
const link = `/api/orders/${route.params.id}`
const query = { key: String(route.query.key ?? '') }

const order = ref<OrderView | null>(null)
const missing = ref(false)
const now = ref(Date.now())

async function load() {
  try {
    order.value = await api<OrderView>(link, { query })
  } catch (e) {
    if (problemOf(e).code === 'not_found') missing.value = true
  }
}

// While the order waits for money the page asks again every few seconds:
// the bank tells our server, not the browser, that the payment went through.
let poll: ReturnType<typeof setInterval>
let tick: ReturnType<typeof setInterval>
onMounted(async () => {
  await load()
  poll = setInterval(() => {
    if (order.value?.status === 'pending' || order.value?.refunding) load()
  }, 2500)
  tick = setInterval(() => (now.value = Date.now()), 1000)
})
onBeforeUnmount(() => {
  clearInterval(poll)
  clearInterval(tick)
})

const left = computed(() => {
  if (!order.value) return 0
  return Math.max(0, Math.floor((new Date(order.value.expires_at).getTime() - now.value) / 1000))
})
const clock = computed(() => `${Math.floor(left.value / 60)}:${String(left.value % 60).padStart(2, '0')}`)

const { busy, message, submit } = useForm()
const pay = () =>
  submit(async () => {
    const res = await api<{ checkout_url: string }>(`${link}/pay`, { method: 'POST', query, body: { origin: location.origin } })
    location.href = res.checkout_url
    await new Promise(() => {})
  })
const cancel = () =>
  submit(async () => {
    await api(`${link}/cancel`, { method: 'POST', query })
    await load()
  })

const qr = (url: string) => {
  const u = new URL(url)
  return `/api/tickets${u.pathname.slice(2)}/qr.png${u.search}`
}
const eventHref = computed(() => (order.value ? `${order.value.organizer.url}/e/${order.value.event.slug}` : '/'))
const print = () => window.print()

useHead({ title: computed(() => (order.value ? `Замовлення ${order.value.number}` : 'Замовлення')), meta: [{ name: 'robots', content: 'noindex' }] })
</script>

<template>
  <div class="wrap narrow stack" style="--gap: 1.25rem">
    <div v-if="missing" class="card empty">
      <h1>Замовлення не знайдено</h1>
      <p>Перевірте посилання з листа: воно має бути повним.</p>
    </div>
    <div v-else-if="!order" class="stack" aria-busy="true">
      <div class="skeleton" style="height: 3rem; width: 60%" />
      <div class="skeleton" style="height: 12rem" />
    </div>

    <template v-else>
      <header class="stack" style="--gap: 0.4rem">
        <div class="row">
          <span class="badge" :class="orderStatus[order.status]?.tone">{{ orderStatus[order.status]?.text }}</span>
          <span class="mute small">Замовлення {{ order.number }}</span>
        </div>
        <h1>{{ order.event.title }}</h1>
        <p class="mute">{{ fmt.when(order.event.starts_at) }} · {{ order.event.venue }}, {{ order.event.city }}</p>
      </header>

      <!-- Waiting for money -->
      <section v-if="order.status === 'pending'" class="card stack" aria-live="polite">
        <p v-if="order.payment_failed" class="notice bad">{{ order.payment_failed }}. Спробуйте іншу картку.</p>
        <div class="spread">
          <div>
            <h2>До сплати {{ money(order.total) }}</h2>
            <p class="mute">Місця за вами ще <b class="num">{{ clock }}</b></p>
          </div>
          <span class="spinner big" aria-hidden="true" />
        </div>
        <p class="small mute">Якщо ви вже заплатили, зачекайте кілька секунд: банк повідомляє нас, і сторінка оновиться сама.</p>
        <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
        <div class="row">
          <button class="btn" :disabled="busy || left === 0" @click="pay">Сплатити {{ money(order.total) }}</button>
          <button class="btn ghost" :disabled="busy" @click="cancel">Скасувати</button>
        </div>
      </section>

      <!-- Paid: the tickets -->
      <template v-else-if="order.status === 'paid'">
        <p v-if="order.refunding" class="notice warn">Повертаємо гроші. Квитки скоро стануть недійсними.</p>
        <p v-else class="notice ok no-print">Готово! Квитки також надіслано на {{ order.buyer_email }}.</p>
        <ul class="tickets">
          <li v-for="(ticket, i) in order.tickets" :key="ticket.id" class="pass" :class="ticket.status" :style="{ '--i': i }">
            <div class="info">
              <div class="small mute">{{ order.organizer.name }}</div>
              <h3>{{ order.event.title }}</h3>
              <div class="small">{{ fmt.when(order.event.starts_at) }}</div>
              <div class="small mute">{{ order.event.venue }}, {{ order.event.city }}</div>
              <div class="type">{{ ticket.type_name }}</div>
              <div v-if="ticket.seat" class="seat-line">{{ ticket.seat }}</div>
              <div class="small mute">{{ order.buyer_name }}</div>
            </div>
            <div class="code">
              <img :src="qr(ticket.url)" width="148" height="148" :alt="`QR-код квитка ${ticket.code}`" loading="lazy" />
              <code>{{ ticket.code }}</code>
              <span v-if="ticket.status === 'used'" class="badge">Використано</span>
            </div>
          </li>
        </ul>
        <div class="row no-print">
          <button class="btn" @click="print">Надрукувати</button>
          <a class="btn ghost" :href="eventHref">До події</a>
        </div>
      </template>

      <section v-else class="card stack">
        <template v-if="order.status === 'refunded'">
          <h2>Гроші повернуто</h2>
          <p>{{ money(order.total) }} надійдуть на картку протягом кількох днів. Квитки цього замовлення більше не дійсні.</p>
        </template>
        <template v-else-if="order.status === 'expired'">
          <h2>Час на оплату вийшов</h2>
          <p>Місця повернулися в продаж. Якщо ви встигли заплатити, гроші або квитки надійдуть автоматично.</p>
        </template>
        <template v-else>
          <h2>Замовлення скасовано</h2>
          <p>Гроші не списувалися.</p>
        </template>
        <div><a class="btn" :href="eventHref">Вибрати квитки знову</a></div>
      </section>

      <section class="card no-print">
        <h2 class="visually-hidden">Склад замовлення</h2>
        <dl class="lines num">
          <div v-for="item in order.items" :key="item.id">
            <dt>{{ item.name }} × {{ item.quantity }}</dt>
            <dd>{{ money(item.unit_price * item.quantity) }}</dd>
          </div>
          <div v-if="order.discount" class="ok"><dt>Знижка</dt><dd>−{{ money(order.discount) }}</dd></div>
          <div class="total"><dt>Разом</dt><dd>{{ money(order.total) }}</dd></div>
        </dl>
      </section>
    </template>
  </div>
</template>

<style scoped>
.narrow {
  max-width: 44rem;
}
.spinner.big {
  width: 2rem;
  height: 2rem;
  color: var(--accent);
}
.tickets {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 1rem;
}
/* Tickets come out one after another, like from a printer. */
@keyframes print {
  from {
    opacity: 0;
    transform: translateY(-24px) scaleY(0.9);
  }
}
.pass {
  display: grid;
  grid-template-columns: 1fr auto;
  background: var(--surface);
  border: 1px solid var(--line);
  border-radius: var(--radius);
  overflow: hidden;
  transform-origin: top;
  animation: print 0.6s var(--ease) both;
  animation-delay: calc(var(--i) * 140ms);
  break-inside: avoid;
}
.pass.used {
  opacity: 0.6;
}
.info {
  display: grid;
  gap: 0.2rem;
  align-content: center;
  padding: 1.1rem 1.25rem;
  border-left: 6px solid var(--accent);
}
.type {
  margin-top: 0.5rem;
  font-family: var(--display);
  font-weight: 700;
}
.seat-line {
  font-weight: 800;
  font-size: 1.05rem;
}
.code {
  display: grid;
  justify-items: center;
  gap: 0.35rem;
  padding: 0.9rem 1rem;
  border-left: 2px dashed var(--line-strong);
  background: #fff;
  color: #1c1a17;
}
.code code {
  font: 700 0.875rem ui-monospace, monospace;
  letter-spacing: 0.1em;
}
.lines {
  margin: 0;
  display: grid;
  gap: 0.35rem;
}
.lines div {
  display: flex;
  justify-content: space-between;
  gap: 1rem;
}
.lines dd {
  margin: 0;
}
.lines .ok {
  color: var(--ok);
}
.lines .total {
  font-weight: 800;
  font-size: 1.1rem;
  padding-top: 0.5rem;
  border-top: 1px solid var(--line);
}
@media (max-width: 520px) {
  .pass {
    grid-template-columns: 1fr;
  }
  .code {
    border-left: 0;
    border-top: 2px dashed var(--line-strong);
  }
}
</style>
