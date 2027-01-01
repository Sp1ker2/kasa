<script setup lang="ts">
// One ticket: what the QR code opens, and what the buyer shows at the door.
interface TicketView {
  code: string
  type_name: string
  seat: string
  status: 'valid' | 'used' | 'void'
  used_at: string | null
  holder: string
  order: string
  event: string
  venue: string
  city: string
  starts_at: string
  organizer: string
}

const route = useRoute()
const api = useApi()
const key = String(route.query.key ?? '')
const ticket = ref<TicketView | null>(null)
const missing = ref(false)

onMounted(async () => {
  try {
    ticket.value = await api<TicketView>(`/api/tickets/${route.params.code}`, { query: { key } })
  } catch {
    missing.value = true
  }
})

const qr = computed(() => `/api/tickets/${route.params.code}/qr.png?key=${encodeURIComponent(key)}`)
useHead({ title: 'Квиток', meta: [{ name: 'robots', content: 'noindex' }] })
</script>

<template>
  <div class="wrap one">
    <div v-if="missing" class="card empty">
      <h1>Квиток не знайдено</h1>
      <p>Відкрийте посилання з листа ще раз.</p>
    </div>
    <div v-else-if="!ticket" class="skeleton" style="height: 28rem" aria-busy="true" />
    <article v-else class="pass rise" :class="ticket.status">
      <header>
        <div class="small">{{ ticket.organizer }}</div>
        <h1>{{ ticket.event }}</h1>
        <p>{{ fmt.when(ticket.starts_at) }}</p>
        <p>{{ ticket.venue }}, {{ ticket.city }}</p>
      </header>
      <div class="tear" aria-hidden="true" />
      <div class="body">
        <img :src="qr" width="240" height="240" :alt="`QR-код квитка ${ticket.code}`" />
        <code>{{ ticket.code }}</code>
        <p v-if="ticket.status === 'void'" class="notice bad">Квиток скасовано: гроші повернуто</p>
        <p v-else-if="ticket.status === 'used'" class="notice">Використано {{ ticket.used_at ? fmt.full(ticket.used_at) : '' }}</p>
        <p v-else class="notice ok">Дійсний. Покажіть цей код на вході</p>
        <dl>
          <div><dt>Квиток</dt><dd>{{ ticket.type_name }}</dd></div>
          <div v-if="ticket.seat"><dt>Місце</dt><dd>{{ ticket.seat }}</dd></div>
          <div><dt>На ім’я</dt><dd>{{ ticket.holder }}</dd></div>
          <div><dt>Замовлення</dt><dd>{{ ticket.order }}</dd></div>
        </dl>
      </div>
    </article>
  </div>
</template>

<style scoped>
.one {
  max-width: 24rem;
}
.pass {
  border-radius: 20px;
  overflow: hidden;
  background: var(--surface);
  border: 1px solid var(--line);
  box-shadow: var(--shadow);
}
.pass header {
  display: grid;
  gap: 0.3rem;
  padding: 1.5rem;
  background: var(--accent);
  color: var(--on-accent);
}
.pass h1 {
  font-size: 1.4rem;
}
.pass.void header,
.pass.used header {
  background: var(--mute);
  color: var(--paper);
}
.tear {
  height: 18px;
  margin-top: -9px;
  background: radial-gradient(circle at 9px 9px, var(--paper) 8px, transparent 8.500px) -9px 0 / 100% 18px no-repeat,
    radial-gradient(circle at calc(100% - 9px) 9px, var(--paper) 8px, transparent 8.500px) 9px 0 / 100% 18px no-repeat;
  border-bottom: 2px dashed var(--line-strong);
}
.body {
  display: grid;
  justify-items: center;
  gap: 0.75rem;
  padding: 1.25rem 1.5rem 1.5rem;
}
.body img {
  border-radius: 12px;
  background: #fff;
  padding: 6px;
}
.void .body img {
  opacity: 0.25;
}
.body code {
  font: 700 1.15rem ui-monospace, monospace;
  letter-spacing: 0.14em;
}
.body .notice {
  width: 100%;
  text-align: center;
}
dl {
  width: 100%;
  margin: 0;
  display: grid;
  gap: 0.35rem;
}
dl div {
  display: flex;
  justify-content: space-between;
  gap: 1rem;
}
dt {
  color: var(--mute);
}
dd {
  margin: 0;
  font-weight: 700;
  text-align: right;
}
</style>
