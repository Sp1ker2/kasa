<script setup lang="ts">
import type { OrderRow } from '~/utils/types'

definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
const api = useApi()
const { base, org } = useCabinet()
const status = ref('')
const q = ref('')
const items = ref<OrderRow[]>([])
const loading = ref(true)
const more = ref(false)
const size = 50

async function load(reset = true) {
  loading.value = true
  const page = await api<OrderRow[]>(`${base.value}/orders`, { query: { status: status.value, q: q.value, limit: size, offset: reset ? 0 : items.value.length } })
  items.value = reset ? page : [...items.value, ...page]
  more.value = page.length === size
  loading.value = false
}
onMounted(load)
watch(status, () => load())
let timer: ReturnType<typeof setTimeout>
watch(q, () => {
  clearTimeout(timer)
  timer = setTimeout(load, 300)
})
const exportUrl = computed(() => `${base.value}/orders.csv?status=${status.value}&q=${encodeURIComponent(q.value)}`)
</script>

<template>
  <div>
    <PageHead title="Замовлення">
      <a class="btn ghost" :href="exportUrl" download>Таблиця для Excel</a>
    </PageHead>
    <div class="row filters">
      <label class="visually-hidden" for="q">Пошук</label>
      <input id="q" v-model.trim="q" class="input grow" type="search" placeholder="Номер, ім’я або пошта" />
      <label class="visually-hidden" for="status">Стан</label>
      <select id="status" v-model="status" class="input" style="width: auto">
        <option value="">Усі, крім неоплачених</option>
        <option v-for="(s, key) in orderStatus" :key="key" :value="key">{{ s.text }}</option>
      </select>
    </div>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Номер</th><th>Покупець</th><th>Подія</th><th class="right">Квитків</th><th class="right">Сума</th><th>Стан</th><th>Створено</th></tr></thead>
        <tbody>
          <tr v-for="o in items" :key="o.id">
            <td><NuxtLink class="rowlink" :to="`/admin/${org}/orders/${o.id}`">{{ o.number }}</NuxtLink></td>
            <td>{{ o.buyer_name }}<div class="small mute">{{ o.buyer_email }}</div></td>
            <td>{{ o.event_title }}</td>
            <td class="right num">{{ o.tickets }}</td>
            <td class="right num nowrap">{{ money(o.total) }}</td>
            <td><span class="badge" :class="orderStatus[o.status]?.tone">{{ orderStatus[o.status]?.text }}</span></td>
            <td class="nowrap mute">{{ fmt.full(o.created_at) }}</td>
          </tr>
          <tr v-if="!loading && !items.length"><td colspan="7" class="empty">Нічого не знайдено.</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="more" style="margin-top: 1rem; text-align: center"><button class="btn ghost" :disabled="loading" @click="load(false)">Показати ще</button></div>
  </div>
</template>

<style scoped>
.filters {
  margin-bottom: 1rem;
}
</style>
