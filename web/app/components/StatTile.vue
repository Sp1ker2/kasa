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
  container-type: inline-size; /* the number sizes itself to the tile, not the window */
  display: grid;
  gap: 0.2rem;
  align-content: start;
}
.value {
  font-family: var(--display);
  font-weight: 700;
  font-size: clamp(1.15rem, 11.5cqi, 1.8rem);
  line-height: 1.2;
  white-space: nowrap;
}
</style>
