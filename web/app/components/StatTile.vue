<script setup lang="ts">
defineProps<{ label: string; value: string; note?: string }>()
</script>

<template>
  <div class="tile card">
    <div class="small mute">{{ label }}</div>
    <div class="value num">{{ value }}</div>
    <div v-if="note" class="small mute">{{ note }}</div>
  </div>
</template>

<style scoped>
.tile {
  display: grid;
  gap: 0.2rem;
  align-content: start;
}
.value {
  font-family: var(--display);
  font-weight: 700;
  font-size: clamp(1.3rem, 1rem + 1vw, 1.8rem);
  line-height: 1.2;
  white-space: nowrap;
}
</style>
