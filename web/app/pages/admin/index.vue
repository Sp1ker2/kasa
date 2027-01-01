<script setup lang="ts">
// /admin sends each person to where they work.
definePageMeta({ middleware: ['root-only', 'auth'] })
const { me } = useAuth()
const first = me.value?.organizers[0]
if (first) await navigateTo(`/admin/${first.id}${first.role === 'checker' ? '/checkin' : ''}`, { replace: true })
else if (me.value?.user.platform_role) await navigateTo('/platform', { replace: true })
</script>

<template>
  <div class="wrap card empty" style="margin-top: 4rem">
    <h1>У вас ще немає кабінету</h1>
    <p><NuxtLink class="link" to="/start">Створити сторінку організатора</NuxtLink></p>
  </div>
</template>
