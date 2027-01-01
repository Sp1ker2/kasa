<script setup lang="ts">
import type { Organizer } from '~/utils/types'

definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
type Row = Organizer & { events: number; revenue: number }
const api = useApi()
const toast = useToast()
const { me } = useAuth()
const { items, load } = useList<Row>(() => '/api/platform/organizers')
const canDecide = computed(() => me.value?.user.platform_role === 'admin')
const rootDomain = useRuntimeConfig().public.rootDomain

async function update(o: Row, body: object, done: string) {
  try {
    await api(`/api/platform/organizers/${o.id}`, { method: 'PATCH', body })
    toast.ok(done)
    await load()
  } catch (e) {
    toast.bad(problemOf(e).message)
  }
}
function setFee(o: Row, event: Event) {
  const percent = Number((event.target as HTMLInputElement).value.replace(',', '.'))
  if (Number.isFinite(percent) && Math.round(percent * 100) !== o.fee_bps) update(o, { fee_bps: Math.round(percent * 100) }, `Комісія «${o.name}»: ${percent}%`)
}
const tone: Record<string, [string, string]> = { pending: ['Чекає перевірки', 'warn'], active: ['Працює', 'ok'], blocked: ['Заблоковано', 'bad'] }
</script>

<template>
  <div>
    <PageHead title="Організатори" />
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Організатор</th><th>Стан</th><th class="right">Подій</th><th class="right">Обіг</th><th>Комісія, %</th><th /></tr></thead>
        <tbody>
          <tr v-for="o in items" :key="o.id">
            <td>
              <NuxtLink class="rowlink" :to="`/admin/${o.id}`">{{ o.name }}</NuxtLink>
              <div class="small mute">{{ o.slug }}.{{ rootDomain }} · {{ o.contact_email }}</div>
            </td>
            <td><span class="badge" :class="tone[o.status]?.[1]">{{ tone[o.status]?.[0] }}</span></td>
            <td class="right num">{{ o.events }}</td>
            <td class="right num nowrap">{{ money(o.revenue) }}</td>
            <td>
              <label class="visually-hidden" :for="`fee-${o.id}`">Комісія {{ o.name }}</label>
              <input :id="`fee-${o.id}`" class="input fee" :value="o.fee_bps / 100" inputmode="decimal" :disabled="!canDecide" @change="setFee(o, $event)" />
            </td>
            <td class="right nowrap">
              <template v-if="canDecide">
                <button v-if="o.status !== 'active'" class="btn small" @click="update(o, { status: 'active' }, `«${o.name}» може продавати`)">{{ o.status === 'pending' ? 'Підтвердити' : 'Розблокувати' }}</button>
                <button v-if="o.status !== 'blocked'" class="btn quiet small" :aria-label="`Заблокувати ${o.name}`" @click="update(o, { status: 'blocked' }, `«${o.name}» заблоковано`)">Заблокувати</button>
              </template>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.fee {
  width: 4.5rem;
  min-height: 36px;
  padding: 0.25rem 0.5rem;
}
</style>
