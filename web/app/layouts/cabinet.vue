<script setup lang="ts">
import type { NavItem } from '~/components/AdminShell.vue'

const { me } = useAuth()
const { cabinet, org, isOwner, isStaff } = useCabinet()

const icons = {
  home: 'M3 11l9-8 9 8M5 10v10h14V10',
  events: 'M4 6h16v14H4zM4 10h16M8 3v4M16 3v4',
  orders: 'M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6',
  promo: 'M3 12l9-9h9v9l-9 9zM16 8h.01',
  scan: 'M4 8V4h4M16 4h4v4M20 16v4h-4M8 20H4v-4M4 12h16',
  money: 'M3 7h18v10H3zM12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6z',
  team: 'M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2 21a7 7 0 0 1 14 0M17 11a3 3 0 1 0 0-6M22 21a5 5 0 0 0-4-4.900',
  globe: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18',
  gear: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM4 12h2M18 12h2M12 4v2M12 18v2M6.300 6.300l1.400 1.400M16.300 16.300l1.400 1.400M6.300 17.700l1.400-1.400M16.300 7.700l1.400-1.400',
  log: 'M5 4h14v16H5zM9 8h6M9 12h6M9 16h3',
}

const items = computed<NavItem[]>(() => {
  const at = `/admin/${org.value}`
  const list: NavItem[] = []
  if (isStaff.value) list.push({ to: at, label: 'Огляд', icon: icons.home, exact: true })
  list.push({ to: `${at}/events`, label: 'Події', icon: icons.events })
  if (isStaff.value) list.push({ to: `${at}/orders`, label: 'Замовлення', icon: icons.orders }, { to: `${at}/promos`, label: 'Промокоди', icon: icons.promo })
  list.push({ to: `${at}/checkin`, label: 'Вхід', icon: icons.scan })
  if (isOwner.value)
    list.push(
      { to: `${at}/finance`, label: 'Гроші', icon: icons.money },
      { to: `${at}/team`, label: 'Команда', icon: icons.team },
      { to: `${at}/domains`, label: 'Домен', icon: icons.globe },
      { to: `${at}/settings`, label: 'Налаштування', icon: icons.gear },
      { to: `${at}/audit`, label: 'Журнал дій', icon: icons.log },
    )
  return list
})
const others = computed(() => me.value?.organizers.filter((o) => o.id !== org.value) ?? [])
</script>

<template>
  <AdminShell v-if="cabinet" :title="cabinet.organizer.name" :subtitle="roles[cabinet.role]" :items="items" :accent="cabinet.organizer.accent">
    <template #switch>
      <a class="link small" :href="cabinet.url" target="_blank" rel="noopener">Відкрити сайт ↗</a>
      <NuxtLink v-for="o in others" :key="o.id" class="link small" :to="`/admin/${o.id}`">→ {{ o.name }}</NuxtLink>
      <NuxtLink v-if="me?.user.platform_role" class="link small" to="/platform">→ Платформа</NuxtLink>
    </template>
    <p v-if="cabinet.organizer.status === 'pending'" class="notice warn" style="margin-bottom: 1rem">
      Сторінка на перевірці. Готуйте події вже зараз: опублікувати їх можна буде, щойно платформа підтвердить організатора.
    </p>
    <p v-else-if="cabinet.organizer.status === 'blocked'" class="notice bad" style="margin-bottom: 1rem">Продаж призупинено платформою. Напишіть нам, щоб з’ясувати причину.</p>
    <slot />
  </AdminShell>
</template>
