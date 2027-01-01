<script setup lang="ts">
const { theme, toggle } = useTheme()
</script>

<template>
  <!-- The switch is a ticket being torn: the stub slides to the other side. -->
  <button class="toggle" type="button" role="switch" :aria-checked="theme === 'dark'" aria-label="Темна тема" @click="toggle">
    <span class="stub" aria-hidden="true">
      <svg viewBox="0 0 24 24" width="14" height="14">
        <path v-if="theme === 'dark'" fill="currentColor" d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.500 10.500z" />
        <g v-else fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round">
          <circle cx="12" cy="12" r="4" fill="currentColor" />
          <path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.400 1.400M17.600 17.600 19 19M5 19l1.400-1.400M17.600 6.400 19 5" />
        </g>
      </svg>
    </span>
  </button>
</template>

<style scoped>
.toggle {
  position: relative;
  width: 58px;
  height: 32px;
  flex: none;
  padding: 0;
  border: 1px solid var(--line-strong);
  border-radius: 8px;
  background:
    radial-gradient(circle at 50% 0, var(--paper) 3px, transparent 3.500px),
    radial-gradient(circle at 50% 100%, var(--paper) 3px, transparent 3.500px),
    repeating-linear-gradient(to bottom, var(--line-strong) 0 3px, transparent 3px 6px) 50% 0 / 1px 100% no-repeat,
    var(--surface);
  cursor: pointer;
}
.stub {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 24px;
  height: 24px;
  display: grid;
  place-items: center;
  border-radius: 5px;
  background: var(--accent);
  color: var(--on-accent);
  transition: translate 0.35s var(--ease), rotate 0.35s var(--ease);
}
[aria-checked='true'] .stub {
  translate: 26px 0;
  rotate: 360deg;
}
</style>
