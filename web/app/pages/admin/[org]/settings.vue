<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
const api = useApi()
const toast = useToast()
const { base, cabinet, org } = useCabinet()
const o = cabinet.value!.organizer
const form = reactive({ name: o.name, description: o.description, contact_email: o.contact_email, accent: o.accent, iban: o.iban })
const { busy, errors, message, submit } = useForm()
const save = () =>
  submit(async () => {
    await api(base.value, { method: 'PATCH', body: form })
    await loadCabinet(org.value, true)
    toast.ok('Збережено')
  })

const pass = reactive({ current: '', new: '' })
const passForm = useForm()
const changePassword = () =>
  passForm.submit(async () => {
    await api('/api/auth/password', { method: 'POST', body: pass })
    pass.current = pass.new = ''
    toast.ok('Пароль змінено. На інших пристроях потрібно увійти знову')
  })
</script>

<template>
  <div class="stack" style="--gap: 1.5rem">
    <PageHead title="Налаштування" />
    <form class="card stack" novalidate @submit.prevent="save">
      <h2>Сторінка організатора</h2>
      <div class="form-grid">
        <FormField v-slot="f" label="Назва" :error="errors.name"><input :id="f.id" v-model="form.name" /></FormField>
        <FormField v-slot="f" label="Пошта для покупців" :error="errors.contact_email"><input :id="f.id" v-model="form.contact_email" type="email" /></FormField>
        <FormField v-slot="f" class="wide" label="Про вас" :error="errors.description"><textarea :id="f.id" v-model="form.description" rows="4" /></FormField>
        <FormField v-slot="f" label="Колір сторінки" hint="Кнопки й афіші на вашому сайті" :error="errors.accent">
          <div class="row">
            <input :id="f.id" v-model="form.accent" type="color" class="swatch" :aria-describedby="f.describedBy" />
            <span class="sample" :style="{ background: form.accent, color: onAccent(form.accent) }">Купити квиток</span>
          </div>
        </FormField>
        <FormField v-slot="f" label="IBAN для виплат" hint="UA і 27 цифр" :error="errors.iban">
          <input :id="f.id" v-model="form.iban" autocapitalize="characters" spellcheck="false" :aria-invalid="f.invalid" :aria-describedby="f.describedBy" />
        </FormField>
      </div>
      <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
      <div><button class="btn" :disabled="busy">Зберегти</button></div>
    </form>

    <form class="card stack" novalidate @submit.prevent="changePassword">
      <h2>Ваш пароль</h2>
      <div class="form-grid">
        <FormField v-slot="f" label="Поточний" :error="passForm.errors.value.current"><input :id="f.id" v-model="pass.current" type="password" autocomplete="current-password" /></FormField>
        <FormField v-slot="f" label="Новий" hint="Щонайменше 10 символів" :error="passForm.errors.value.new"><input :id="f.id" v-model="pass.new" type="password" autocomplete="new-password" :aria-describedby="f.describedBy" /></FormField>
      </div>
      <p v-if="passForm.message.value" class="notice bad" role="alert">{{ passForm.message.value }}</p>
      <div><button class="btn ghost" :disabled="passForm.busy.value">Змінити пароль</button></div>
    </form>
  </div>
</template>

<style scoped>
.swatch {
  width: 56px;
  height: 44px;
  padding: 2px;
  border: 1px solid var(--line-strong);
  border-radius: var(--radius-s);
  background: var(--raised);
  cursor: pointer;
}
.sample {
  padding: 0.55rem 1rem;
  border-radius: var(--radius-s);
  font-weight: 700;
}
</style>
