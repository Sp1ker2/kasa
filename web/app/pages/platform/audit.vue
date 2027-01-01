<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
</script>

<template>
  <div>
    <PageHead title="Журнал дій" />
    <AuditTable path="/api/platform/audit" />
  </div>
</template>
