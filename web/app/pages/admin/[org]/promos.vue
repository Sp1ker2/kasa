<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface Promo { id: string; code: string; percent: number; max_uses: number | null; used: number; expires_at: string | null }
const api = useApi()
const toast = useToast()
const { base } = useCabinet()
const { items, load } = useList<Promo>(() => `${base.value}/promos`)
const form = reactive({ code: '', percent: 10, max_uses: '' })
const { busy, errors, message, submit } = useForm()

const create = () =>
  submit(async () => {
    await api(`${base.value}/promos`, { method: 'POST', body: { code: form.code, percent: Number(form.percent), max_uses: form.max_uses ? Number(form.max_uses) : null } })
    form.code = ''
    toast.ok('Промокод створено')
    await load()
  })
async function remove(p: Promo) {
  await api(`${base.value}/promos/${p.id}`, { method: 'DELETE' })
  await load()
}
const closed = (p: Promo) => (p.expires_at && new Date(p.expires_at) < new Date()) || (p.max_uses !== null && p.used >= p.max_uses)
</script>

<template>
  <div class="stack" style="--gap: 1.5rem">
    <PageHead title="Промокоди" />
    <form class="card stack" novalidate @submit.prevent="create">
      <h2>Новий код</h2>
      <div class="form-grid">
        <FormField v-slot="f" label="Код" hint="Латинські літери й цифри" :error="errors.code">
          <input :id="f.id" v-model="form.code" autocapitalize="characters" placeholder="VESNA15" style="text-transform: uppercase" :aria-describedby="f.describedBy" />
        </FormField>
        <FormField v-slot="f" label="Знижка, %" :error="errors.percent">
          <input :id="f.id" v-model="form.percent" type="number" min="1" max="100" />
        </FormField>
        <FormField v-slot="f" label="Скільки разів" hint="Порожньо: без обмежень" :error="errors.max_uses">
          <input :id="f.id" v-model="form.max_uses" inputmode="numeric" :aria-describedby="f.describedBy" />
        </FormField>
      </div>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
      <div><button class="btn" :disabled="busy">Створити</button></div>
    </form>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Код</th><th class="right">Знижка</th><th class="right">Використано</th><th>Стан</th><th /></tr></thead>
        <tbody>
          <tr v-for="p in items" :key="p.id">
            <td><code>{{ p.code }}</code></td>
            <td class="right num">{{ p.percent }}%</td>
            <td class="right num">{{ p.used }}{{ p.max_uses ? ` з ${p.max_uses}` : '' }}</td>
            <td><span class="badge" :class="closed(p) ? '' : 'ok'">{{ closed(p) ? 'Закрито' : 'Діє' }}</span></td>
            <td class="right"><button v-if="!closed(p)" class="btn quiet small" :aria-label="`Закрити ${p.code}`" @click="remove(p)">Закрити</button></td>
          </tr>
          <tr v-if="!items.length"><td colspan="5" class="empty">Промокодів ще немає.</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
