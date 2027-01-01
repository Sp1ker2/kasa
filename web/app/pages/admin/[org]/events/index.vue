<script setup lang="ts">
import type { EventItem } from '~/utils/types'

definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
type Row = EventItem & { sold: number; capacity: number; revenue: number }
const { base, org, isStaff } = useCabinet()
const { items, loading } = useList<Row>(() => `${base.value}/events`)
const tone: Record<string, [string, string]> = { draft: ['Чернетка', ''], published: ['У продажу', 'ok'], cancelled: ['Скасовано', 'bad'] }
</script>

<template>
  <div>
    <PageHead title="Події">
      <NuxtLink v-if="isStaff" class="btn" :to="`/admin/${org}/events/new`">Нова подія</NuxtLink>
    </PageHead>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Подія</th><th>Коли</th><th>Стан</th><th>Продано</th><th class="right">Виторг</th></tr></thead>
        <tbody>
          <tr v-for="e in items" :key="e.id">
            <td>
              <NuxtLink class="rowlink" :to="isStaff ? `/admin/${org}/events/${e.id}` : `/admin/${org}/checkin?event=${e.id}`">{{ e.title }}</NuxtLink>
              <div class="small mute">{{ e.venue }}, {{ e.city }}</div>
            </td>
            <td class="nowrap">{{ fmt.full(e.starts_at) }}</td>
            <td><span class="badge" :class="tone[e.status]?.[1]">{{ tone[e.status]?.[0] }}</span></td>
            <td>
              <div class="num nowrap">{{ e.sold }} з {{ e.capacity }}</div>
              <div class="meter" role="presentation"><i :style="{ width: e.capacity ? `${(e.sold / e.capacity) * 100}%` : 0 }" /></div>
            </td>
            <td class="right num nowrap">{{ money(e.revenue) }}</td>
          </tr>
          <tr v-if="!loading && !items.length"><td colspan="5" class="empty">Подій ще немає. Створіть першу: це п’ять хвилин.</td></tr>
          <tr v-if="loading"><td colspan="5"><div class="skeleton" style="height: 2.5rem" /></td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<style scoped>
.meter {
  width: 7rem;
  height: 6px;
  margin-top: 4px;
  border-radius: 3px;
  background: var(--line);
  overflow: hidden;
}
.meter i {
  display: block;
  height: 100%;
  border-radius: 3px;
  background: var(--accent);
}
</style>
