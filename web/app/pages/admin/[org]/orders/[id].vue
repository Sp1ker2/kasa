<script setup lang="ts">
import type { EventItem, Order, OrderItem, Ticket } from '~/utils/types'

definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface Detail {
  order: Order
  items: OrderItem[]
  event: EventItem
  tickets: Ticket[]
  payments: { id: string; provider: string; status: string; amount: number; failure_reason: string; created_at: string }[]
  refunds: { id: string; status: string; amount: number; reason: string; created_at: string }[]
  buyer_url: string
}
const api = useApi()
const route = useRoute()
const toast = useToast()
const { base, org } = useCabinet()
const link = computed(() => `${base.value}/orders/${route.params.id}`)
const data = ref<Detail | null>(null)
const load = async () => (data.value = await api<Detail>(link.value))
onMounted(load)

const refunding = computed(() => data.value?.refunds.some((r) => r.status === 'pending'))
// The bank confirms a refund a moment later: look again until it does.
let poll: ReturnType<typeof setInterval>
onMounted(() => (poll = setInterval(() => refunding.value && load(), 2000)))
onBeforeUnmount(() => clearInterval(poll))

const ask = ref(false)
const reason = ref('')
const { busy, message, submit } = useForm()
const refund = () =>
  submit(async () => {
    await api(`${link.value}/refund`, { method: 'POST', body: { reason: reason.value } })
    ask.value = false
    toast.ok('Повернення розпочато')
    await load()
  })
async function resend() {
  await api(`${link.value}/resend`, { method: 'POST' })
  toast.ok('Квитки надіслано ще раз')
}
const payTone: Record<string, [string, string]> = { created: ['Очікує', 'warn'], succeeded: ['Успішний', 'ok'], failed: ['Відхилено', 'bad'], refunded: ['Повернуто', 'info'] }
const ticketTone: Record<string, [string, string]> = { valid: ['Дійсний', 'ok'], used: ['Використано', ''], void: ['Скасовано', 'bad'] }
</script>

<template>
  <div v-if="data" class="stack" style="--gap: 1.5rem">
    <PageHead :title="`Замовлення ${data.order.number}`" :back="`/admin/${org}/orders`" back-label="Замовлення">
      <span class="badge" :class="orderStatus[data.order.status]?.tone">{{ orderStatus[data.order.status]?.text }}</span>
      <template v-if="data.order.status === 'paid'">
        <button class="btn ghost small" @click="resend">Надіслати квитки ще раз</button>
        <button v-if="data.order.total > 0" class="btn ghost small" :disabled="refunding" @click="ask = true">Повернути гроші</button>
      </template>
    </PageHead>
    <p v-if="refunding" class="notice warn">Повернення в роботі: чекаємо підтвердження банку.</p>

    <div class="cols">
      <section class="card stack">
        <h2>Покупець</h2>
        <dl class="kv">
          <div><dt>Ім’я</dt><dd>{{ data.order.buyer_name }}</dd></div>
          <div><dt>Пошта</dt><dd><a class="link" :href="`mailto:${data.order.buyer_email}`">{{ data.order.buyer_email }}</a></dd></div>
          <div><dt>Подія</dt><dd><NuxtLink class="link" :to="`/admin/${org}/events/${data.event.id}`">{{ data.event.title }}</NuxtLink></dd></div>
          <div><dt>Створено</dt><dd>{{ fmt.full(data.order.created_at) }}</dd></div>
          <div v-if="data.order.paid_at"><dt>Оплачено</dt><dd>{{ fmt.full(data.order.paid_at) }}</dd></div>
        </dl>
        <a class="link small" :href="data.buyer_url" target="_blank" rel="noopener">Сторінка замовлення, як її бачить покупець ↗</a>
      </section>
      <section class="card stack">
        <h2>Сума</h2>
        <dl class="kv num">
          <div v-for="item in data.items" :key="item.id"><dt>{{ item.name }} × {{ item.quantity }}</dt><dd>{{ money(item.unit_price * item.quantity) }}</dd></div>
          <div v-if="data.order.discount"><dt>Знижка</dt><dd>−{{ money(data.order.discount) }}</dd></div>
          <div class="strong"><dt>Сплачує покупець</dt><dd>{{ money(data.order.total) }}</dd></div>
          <div><dt>Комісія платформи</dt><dd>−{{ money(data.order.fee) }}</dd></div>
          <div class="strong"><dt>Вам</dt><dd>{{ money(data.order.total - data.order.fee) }}</dd></div>
        </dl>
      </section>
    </div>

    <section v-if="data.tickets.length" class="stack">
      <h2>Квитки</h2>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Код</th><th>Вид</th><th>Місце</th><th>Стан</th><th>Вхід</th></tr></thead>
          <tbody>
            <tr v-for="t in data.tickets" :key="t.id">
              <td><code>{{ t.code }}</code></td><td>{{ t.type_name }}</td><td>{{ t.seat || '—' }}</td>
              <td><span class="badge" :class="ticketTone[t.status]?.[1]">{{ ticketTone[t.status]?.[0] }}</span></td>
              <td class="mute">{{ t.used_at ? fmt.full(t.used_at) : '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="data.payments.length" class="stack">
      <h2>Платежі</h2>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Коли</th><th>Через</th><th class="right">Сума</th><th>Стан</th><th>Примітка</th></tr></thead>
          <tbody>
            <tr v-for="p in data.payments" :key="p.id">
              <td class="nowrap">{{ fmt.full(p.created_at) }}</td><td>{{ p.provider }}</td><td class="right num nowrap">{{ money(p.amount) }}</td>
              <td><span class="badge" :class="payTone[p.status]?.[1]">{{ payTone[p.status]?.[0] }}</span></td><td class="mute">{{ p.failure_reason }}</td>
            </tr>
            <tr v-for="r in data.refunds" :key="r.id">
              <td class="nowrap">{{ fmt.full(r.created_at) }}</td><td>повернення</td><td class="right num nowrap">−{{ money(r.amount) }}</td>
              <td><span class="badge" :class="r.status === 'succeeded' ? 'info' : r.status === 'failed' ? 'bad' : 'warn'">{{ r.status === 'succeeded' ? 'Повернуто' : r.status === 'failed' ? 'Не вдалося' : 'У роботі' }}</span></td>
              <td class="mute">{{ r.reason }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <ConfirmDialog v-model="ask" title="Повернути гроші?" confirm="Повернути" danger :busy="busy" @confirm="refund">
      <p>Покупець отримає {{ money(data.order.total) }}, квитки стануть недійсними, місця повернуться в продаж. З вашого балансу спишеться {{ money(data.order.total - data.order.fee) }}.</p>
      <FormField v-slot="f" label="Причина" hint="Покупець побачить її в листі">
        <input :id="f.id" v-model="reason" maxlength="300" />
      </FormField>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
    </ConfirmDialog>
  </div>
  <div v-else class="skeleton" style="height: 20rem" aria-busy="true" />
</template>

<style scoped>
.cols {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr));
}
.kv {
  margin: 0;
  display: grid;
  gap: 0.4rem;
}
.kv div {
  display: flex;
  justify-content: space-between;
  gap: 1rem;
}
.kv dt {
  color: var(--mute);
}
.kv dd {
  margin: 0;
  text-align: right;
  overflow-wrap: anywhere;
}
.kv .strong {
  font-weight: 800;
}
.kv .strong dt {
  color: inherit;
}
</style>
