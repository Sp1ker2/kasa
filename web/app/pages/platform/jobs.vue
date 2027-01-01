<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
interface Job { id: string; kind: string; run_at: string; attempts: number; last_error: string; done_at: string | null; failed_at: string | null; created_at: string }
const api = useApi()
const toast = useToast()
const { items, load } = useList<Job>(() => '/api/platform/jobs', () => ({ limit: 100 }))
const kinds: Record<string, string> = { 'mail.send': 'Надіслати лист', 'orders.expire': 'Звільнити місця неоплаченого замовлення', 'payments.refund': 'Повернути гроші через банк' }
async function retry(job: Job) {
  await api(`/api/platform/jobs/${job.id}/retry`, { method: 'POST' })
  toast.ok('Задачу запущено знову')
  await load()
}
</script>

<template>
  <div>
    <PageHead title="Фонові задачі"><button class="btn ghost" @click="load">Оновити</button></PageHead>
    <p class="mute" style="margin-bottom: 1rem">Листи, повернення й звільнення місць виконуються у фоні. Невдала задача повторюється сама, щоразу з довшою паузою, до восьми разів.</p>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Створено</th><th>Задача</th><th class="right">Спроб</th><th>Стан</th><th /></tr></thead>
        <tbody>
          <tr v-for="j in items" :key="j.id">
            <td class="nowrap mute">{{ fmt.full(j.created_at) }}</td>
            <td>{{ kinds[j.kind] ?? j.kind }}<div v-if="j.last_error && !j.done_at" class="small mute">{{ j.last_error }}</div></td>
            <td class="right num">{{ j.attempts }}</td>
            <td>
              <span v-if="j.done_at" class="badge ok">Виконано</span>
              <span v-else-if="j.failed_at" class="badge bad">Здалися</span>
              <span v-else class="badge warn">Чекає до {{ fmt.time(j.run_at) }}</span>
            </td>
            <td class="right"><button v-if="j.failed_at" class="btn small" @click="retry(j)">Повторити</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
