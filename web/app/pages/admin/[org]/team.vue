<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface Team {
  members: { user_id: string; email: string; name: string; role: string; since: string }[]
  invites: { id: string; email: string; role: string; expires_at: string }[]
}
const api = useApi()
const toast = useToast()
const { base } = useCabinet()
const team = ref<Team>({ members: [], invites: [] })
const load = async () => (team.value = await api<Team>(`${base.value}/team`))
onMounted(load)

const form = reactive({ email: '', role: 'manager' })
const { busy, errors, message, submit } = useForm()
const invite = () =>
  submit(async () => {
    await api(`${base.value}/team`, { method: 'POST', body: form })
    toast.ok(`Запрошення надіслано на ${form.email}`)
    form.email = ''
    await load()
  })
async function act(path: string) {
  try {
    await api(`${base.value}/${path}`, { method: 'DELETE' })
    await load()
  } catch (e) {
    toast.bad(problemOf(e).message)
  }
}
</script>

<template>
  <div class="stack" style="--gap: 1.5rem">
    <PageHead title="Команда" />
    <form class="card stack" novalidate @submit.prevent="invite">
      <h2>Запросити людину</h2>
      <div class="form-grid">
        <FormField v-slot="f" label="Електронна пошта" :error="errors.email">
          <input :id="f.id" v-model="form.email" type="email" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
        </FormField>
        <FormField v-slot="f" label="Роль" :error="errors.role">
          <select :id="f.id" v-model="form.role">
            <option value="manager">Менеджер: події, замовлення, повернення</option>
            <option value="checker">Контролер: лише сканує квитки</option>
          </select>
        </FormField>
      </div>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
      <div><button class="btn" :disabled="busy">Надіслати запрошення</button></div>
    </form>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Людина</th><th>Роль</th><th>У команді з</th><th /></tr></thead>
        <tbody>
          <tr v-for="m in team.members" :key="m.user_id">
            <td><b>{{ m.name }}</b><div class="small mute">{{ m.email }}</div></td>
            <td>{{ roles[m.role] }}</td>
            <td class="mute nowrap">{{ fmt.day(m.since) }}</td>
            <td class="right"><button v-if="m.role !== 'owner'" class="btn quiet small" :aria-label="`Вилучити ${m.name}`" @click="act(`team/${m.user_id}`)">Вилучити</button></td>
          </tr>
          <tr v-for="i in team.invites" :key="i.id">
            <td>{{ i.email }}<div class="small mute">запрошення діє до {{ fmt.day(i.expires_at) }}</div></td>
            <td>{{ roles[i.role] }}</td>
            <td><span class="badge warn">Ще не прийняв</span></td>
            <td class="right"><button class="btn quiet small" :aria-label="`Відкликати запрошення ${i.email}`" @click="act(`invites/${i.id}`)">Відкликати</button></td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
