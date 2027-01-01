<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
const { base } = useCabinet()
</script>

<template>
  <div>
    <PageHead title="Журнал дій" />
    <p class="mute" style="margin-bottom: 1rem">Кожна зміна в кабінеті записується. Записи не можна змінити чи видалити.</p>
    <AuditTable :path="`${base}/audit`" />
  </div>
</template>
