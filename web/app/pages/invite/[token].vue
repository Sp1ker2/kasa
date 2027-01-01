<script setup lang="ts">
definePageMeta({ middleware: 'root-only' })

interface Invite {
  organizer: string
  email: string
  role: string
  has_account: boolean
}

const api = useApi()
const route = useRoute()
const auth = useAuth()
const link = `/api/invites/${route.params.token}`
const invite = ref<Invite | null>(null)
const gone = ref('')
const form = reactive({ name: '', password: '' })
const { busy, errors, message, submit } = useForm()

onMounted(async () => {
  try {
    invite.value = await api<Invite>(link)
    await auth.load()
  } catch (e) {
    gone.value = problemOf(e).message
  }
})

const signedInAsInvited = computed(() => auth.me.value?.user.email.toLowerCase() === invite.value?.email.toLowerCase())

const accept = () =>
  submit(async () => {
    await api(link, { method: 'POST', body: form })
    await auth.load(true)
    await navigateTo('/admin')
  })
useHead({ title: 'Запрошення · Каса' })
</script>

<template>
  <div class="wrap stack" style="max-width: 27rem">
    <div v-if="gone" class="card empty">
      <h1>Запрошення не діє</h1>
      <p>{{ gone }}</p>
    </div>
    <template v-else-if="invite">
      <h1>Вас запрошують до команди</h1>
      <p>
        «{{ invite.organizer }}» кличе вас як <b>{{ roles[invite.role]?.toLowerCase() }}</b>. Запрошення надіслано на {{ invite.email }}.
      </p>
      <form class="card stack" novalidate @submit.prevent="accept">
        <template v-if="!invite.has_account">
          <FormField v-slot="f" label="Ваше ім’я" :error="errors.name">
            <input :id="f.id" v-model="form.name" autocomplete="name" required />
          </FormField>
          <FormField v-slot="f" label="Придумайте пароль" hint="Щонайменше 10 символів" :error="errors.password">
            <input :id="f.id" v-model="form.password" type="password" autocomplete="new-password" required />
          </FormField>
        </template>
        <p v-else-if="!signedInAsInvited" class="notice">
          У вас уже є обліковий запис. <NuxtLink class="link" :to="{ path: '/login', query: { next: route.fullPath } }">Увійдіть</NuxtLink> як {{ invite.email }}.
        </p>
        <p v-if="message" class="notice bad" role="alert">{{ message }}</p>
        <button class="btn block" :disabled="busy || (invite.has_account && !signedInAsInvited)">Прийняти запрошення</button>
      </form>
    </template>
  </div>
</template>
