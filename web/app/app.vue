<script setup lang="ts">
const { theme, saved } = useTheme()

useHead({
  htmlAttrs: { 'data-theme': theme },
  // A first-time visitor has no cookie yet: take the system's choice
  // before the first paint.
  script: saved.value
    ? []
    : [{ innerHTML: `if(matchMedia('(prefers-color-scheme: dark)').matches)document.documentElement.dataset.theme='dark'`, tagPosition: 'head' }],
})

onMounted(() => {
  if (!saved.value && matchMedia('(prefers-color-scheme: dark)').matches) theme.value = 'dark'
})

// Until this moment buttons drawn by the server do not react yet. The mark
// lets the browser tests wait for it instead of guessing.
onMounted(() => document.documentElement.setAttribute('data-ready', ''))
</script>

<template>
  <NuxtRouteAnnouncer />
  <NuxtLoadingIndicator color="var(--accent)" :height="2" />
  <NuxtLayout>
    <NuxtPage />
  </NuxtLayout>
  <AppToasts />
</template>
