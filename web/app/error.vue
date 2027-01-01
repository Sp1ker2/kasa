<script setup lang="ts">
import type { NuxtError } from '#app'

const props = defineProps<{ error: NuxtError }>()
const notFound = computed(() => props.error.statusCode === 404)
const { theme } = useTheme()
useHead({ htmlAttrs: { 'data-theme': theme }, title: notFound.value ? 'Не знайдено · Каса' : 'Помилка · Каса' })
</script>

<template>
  <main class="oops">
    <p class="num">{{ error.statusCode }}</p>
    <h1>{{ notFound ? error.message || 'Такої сторінки немає' : 'Щось пішло не так' }}</h1>
    <p class="mute">{{ notFound ? 'Можливо, подію вже прибрали з афіші або в адресі помилка.' : 'Ми вже знаємо про це. Спробуйте оновити сторінку.' }}</p>
    <button class="btn" @click="clearError({ redirect: '/' })">На головну</button>
  </main>
</template>

<style scoped>
.oops {
  min-height: 100dvh;
  display: grid;
  place-content: center;
  justify-items: center;
  gap: 1rem;
  padding: 2rem;
  text-align: center;
}
.num {
  font-family: var(--display);
  font-weight: 800;
  font-size: clamp(4rem, 20vw, 9rem);
  line-height: 1;
  color: var(--accent);
}
</style>
