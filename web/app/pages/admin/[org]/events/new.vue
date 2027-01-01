<script setup lang="ts">
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
const { org } = useCabinet()
const toast = useToast()
</script>

<template>
  <div>
    <PageHead title="Нова подія" :back="`/admin/${org}/events`" back-label="Події" />
    <EventForm submit-label="Створити й перейти до квитків" @saved="(e) => (toast.ok('Подію створено. Тепер додайте квитки'), navigateTo(`/admin/${org}/events/${e.id}`))" />
  </div>
</template>
