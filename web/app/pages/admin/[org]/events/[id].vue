<script setup lang="ts">
import type { EventItem, Seat, TicketType } from '~/utils/types'

definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
const api = useApi()
const route = useRoute()
const toast = useToast()
const { base, org, cabinet } = useCabinet()
const link = computed(() => `${base.value}/events/${route.params.id}`)

const event = ref<EventItem | null>(null)
const types = ref<TicketType[]>([])
const seats = ref<Seat[]>([])
async function load() {
  const res = await api<{ event: EventItem; types: TicketType[]; seats: Seat[] }>(link.value)
  event.value = res.event
  types.value = res.types
  seats.value = res.seats
}
function hallSaved(hall: { types: TicketType[]; seats: Seat[] }) {
  types.value = hall.types
  seats.value = hall.seats
}
onMounted(load)
const publicUrl = computed(() => `${cabinet.value?.url}/e/${event.value?.slug}`)

// ── Status ──────────────────────────────────────────────────────────────
const statusForm = useForm()
const askCancel = ref(false)
const setStatus = (status: string) =>
  statusForm.submit(async () => {
    event.value = await api<EventItem>(`${link.value}/status`, { method: 'POST', body: { status } })
    askCancel.value = false
    toast.ok(status === 'published' ? 'Подія в продажу' : status === 'draft' ? 'Знято з продажу' : 'Подію скасовано')
  })
const remove = () =>
  statusForm.submit(async () => {
    await api(link.value, { method: 'DELETE' })
    await navigateTo(`/admin/${org.value}/events`)
  })

// ── Ticket types ────────────────────────────────────────────────────────
const blank = { id: '', name: '', description: '', price: '', capacity: '', max_per_order: 10, seated: false }
const editing = ref<typeof blank | null>(null)
const typeForm = useForm()
const dialogOpen = computed({ get: () => !!editing.value, set: (v) => !v && (editing.value = null) })

function edit(t?: TicketType) {
  typeForm.errors.value = {}
  typeForm.message.value = ''
  editing.value = t ? { id: t.id, name: t.name, description: t.description, price: String(t.price / 100), capacity: String(t.capacity), max_per_order: t.max_per_order, seated: t.seated } : { ...blank }
}
const saveType = () =>
  typeForm.submit(async () => {
    const t = editing.value!
    const body = {
      name: t.name, description: t.description, max_per_order: Number(t.max_per_order),
      price: Math.round(Number(String(t.price).replace(',', '.')) * 100) || 0, capacity: Number(t.capacity) || 0, position: types.value.length,
    }
    await api(`${link.value}/types${t.id ? `/${t.id}` : ''}`, { method: t.id ? 'PUT' : 'POST', body })
    editing.value = null
    await load()
    toast.ok('Квитки збережено')
  })
async function removeType(t: TicketType) {
  try {
    await api(`${link.value}/types/${t.id}`, { method: 'DELETE' })
    await load()
  } catch (e) {
    toast.bad(problemOf(e).message)
  }
}
</script>

<template>
  <div v-if="event" class="stack" style="--gap: 1.5rem">
    <PageHead :title="event.title" :back="`/admin/${org}/events`" back-label="Події">
      <span class="badge" :class="{ ok: event.status === 'published', bad: event.status === 'cancelled' }">
        {{ event.status === 'published' ? 'У продажу' : event.status === 'draft' ? 'Чернетка' : 'Скасовано' }}
      </span>
      <a v-if="event.status === 'published'" class="btn ghost small" :href="publicUrl" target="_blank" rel="noopener">Сторінка події ↗</a>
      <NuxtLink class="btn ghost small" :to="`/admin/${org}/checkin?event=${event.id}`">Вхід і гості</NuxtLink>
      <button v-if="event.status === 'draft'" class="btn" :disabled="statusForm.busy.value" @click="setStatus('published')">Опублікувати</button>
    </PageHead>
    <p v-if="statusForm.message.value" class="notice bad" role="alert">{{ statusForm.message.value }}</p>

    <section class="stack">
      <div class="spread">
        <h2>Квитки</h2>
        <button class="btn small" @click="edit()">Додати вид квитків</button>
      </div>
      <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
        <table class="data">
          <thead><tr><th>Назва</th><th class="right">Ціна</th><th class="right">Усього</th><th class="right">Продано</th><th class="right">У кошиках</th><th /></tr></thead>
          <tbody>
            <tr v-for="t in types" :key="t.id">
              <td>
                <b>{{ t.name }}</b>
                <div v-if="t.description" class="small mute">{{ t.description }}</div>
                <div v-if="t.seated" class="small mute">Місця на схемі зали</div>
              </td>
              <td class="right num nowrap">{{ t.price ? money(t.price) : 'Вільний' }}</td>
              <td class="right num">{{ t.capacity }}</td>
              <td class="right num">{{ t.sold }}</td>
              <td class="right num">{{ t.held }}</td>
              <td class="right nowrap">
                <button class="btn quiet small" @click="edit(t)">Змінити</button>
                <button v-if="!t.sold && !t.held" class="btn quiet small" :aria-label="`Видалити ${t.name}`" @click="removeType(t)">Видалити</button>
              </td>
            </tr>
            <tr v-if="!types.length"><td colspan="6" class="empty">Додайте хоча б один вид квитків, щоб опублікувати подію.</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="stack" aria-labelledby="hall-title">
      <h2 id="hall-title">Зала</h2>
      <HallEditor :types="types" :seats="seats" :link="link" @saved="hallSaved" />
    </section>

    <section class="stack">
      <h2>Опис події</h2>
      <EventForm :key="event.id" :event="event" submit-label="Зберегти" @saved="(e) => ((event = e), toast.ok('Збережено'))" />
    </section>

    <section v-if="event.status !== 'cancelled'" class="card stack danger-zone">
      <h2>Зупинити продаж</h2>
      <div class="row">
        <button v-if="event.status === 'published'" class="btn ghost" :disabled="statusForm.busy.value" @click="setStatus('draft')">Зняти з продажу</button>
        <button class="btn ghost" @click="askCancel = true">Скасувати подію</button>
        <button v-if="event.status === 'draft'" class="btn ghost" :disabled="statusForm.busy.value" @click="remove">Видалити чернетку</button>
      </div>
      <p class="small mute">Зняти з продажу можна, доки ніхто не купив. Скасовану подію не відновити; гроші покупцям повертайте в розділі «Замовлення».</p>
    </section>

    <ConfirmDialog v-model="askCancel" title="Скасувати подію?" confirm="Так, скасувати" danger :busy="statusForm.busy.value" @confirm="setStatus('cancelled')">
      <p>Продаж зупиниться назавжди. Це не повертає гроші автоматично.</p>
    </ConfirmDialog>

    <ConfirmDialog v-model="dialogOpen" :title="editing?.id ? 'Змінити квитки' : 'Новий вид квитків'" confirm="Зберегти" :busy="typeForm.busy.value" @confirm="saveType">
      <div v-if="editing" class="form-grid">
        <FormField v-slot="f" class="wide" label="Назва" :error="typeForm.errors.value.name">
          <input :id="f.id" v-model="editing.name" placeholder="Партер" required />
        </FormField>
        <FormField v-slot="f" label="Ціна, ₴" hint="0: вільний вхід" :error="typeForm.errors.value.price">
          <input :id="f.id" v-model="editing.price" inputmode="decimal" :aria-describedby="f.describedBy" />
        </FormField>
        <FormField v-slot="f" label="Кількість" :hint="editing.seated ? 'Стільки місць на схемі зали' : '0, якщо місця намалюєте на схемі'" :error="typeForm.errors.value.capacity">
          <input :id="f.id" v-model="editing.capacity" inputmode="numeric" :disabled="editing.seated" :aria-describedby="f.describedBy" />
        </FormField>
        <FormField v-slot="f" label="В одні руки" :error="typeForm.errors.value.max_per_order">
          <input :id="f.id" v-model="editing.max_per_order" type="number" min="1" max="50" />
        </FormField>
        <FormField v-slot="f" class="wide" label="Пояснення" :error="typeForm.errors.value.description">
          <input :id="f.id" v-model="editing.description" placeholder="Ряди 1–4" />
        </FormField>
      </div>
      <p v-if="typeForm.message.value" class="notice bad" role="alert">{{ typeForm.message.value }}</p>
    </ConfirmDialog>
  </div>
  <div v-else class="skeleton" style="height: 20rem" aria-busy="true" />
</template>

<style scoped>
.danger-zone {
  border-style: dashed;
}
</style>
