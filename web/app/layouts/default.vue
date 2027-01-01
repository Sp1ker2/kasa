<script setup lang="ts">
// The layout of the shop window. On the platform's host it is "Kasa"; on
// an organizer's host it takes the organizer's name and colour.
const site = await useSite()
const organizer = computed(() => site.value.organizer)
const root = rootUrl('/')

const accent = computed(() =>
  organizer.value ? { '--brand': organizer.value.accent, '--accent': organizer.value.accent, '--on-accent': onAccent(organizer.value.accent) } : {},
)
</script>

<template>
  <div class="shell" :style="accent">
    <a class="skip" href="#main">До змісту</a>
    <header class="top">
      <div class="wrap spread">
        <NuxtLink v-if="organizer" to="/" class="org">{{ organizer.name }}</NuxtLink>
        <NuxtLink v-else to="/" aria-label="Каса, на головну"><KasaLogo /></NuxtLink>
        <nav class="row" aria-label="Головне меню">
          <template v-if="!organizer">
            <NuxtLink class="nav" to="/start">Організаторам</NuxtLink>
            <NuxtLink class="nav" to="/admin">Кабінет</NuxtLink>
          </template>
          <ThemeToggle />
        </nav>
      </div>
    </header>
    <main id="main" class="main"><slot /></main>
    <footer class="foot">
      <div class="wrap spread small mute">
        <span v-if="organizer">Квитки продає <a class="link" :href="root">Каса</a></span>
        <span v-else>Каса. Навчальний проєкт: гроші не справжні</span>
        <span class="row">
          <a v-if="organizer" class="link" :href="root">Усі події</a>
          <NuxtLink v-else class="link" to="/start">Продавати квитки</NuxtLink>
        </span>
      </div>
    </footer>
  </div>
</template>

<style scoped>
.shell {
  min-height: 100dvh;
  display: flex;
  flex-direction: column;
  /* In the dark an organizer's colour is lightened, or it would sink. */
  --accent-soft: color-mix(in oklab, var(--accent) 12%, var(--surface));
}
.skip {
  position: absolute;
  left: 1rem;
  top: -4rem;
  z-index: 10;
  padding: 0.5rem 1rem;
  background: var(--ink);
  color: var(--paper);
  border-radius: var(--radius-s);
}
.skip:focus {
  top: 0.5rem;
}
.top {
  position: sticky;
  top: 0;
  z-index: 5;
  padding: 0.75rem 0;
  background: color-mix(in oklab, var(--paper) 88%, transparent);
  backdrop-filter: blur(10px);
  border-bottom: 1px solid var(--line);
}
.org {
  font-family: var(--display);
  font-weight: 700;
  font-size: 1.1rem;
  text-decoration: none;
  display: inline-flex;
  align-items: center;
  gap: 0.6rem;
}
.org::before {
  content: '';
  width: 0.9rem;
  height: 0.9rem;
  border-radius: 50%;
  background: var(--accent);
}
.nav {
  font-weight: 700;
  text-decoration: none;
  padding: 0.4rem 0.6rem;
  border-radius: var(--radius-s);
}
.nav:hover {
  background: var(--surface);
}
.main {
  flex: 1;
  padding: clamp(1.25rem, 0.5rem + 3vw, 3rem) 0 4rem;
}
.foot {
  padding: 1.5rem 0;
  border-top: 1px solid var(--line);
}
@media (max-width: 480px) {
  .nav {
    padding-inline: 0.3rem;
    font-size: 0.9375rem;
  }
}
</style>
