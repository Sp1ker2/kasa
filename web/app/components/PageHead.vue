<script setup lang="ts">
const props = defineProps<{ title: string; back?: string; backLabel?: string }>()
useHead({ title: () => `${props.title} · Каса` })
</script>

<template>
  <header class="head">
    <NuxtLink v-if="back" :to="back" class="link small">← {{ backLabel ?? 'Назад' }}</NuxtLink>
    <div class="spread">
      <h1>{{ title }}</h1>
      <div class="row"><slot /></div>
    </div>
  </header>
</template>

<style scoped>
.head {
  display: grid;
  gap: 0.4rem;
  margin-bottom: 1.5rem;
}
h1 {
  font-size: clamp(1.35rem, 1.1rem + 1vw, 1.9rem);
}
</style>
