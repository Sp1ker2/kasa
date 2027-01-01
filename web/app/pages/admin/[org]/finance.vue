<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface Finance {
  balance: number
  min_payout: number
  iban: string
  fee_bps: number
  statement: { at: string; kind: string; memo: string; amount: number }[]
  payouts: { id: string; amount: number; iban: string; status: string; note: string; created_at: string; decided_at: string | null }[]
}
const api = useApi()
const toast = useToast()
const { base, org } = useCabinet()
const data = ref<Finance | null>(null)
const load = async () => (data.value = await api<Finance>(`${base.value}/finance`))
onMounted(load)

const amount = ref('')
const { busy, errors, message, submit } = useForm()
const request = () =>
  submit(async () => {
    await api(`${base.value}/payouts`, { method: 'POST', body: { amount: Math.round(Number(amount.value.replace(',', '.')) * 100) || 0 } })
    amount.value = ''
    toast.ok('Запит на виплату надіслано')
    await load()
  })
const all = () => (amount.value = String((data.value?.balance ?? 0) / 100))
const tone: Record<string, [string, string]> = { requested: ['Чекає', 'warn'], paid: ['Надіслано', 'ok'], rejected: ['Відхилено', 'bad'] }
</script>

<template>
  <div v-if="data" class="stack" style="--gap: 1.5rem">
    <PageHead title="Гроші" />
    <div class="cols">
      <StatTile label="Доступно до виплати" :value="money(data.balance)" :note="`Комісія платформи ${data.fee_bps / 100}% уже врахована`" />
      <form class="card stack" novalidate @submit.prevent="request">
        <h2>Вивести на рахунок</h2>
        <p v-if="!data.iban" class="notice warn">Спершу вкажіть IBAN у <NuxtLink class="link" :to="`/admin/${org}/settings`">налаштуваннях</NuxtLink>.</p>
        <template v-else>
          <p class="small mute">На рахунок <code>{{ data.iban }}</code></p>
          <FormField v-slot="f" label="Сума, ₴" :hint="`Від ${money(data.min_payout)}`" :error="errors.amount">
            <div class="row" style="flex-wrap: nowrap">
              <input :id="f.id" v-model="amount" inputmode="decimal" :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
              <button class="btn ghost" type="button" @click="all">Усе</button>
            </div>
          </FormField>
          <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
          <div><button class="btn" :disabled="busy">Запросити виплату</button></div>
        </template>
      </form>
    </div>

    <section v-if="data.payouts.length" class="stack">
      <h2>Виплати</h2>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Запит</th><th class="right">Сума</th><th>Стан</th><th>Примітка</th></tr></thead>
          <tbody>
            <tr v-for="p in data.payouts" :key="p.id">
              <td class="nowrap">{{ fmt.full(p.created_at) }}</td>
              <td class="right num nowrap">{{ money(p.amount) }}</td>
              <td><span class="badge" :class="tone[p.status]?.[1]">{{ tone[p.status]?.[0] }}</span></td>
              <td class="mute">{{ p.note }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="stack">
      <h2>Рух коштів</h2>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Коли</th><th>Що</th><th class="right">Сума</th></tr></thead>
          <tbody>
            <tr v-for="(line, i) in data.statement" :key="i">
              <td class="nowrap mute">{{ fmt.full(line.at) }}</td>
              <td>{{ line.memo }}</td>
              <td class="right num nowrap" :class="line.amount < 0 ? 'minus' : 'plus'">{{ line.amount > 0 ? '+' : '' }}{{ money(line.amount) }}</td>
            </tr>
            <tr v-if="!data.statement.length"><td colspan="3" class="empty">Тут з’являться продажі, повернення й виплати.</td></tr>
          </tbody>
        </table>
      </div>
    </section>
  </div>
  <div v-else class="skeleton" style="height: 20rem" aria-busy="true" />
</template>

<style scoped>
.cols {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr));
  align-items: start;
}
.plus {
  color: var(--ok);
  font-weight: 700;
}
.minus {
  font-weight: 700;
}
</style>
