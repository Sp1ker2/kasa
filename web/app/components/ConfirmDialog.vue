<script setup lang="ts">
// A native <dialog>: it traps focus, closes on Esc and dims the page by itself.
const props = defineProps<{ title: string; confirm: string; danger?: boolean; busy?: boolean }>()
const emit = defineEmits<{ confirm: [] }>()
const open = defineModel<boolean>({ default: false })
const dialog = ref<HTMLDialogElement>()

watch(open, (value) => {
  if (value) dialog.value?.showModal()
  else dialog.value?.close()
})
</script>

<template>
  <dialog ref="dialog" class="dialog" @close="open = false" @click.self="open = false">
    <form class="stack" method="dialog" @submit.prevent="emit('confirm')">
      <h2>{{ props.title }}</h2>
      <slot />
      <div class="row end">
        <button class="btn ghost" type="button" @click="open = false">Скасувати</button>
        <button class="btn" :class="{ danger }" :disabled="busy"><span v-if="busy" class="spinner" aria-hidden="true" />{{ confirm }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.dialog {
  width: min(30rem, 100vw - 2rem);
  padding: 1.5rem;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
  color: var(--ink);
  box-shadow: var(--shadow);
}
.dialog::backdrop {
  background: rgb(0 0 0 / 0.45);
  backdrop-filter: blur(2px);
}
.dialog[open] {
  animation: rise 0.25s var(--ease);
}
.end {
  justify-content: flex-end;
}
</style>
