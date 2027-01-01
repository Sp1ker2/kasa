<script setup lang="ts">
import type { OrderRow } from '~/utils/types'

definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })

interface Dashboard {
  stats: { revenue: number; tickets: number; orders: number; unpaid: number; refunded: number; revenue_month: number; days: { day: string; revenue: number; tickets: number }[] }
  balance: number
  recent: OrderRow[]
}
const api = useApi()
const { base, org, cabinet } = useCabinet()
const data = ref<Dashboard | null>(null)
onMounted(async () => {
  if (cabinet.value?.role === 'checker') return navigateTo(`/admin/${org.value}/checkin`, { replace: true })
  data.value = await api<Dashboard>(`${base.value}/dashboard`)
})
// Of everyone who started an order, how many paid.
const conversion = computed(() => {
  const s = data.value?.stats
  if (!s || !(s.orders + s.unpaid + s.refunded)) return '—'
  return `${Math.round(((s.orders + s.refunded) / (s.orders + s.unpaid + s.refunded)) * 100)}%`
})
</script>

<template>
  <div>
    <PageHead title="Огляд">
      <NuxtLink class="btn" :to="`/admin/${org}/events/new`">Нова подія</NuxtLink>
    </PageHead>
    <div v-if="!data" class="tiles" aria-busy="true"><div v-for="n in 4" :key="n" class="skeleton" style="height: 6.5rem" /></div>
    <div v-else class="stack" style="--gap: 1.25rem">
      <div class="tiles">
        <StatTile class="rise" label="Виторг за 30 днів" :value="money(data.stats.revenue_month)" :note="`усього ${money(data.stats.revenue)}`" />
        <StatTile class="rise" style="--i: 1" label="Продано квитків" :value="String(data.stats.tickets)" :note="plural(data.stats.orders, 'замовлення', 'замовлення', 'замовлень')" />
        <StatTile class="rise" style="--i: 2" label="Доходять до оплати" :value="conversion" :note="`не оплатили: ${data.stats.unpaid}`" />
        <StatTile class="rise" style="--i: 3" label="Доступно до виплати" :value="money(data.balance)" note="після комісії платформи" />
      </div>
      <section class="card stack rise" style="--i: 4">
        <h2>Виторг за днями</h2>
        <SalesChart :days="data.stats.days" />
      </section>
      <section class="stack">
        <div class="spread">
          <h2>Останні замовлення</h2>
          <NuxtLink class="link" :to="`/admin/${org}/orders`">Усі замовлення</NuxtLink>
        </div>
        <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
          <table class="data">
            <thead><tr><th>Номер</th><th>Покупець</th><th>Подія</th><th class="right">Квитків</th><th class="right">Сума</th><th>Коли</th></tr></thead>
            <tbody>
              <tr v-for="o in data.recent" :key="o.id">
                <td><NuxtLink class="rowlink" :to="`/admin/${org}/orders/${o.id}`">{{ o.number }}</NuxtLink></td>
                <td>{{ o.buyer_name }}</td>
                <td>{{ o.event_title }}</td>
                <td class="right num">{{ o.tickets }}</td>
                <td class="right num nowrap">{{ money(o.total) }}</td>
                <td class="nowrap mute">{{ fmt.full(o.paid_at ?? o.created_at) }}</td>
              </tr>
              <tr v-if="!data.recent.length"><td colspan="6" class="empty">Продажів ще не було. Опублікуйте подію й поділіться посиланням.</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.tiles {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
}
</style>
