<script setup lang="ts">
const { list } = useToast()
</script>

<template>
  <div class="toasts" aria-live="polite">
    <TransitionGroup name="toast">
      <div v-for="toast in list" :key="toast.id" class="toast" :class="toast.kind" role="status">{{ toast.text }}</div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toasts {
  position: fixed;
  inset: auto 1rem 1rem auto;
  z-index: 50;
  display: grid;
  gap: 0.5rem;
  max-width: min(24rem, 100vw - 2rem);
}
.toast {
  padding: 0.75rem 1rem;
  border-radius: var(--radius-s);
  background: var(--ink);
  color: var(--paper);
  font-weight: 600;
  box-shadow: var(--shadow);
}
.toast.bad {
  background: var(--bad);
}
.toast-enter-active,
.toast-leave-active {
  transition: opacity 0.25s, transform 0.25s var(--ease);
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(10px);
}
</style>
