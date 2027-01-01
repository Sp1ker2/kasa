<script setup lang="ts">
import type { EventItem } from '~/utils/types'

// The fields of an event, used to create one and to edit one.
const props = defineProps<{ event?: EventItem; submitLabel: string }>()
const emit = defineEmits<{ saved: [event: EventItem] }>()
const api = useApi()
const { base } = useCabinet()

const form = reactive({
  title: props.event?.title ?? '',
  summary: props.event?.summary ?? '',
  description: props.event?.description ?? '',
  category: props.event?.category ?? 'concert',
  venue: props.event?.venue ?? '',
  city: props.event?.city ?? '',
  starts: toLocalInput(props.event?.starts_at ?? null),
  ends: toLocalInput(props.event?.ends_at ?? null),
  cover: props.event?.cover || 'p1',
})
const { busy, errors, message, submit } = useForm()

const save = () =>
  submit(async () => {
    const body = {
      title: form.title, summary: form.summary, description: form.description, category: form.category, venue: form.venue, city: form.city,
      starts_at: fromLocalInput(form.starts) ?? '0001-01-01T00:00:00Z', ends_at: fromLocalInput(form.ends), cover: form.cover,
    }
    const saved = props.event
      ? await api<EventItem>(`${base.value}/events/${props.event.id}`, { method: 'PUT', body })
      : await api<EventItem>(`${base.value}/events`, { method: 'POST', body })
    emit('saved', saved)
  })
const previewDate = computed(() => fromLocalInput(form.starts) ?? new Date().toISOString())
</script>

<template>
  <form class="card stack" novalidate @submit.prevent="save">
    <div class="form-grid">
      <FormField v-slot="f" class="wide" label="Назва" :error="errors.title">
        <input :id="f.id" v-model="form.title" maxlength="120" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" class="wide" label="Одним реченням" hint="Видно в афіші та пошуку" :error="errors.summary">
        <input :id="f.id" v-model="form.summary" maxlength="200" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Початок" hint="За київським часом" :error="errors.starts_at">
        <input :id="f.id" v-model="form.starts" type="datetime-local" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Кінець" hint="Необов’язково" :error="errors.ends_at">
        <input :id="f.id" v-model="form.ends" type="datetime-local" :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Місце" :error="errors.venue">
        <input :id="f.id" v-model="form.venue" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Місто" :error="errors.city">
        <input :id="f.id" v-model="form.city" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Категорія" :error="errors.category">
        <select :id="f.id" v-model="form.category">
          <option v-for="(name, key) in categories" :key="key" :value="key">{{ name }}</option>
        </select>
      </FormField>
      <fieldset class="covers">
        <legend class="label">Обкладинка</legend>
        <div class="options">
          <label v-for="n in 6" :key="n" :class="{ on: form.cover === `p${n}` }">
            <input v-model="form.cover" class="visually-hidden" type="radio" name="cover" :value="`p${n}`" />
            <span class="visually-hidden">Візерунок {{ n }}</span>
            <EventPoster :cover="`p${n}`" title="" :starts-at="previewDate" />
          </label>
        </div>
      </fieldset>
      <FormField v-slot="f" class="wide" label="Опис" :error="errors.description">
        <textarea :id="f.id" v-model="form.description" rows="7" />
      </FormField>
    </div>
    <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
    <div><button class="btn" :disabled="busy"><span v-if="busy" class="spinner" aria-hidden="true" />{{ submitLabel }}</button></div>
  </form>
</template>

<style scoped>
.covers {
  border: 0;
  padding: 0;
  margin: 0;
  min-width: 0;
}
.options {
  display: grid;
  grid-template-columns: repeat(6, 1fr);
  gap: 0.4rem;
  margin-top: 0.3rem;
}
.options label {
  border-radius: 8px;
  overflow: hidden;
  cursor: pointer;
  outline: 2px solid transparent;
  outline-offset: 2px;
  transition: outline-color 0.15s, transform 0.15s;
}
.options label.on {
  outline-color: var(--ink);
}
.options label:hover {
  transform: scale(1.05);
}
.options label:has(:focus-visible) {
  outline-color: var(--accent);
}
</style>
