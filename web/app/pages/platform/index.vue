<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
interface Overview {
  stats: { revenue: number; tickets: number; orders: number; revenue_month: number; days: { day: string; revenue: number; tickets: number }[] }
  ledger: { provider: number; organizer: number; revenue: number; payouts: number; checks: { name: string; expected: number; actual: number; ok: boolean }[] }
  organizers: number
  pending: number
  events: number
  failed_jobs: number
  stuck_webhooks: number
  provider: string
}
const api = useApi()
const data = ref<Overview | null>(null)
const bank = useRuntimeConfig().public.bankUrl
const load = async () => (data.value = await api<Overview>('/api/platform/overview'))
onMounted(load)
const allOk = computed(() => data.value?.ledger.checks.every((c) => c.ok))
const isCount = (name: string) => name.startsWith('Організаторів')
</script>

<template>
  <div v-if="data" class="stack" style="--gap: 1.25rem">
    <PageHead title="Платформа">
      <a v-if="data.provider === 'testbank' && bank" class="btn ghost" :href="bank" target="_blank" rel="noopener">Пульт тестового банку ↗</a>
    </PageHead>
    <p v-if="data.pending" class="notice warn">
      {{ plural(data.pending, 'організатор чекає', 'організатори чекають', 'організаторів чекають') }} на перевірку.
      <NuxtLink class="link" to="/platform/organizers">Переглянути</NuxtLink>
    </p>
    <p v-if="data.failed_jobs || data.stuck_webhooks" class="notice bad">
      Потрібна увага: задач із помилкою {{ data.failed_jobs }}, необроблених вебхуків {{ data.stuck_webhooks }}.
    </p>
    <div class="tiles">
      <StatTile label="Обіг за 30 днів" :value="money(data.stats.revenue_month)" :note="`${ticketsWord(data.stats.tickets)} усього`" />
      <StatTile label="Дохід платформи" :value="money(data.ledger.revenue)" note="комісії з оплачених замовлень" />
      <StatTile label="Винні організаторам" :value="money(data.ledger.organizer)" :note="`у дорозі ще ${money(data.ledger.payouts)}`" />
      <StatTile label="Організаторів" :value="String(data.organizers)" :note="`подій у продажу: ${data.events}`" />
    </div>

    <section class="card stack">
      <div class="spread">
        <h2>Звірка грошей</h2>
        <span class="badge" :class="allOk ? 'ok' : 'bad'">{{ allOk ? 'Усе сходиться' : 'Є розбіжність' }}</span>
      </div>
      <p class="mute small">Гроші пораховано двічі: за бухгалтерською книгою і за самими замовленнями, платежами та виплатами. Числа мають збігатися до копійки.</p>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Перевірка</th><th class="right">Має бути</th><th class="right">Є</th><th /></tr></thead>
          <tbody>
            <tr v-for="c in data.ledger.checks" :key="c.name">
              <td>{{ c.name }}</td>
              <td class="right num nowrap">{{ isCount(c.name) ? c.expected : money(c.expected) }}</td>
              <td class="right num nowrap">{{ isCount(c.name) ? c.actual : money(c.actual) }}</td>
              <td class="right"><span class="badge" :class="c.ok ? 'ok' : 'bad'">{{ c.ok ? 'Так' : 'Ні' }}</span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="card stack">
      <h2>Обіг за днями</h2>
      <SalesChart :days="data.stats.days" />
    </section>
  </div>
  <div v-else class="skeleton" style="height: 20rem" aria-busy="true" />
</template>

<style scoped>
.tiles {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
}
</style>
