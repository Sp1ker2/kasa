<script setup lang="ts">
// The frame of both cabinets: a side menu on a wide screen, a drawer on a phone.
export interface NavItem {
  to: string
  label: string
  icon: string // an SVG path, 24×24
  exact?: boolean
}
defineProps<{ title: string; subtitle?: string; items: NavItem[]; accent?: string }>()

const { me, logout } = useAuth()
const open = ref(false)
const route = useRoute()
watch(() => route.fullPath, () => (open.value = false))
</script>

<template>
  <div class="admin" :style="accent ? { '--accent': accent, '--on-accent': onAccent(accent) } : {}">
    <header class="bar">
      <button class="burger" type="button" :aria-expanded="open" aria-controls="side" aria-label="Меню" @click="open = !open">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 7h16M4 12h16M4 17h16" /></svg>
      </button>
      <b class="grow">{{ title }}</b>
      <ThemeToggle />
    </header>

    <aside id="side" class="side" :class="{ open }">
      <NuxtLink to="/" class="brand"><KasaLogo /></NuxtLink>
      <div class="who">
        <b>{{ title }}</b>
        <span v-if="subtitle" class="small mute">{{ subtitle }}</span>
        <slot name="switch" />
      </div>
      <nav aria-label="Розділи кабінету">
        <NuxtLink v-for="item in items" :key="item.to" :to="item.to" class="item" :exact-active-class="item.exact ? 'on' : ''" :active-class="item.exact ? '' : 'on'">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.800" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="item.icon" /></svg>
          {{ item.label }}
        </NuxtLink>
      </nav>
      <div class="me">
        <div class="small grow">
          <b>{{ me?.user.name }}</b>
          <div class="mute email">{{ me?.user.email }}</div>
        </div>
        <ThemeToggle class="wide-only" />
      </div>
      <button class="btn ghost small" type="button" @click="logout">Вийти</button>
    </aside>
    <div v-if="open" class="veil" @click="open = false" />

    <main class="content"><slot /></main>
  </div>
</template>

<style scoped>
.admin {
  min-height: 100dvh;
  display: grid;
  grid-template-columns: 16rem minmax(0, 1fr);
}
.bar {
  display: none;
}
.side {
  position: sticky;
  top: 0;
  height: 100dvh;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 1rem;
  padding: 1.25rem 1rem;
  background: var(--surface);
  border-right: 1px solid var(--line);
}
.brand {
  text-decoration: none;
}
.who {
  display: grid;
  gap: 0.15rem;
  padding: 0.75rem;
  border-radius: var(--radius-s);
  background: var(--accent-soft);
  border-left: 4px solid var(--accent);
}
nav {
  display: grid;
  gap: 2px;
  flex: 1;
  align-content: start;
}
.item {
  display: flex;
  align-items: center;
  gap: 0.7rem;
  padding: 0.55rem 0.75rem;
  border-radius: var(--radius-s);
  text-decoration: none;
  font-weight: 700;
  color: var(--mute);
  transition: background-color 0.12s, color 0.12s;
}
.item:hover {
  background: var(--paper);
  color: var(--ink);
}
.item.on {
  background: var(--ink);
  color: var(--paper);
}
.me {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding-top: 1rem;
  border-top: 1px solid var(--line);
}
.email {
  overflow: hidden;
  text-overflow: ellipsis;
  max-width: 9rem;
}
.content {
  padding: clamp(1rem, 0.5rem + 2vw, 2.25rem);
  min-width: 0;
}
.content > :deep(*) {
  max-width: 72rem;
}
@media (max-width: 900px) {
  .admin {
    grid-template-columns: 1fr;
  }
  .bar {
    position: sticky;
    top: 0;
    z-index: 6;
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.6rem 1rem;
    background: var(--surface);
    border-bottom: 1px solid var(--line);
  }
  .burger {
    width: 44px;
    height: 44px;
    display: grid;
    place-items: center;
    border: 0;
    background: none;
    cursor: pointer;
    border-radius: var(--radius-s);
  }
  .side {
    position: fixed;
    z-index: 8;
    inset: 0 auto 0 0;
    width: min(18rem, 85vw);
    translate: -100% 0;
    visibility: hidden;
    transition: translate 0.25s var(--ease), visibility 0.25s;
  }
  .side.open {
    translate: 0 0;
    visibility: visible;
    box-shadow: var(--shadow);
  }
  .veil {
    position: fixed;
    inset: 0;
    z-index: 7;
    background: rgb(0 0 0 / 0.4);
  }
  .wide-only {
    display: none;
  }
}
</style>
