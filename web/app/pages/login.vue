<script setup lang="ts">
definePageMeta({ middleware: 'root-only' })

const api = useApi()
const route = useRoute()
const auth = useAuth()
const form = reactive({ email: '', password: '' })
const { busy, message, submit } = useForm()

// Only a path on our own site may follow a sign-in: "next=//evil.example"
// would otherwise send a person away with a fresh session.
const next = computed(() => {
  const path = String(route.query.next ?? '')
  return path.startsWith('/') && !path.startsWith('//') ? path : '/admin'
})

const login = () =>
  submit(async () => {
    await api('/api/auth/login', { method: 'POST', body: form })
    await auth.load(true)
    await navigateTo(next.value)
  })

function fill(email: string, password: string) {
  form.email = email
  form.password = password
}
useHead({ title: 'Вхід · Каса' })
</script>

<template>
  <div class="wrap auth stack">
    <h1>Вхід до кабінету</h1>
    <form class="card stack" novalidate @submit.prevent="login">
      <FormField v-slot="f" label="Електронна пошта">
        <input :id="f.id" v-model="form.email" type="email" autocomplete="username" required />
      </FormField>
      <FormField v-slot="f" label="Пароль">
        <input :id="f.id" v-model="form.password" type="password" autocomplete="current-password" required />
      </FormField>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
      <button class="btn block" :disabled="busy"><span v-if="busy" class="spinner" aria-hidden="true" />Увійти</button>
    </form>
    <p class="mute">Ще не продаєте на Касі? <NuxtLink class="link" to="/start">Створити сторінку організатора</NuxtLink></p>

    <section class="card stack demo" aria-labelledby="demo">
      <h2 id="demo">Подивитися без реєстрації</h2>
      <p class="small mute">Це навчальний проєкт. Заходьте в будь-яку роль одним натиском.</p>
      <div class="roles">
        <button class="btn ghost small" type="button" @click="fill('demo@kasa.localhost', 'demo-demo-demo')">Власник «Джаз на даху»</button>
        <button class="btn ghost small" type="button" @click="fill('manager@kasa.localhost', 'demo-demo-demo')">Менеджер</button>
        <button class="btn ghost small" type="button" @click="fill('door@kasa.localhost', 'demo-demo-demo')">Контролер на вході</button>
        <button class="btn ghost small" type="button" @click="fill('admin@kasa.localhost', 'admin-admin-admin')">Адміністратор платформи</button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.auth {
  max-width: 27rem;
}
.roles {
  display: grid;
  gap: 0.5rem;
}
.demo {
  border-style: dashed;
}
</style>
