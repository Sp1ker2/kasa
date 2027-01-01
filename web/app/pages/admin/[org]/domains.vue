<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface Domain {
  id: string
  hostname: string
  status: 'pending' | 'verified'
  last_error: string
  checked_at: string | null
  records: { type: string; name: string; value: string }[]
}
const api = useApi()
const toast = useToast()
const { base, cabinet } = useCabinet()
const { items, load } = useList<Domain>(() => `${base.value}/domains`)
const hostname = ref('')
const { busy, errors, message, submit } = useForm()
const add = () =>
  submit(async () => {
    await api(`${base.value}/domains`, { method: 'POST', body: { hostname: hostname.value } })
    hostname.value = ''
    await load()
  })
const checking = ref('')
async function verify(d: Domain) {
  checking.value = d.id
  try {
    const fresh = await api<Domain>(`${base.value}/domains/${d.id}/verify`, { method: 'POST' })
    if (fresh.status === 'verified') toast.ok(`${d.hostname} підключено`)
    else toast.bad(fresh.last_error)
    await load()
  } finally {
    checking.value = ''
  }
}
async function remove(d: Domain) {
  await api(`${base.value}/domains/${d.id}`, { method: 'DELETE' })
  await load()
}
async function copy(text: string) {
  await navigator.clipboard.writeText(text)
  toast.ok('Скопійовано')
}
</script>

<template>
  <div class="stack" style="--gap: 1.5rem">
    <PageHead title="Домен" />
    <section class="card stack">
      <h2>Ваша адреса на Касі</h2>
      <p><a class="link" :href="cabinet?.url" target="_blank" rel="noopener">{{ cabinet?.url }}</a></p>
      <p class="small mute">Працює завжди. Власний домен можна додати на додачу: покупці бачитимуть лише його.</p>
    </section>

    <form class="card stack" novalidate @submit.prevent="add">
      <h2>Підключити свій домен</h2>
      <FormField v-slot="f" label="Домен" hint="Наприклад kvytky.teatr.ua" :error="errors.hostname">
        <div class="row" style="flex-wrap: nowrap">
          <input :id="f.id" v-model.trim="hostname" autocapitalize="none" spellcheck="false" :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
          <button class="btn" :disabled="busy">Додати</button>
        </div>
      </FormField>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
    </form>

    <section v-for="d in items" :key="d.id" class="card stack">
      <div class="spread">
        <h2>{{ d.hostname }}</h2>
        <span class="badge" :class="d.status === 'verified' ? 'ok' : 'warn'">{{ d.status === 'verified' ? 'Підключено' : 'Чекає запису в DNS' }}</span>
      </div>
      <template v-if="d.status !== 'verified'">
        <p>Додайте два записи в панелі, де ви купували домен, і натисніть «Перевірити».</p>
        <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
          <table class="data">
            <thead><tr><th>Тип</th><th>Назва</th><th>Значення</th><th /></tr></thead>
            <tbody>
              <tr v-for="r in d.records" :key="r.type">
                <td><b>{{ r.type }}</b></td><td><code>{{ r.name }}</code></td><td><code>{{ r.value }}</code></td>
                <td class="right"><button class="btn quiet small" :aria-label="`Скопіювати значення ${r.type}`" @click="copy(r.value)">Копіювати</button></td>
              </tr>
            </tbody>
          </table>
        </div>
        <p class="small mute">TXT доводить, що домен ваш. CNAME спрямовує відвідувачів до нас. Сертифікат HTTPS ми отримаємо самі.</p>
        <p v-if="d.last_error" class="notice warn">{{ d.last_error }}</p>
      </template>
      <p v-else>Сайт відкривається за адресою <a class="link" :href="`//${d.hostname}`" target="_blank" rel="noopener">{{ d.hostname }}</a>.</p>
      <div class="row">
        <button class="btn ghost" :disabled="checking === d.id" @click="verify(d)"><span v-if="checking === d.id" class="spinner" aria-hidden="true" />Перевірити</button>
        <button class="btn quiet" :aria-label="`Прибрати ${d.hostname}`" @click="remove(d)">Прибрати</button>
      </div>
    </section>
  </div>
</template>
