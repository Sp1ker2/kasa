<script setup lang="ts">
// A label, a control, a hint and an error, tied together for screen readers.
const props = defineProps<{ label: string; error?: string; hint?: string }>()
const id = useId()
const describedBy = computed(() => (props.error ? `${id}-error` : props.hint ? `${id}-hint` : undefined))
</script>

<template>
  <div class="field" :data-invalid="error ? '' : undefined">
    <label :for="id">{{ label }}</label>
    <slot :id="id" :described-by="describedBy" :invalid="!!error" />
    <div v-if="error" :id="`${id}-error`" class="error" role="alert">{{ error }}</div>
    <div v-else-if="hint" :id="`${id}-hint`" class="hint">{{ hint }}</div>
  </div>
</template>
