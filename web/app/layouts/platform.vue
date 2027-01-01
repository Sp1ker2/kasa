<script setup lang="ts">
import type { NavItem } from '~/components/AdminShell.vue'

const { me } = useAuth()
const items: NavItem[] = [
  { to: '/platform', label: 'Огляд', icon: 'M3 11l9-8 9 8M5 10v10h14V10', exact: true },
  { to: '/platform/organizers', label: 'Організатори', icon: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2 21a7 7 0 0 1 14 0M17 11a3 3 0 1 0 0-6M22 21a5 5 0 0 0-4-4.900' },
  { to: '/platform/payouts', label: 'Виплати', icon: 'M3 7h18v10H3zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z' },
  { to: '/platform/webhooks', label: 'Вебхуки', icon: 'M4 12h6l2-7 3 14 2-7h3' },
  { to: '/platform/jobs', label: 'Фонові задачі', icon: 'M12 7v5l3 2M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18z' },
  { to: '/platform/emails', label: 'Листи', icon: 'M3 6h18v12H3zM3 7l9 7 9-7' },
  { to: '/platform/audit', label: 'Журнал дій', icon: 'M5 4h14v16H5zM9 8h6M9 12h6M9 16h3' },
]
</script>

<template>
  <AdminShell title="Платформа" :subtitle="me?.user.platform_role === 'admin' ? 'Адміністратор' : 'Підтримка'" :items="items">
    <template #switch>
      <NuxtLink v-for="o in me?.organizers ?? []" :key="o.id" class="link small" :to="`/admin/${o.id}`">→ {{ o.name }}</NuxtLink>
    </template>
    <slot />
  </AdminShell>
</template>
