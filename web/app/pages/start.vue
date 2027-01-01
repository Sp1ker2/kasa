<script setup lang="ts">
definePageMeta({ middleware: 'root-only' })

const api = useApi()
const auth = useAuth()
const rootDomain = useRuntimeConfig().public.rootDomain
const form = reactive({ organizer: '', slug: '', name: '', email: '', password: '' })
const { busy, errors, message, submit } = useForm()

// The address follows the name until the person edits it by hand.
const touched = ref(false)
const letters: Record<string, string> = {
  а: 'a', б: 'b', в: 'v', г: 'h', ґ: 'g', д: 'd', е: 'e', є: 'ye', ж: 'zh', з: 'z', и: 'y', і: 'i', ї: 'yi', й: 'y', к: 'k', л: 'l', м: 'm',
  н: 'n', о: 'o', п: 'p', р: 'r', с: 's', т: 't', у: 'u', ф: 'f', х: 'kh', ц: 'ts', ч: 'ch', ш: 'sh', щ: 'shch', ь: '', ю: 'yu', я: 'ya',
}
watch(
  () => form.organizer,
  (name) => {
    if (touched.value) return
    form.slug = [...name.toLowerCase()]
      .map((c) => letters[c] ?? (/[a-z0-9]/.test(c) ? c : '-'))
      .join('')
      .replace(/-+/g, '-')
      .replace(/^-|-$/g, '')
      .slice(0, 32)
  },
)

const register = () =>
  submit(async () => {
    const res = await api<{ organizer: { id: string } }>('/api/auth/register', { method: 'POST', body: form })
    await auth.load(true)
    await navigateTo(`/admin/${res.organizer.id}`)
  })

useSeoMeta({ title: 'Продавайте квитки на Касі', description: 'Власна сторінка з афішею, оплата карткою, квитки з QR-кодом і сканер на вході.' })
const points = [
  ['Своя адреса', 'Сторінка на вашому піддомені за хвилину. Є власний домен? Підключіть його.'],
  ['Оплата карткою', 'Покупець платить на сторінці банку. Гроші видно на балансі одразу.'],
  ['Квитки з QR', 'Надходять на пошту самі. На вході їх сканує телефон контролера.'],
  ['Команда й ролі', 'Менеджер бачить продажі, контролер лише сканує. Кожна дія записується.'],
]
</script>

<template>
  <div class="wrap columns">
    <section class="stack rise" style="--gap: 1.5rem">
      <h1>Продавайте квитки <em>під власним іменем</em></h1>
      <p class="lead">Каса дає організаторам сторінку з афішею, прийом оплати і контроль на вході. Комісія 5% лише з проданих квитків.</p>
      <ul class="points">
        <li v-for="([title, text], i) in points" :key="title" class="rise" :style="{ '--i': i + 1 }">
          <b>{{ title }}</b>
          <span class="mute">{{ text }}</span>
        </li>
      </ul>
    </section>

    <form class="card stack rise" style="--i: 2" novalidate @submit.prevent="register">
      <h2>Створити сторінку</h2>
      <FormField v-slot="f" label="Назва організатора" :error="errors.organizer">
        <input :id="f.id" v-model="form.organizer" autocomplete="organization" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Адреса сторінки" :hint="`${form.slug || 'nazva'}.${rootDomain}`" :error="errors.slug">
        <input :id="f.id" v-model="form.slug" autocapitalize="none" spellcheck="false" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" @input="touched = true" />
      </FormField>
      <FormField v-slot="f" label="Ваше ім’я" :error="errors.name">
        <input :id="f.id" v-model="form.name" autocomplete="name" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Електронна пошта" :error="errors.email">
        <input :id="f.id" v-model="form.email" type="email" autocomplete="email" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <FormField v-slot="f" label="Пароль" hint="Щонайменше 10 символів" :error="errors.password">
        <input :id="f.id" v-model="form.password" type="password" autocomplete="new-password" required :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
      </FormField>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
      <button class="btn block" :disabled="busy"><span v-if="busy" class="spinner" aria-hidden="true" />Створити</button>
      <p class="small mute">Уже маєте кабінет? <NuxtLink class="link" to="/login">Увійти</NuxtLink></p>
    </form>
  </div>
</template>

<style scoped>
.columns {
  display: grid;
  gap: 2.5rem;
  grid-template-columns: minmax(0, 1fr) minmax(0, 26rem);
  align-items: start;
}
h1 em {
  font-style: normal;
  color: var(--accent-text);
}
.lead {
  font-size: 1.15rem;
  color: var(--mute);
}
.points {
  list-style: none;
  padding: 0;
  margin: 0;
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
}
.points li {
  display: grid;
  gap: 0.25rem;
  padding-left: 1rem;
  border-left: 3px solid var(--accent);
}
@media (max-width: 860px) {
  .columns {
    grid-template-columns: 1fr;
  }
}
</style>
