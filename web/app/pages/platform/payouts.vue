<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
interface Payout { id: string; organizer: string; amount: number; iban: string; status: string; note: string; created_at: string; decided_at: string | null }
const api = useApi()
const toast = useToast()
const { me } = useAuth()
const { items, load } = useList<Payout>(() => '/api/platform/payouts')
const canDecide = computed(() => me.value?.user.platform_role === 'admin')

const chosen = ref<{ payout: Payout; decision: 'pay' | 'reject' } | null>(null)
const open = computed({ get: () => !!chosen.value, set: (v) => !v && (chosen.value = null) })
const note = ref('')
const { busy, message, submit } = useForm()
const decide = () =>
  submit(async () => {
    const { payout, decision } = chosen.value!
    await api(`/api/platform/payouts/${payout.id}/${decision}`, { method: 'POST', body: { note: note.value } })
    toast.ok(decision === 'pay' ? 'Виплату позначено надісланою' : 'Виплату відхилено, гроші повернулися на баланс')
    chosen.value = null
    note.value = ''
    await load()
  })
const tone: Record<string, [string, string]> = { requested: ['Чекає', 'warn'], paid: ['Надіслано', 'ok'], rejected: ['Відхилено', 'bad'] }
</script>

<template>
  <div>
    <PageHead title="Виплати" />
    <p class="mute" style="margin-bottom: 1rem">Переказ організатору робиться в банку вручну. Після переказу натисніть «Надіслано»: сума піде з книги.</p>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Запит</th><th>Організатор</th><th>IBAN</th><th class="right">Сума</th><th>Стан</th><th /></tr></thead>
        <tbody>
          <tr v-for="p in items" :key="p.id">
            <td class="nowrap mute">{{ fmt.full(p.created_at) }}</td>
            <td><b>{{ p.organizer }}</b><div v-if="p.note" class="small mute">{{ p.note }}</div></td>
            <td><code>{{ p.iban }}</code></td>
            <td class="right num nowrap">{{ money(p.amount) }}</td>
            <td><span class="badge" :class="tone[p.status]?.[1]">{{ tone[p.status]?.[0] }}</span></td>
            <td class="right nowrap">
              <template v-if="p.status === 'requested' && canDecide">
                <button class="btn small" @click="chosen = { payout: p, decision: 'pay' }">Надіслано</button>
                <button class="btn quiet small" :aria-label="`Відхилити виплату ${p.organizer}`" @click="chosen = { payout: p, decision: 'reject' }">Відхилити</button>
              </template>
            </td>
          </tr>
          <tr v-if="!items.length"><td colspan="6" class="empty">Запитів на виплату немає.</td></tr>
        </tbody>
      </table>
    </div>
    <ConfirmDialog v-model="open" :title="chosen?.decision === 'pay' ? 'Переказ надіслано?' : 'Відхилити виплату?'" :confirm="chosen?.decision === 'pay' ? 'Так, надіслано' : 'Відхилити'" :danger="chosen?.decision === 'reject'" :busy="busy" @confirm="decide">
      <p v-if="chosen">{{ chosen.payout.organizer }}: {{ money(chosen.payout.amount) }} на <code>{{ chosen.payout.iban }}</code></p>
      <FormField v-slot="f" label="Примітка для організатора"><input :id="f.id" v-model="note" maxlength="500" /></FormField>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
    </ConfirmDialog>
  </div>
</template>
