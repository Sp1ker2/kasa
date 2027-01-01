<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
interface Email { id: string; recipient: string; subject: string; body: string; sent_at: string | null; created_at: string }
const { items } = useList<Email>(() => '/api/platform/emails', () => ({ limit: 100 }))
const open = ref('')
</script>

<template>
  <div>
    <PageHead title="Листи" />
    <p class="mute" style="margin-bottom: 1rem">Кожен лист зберігається тут. Без поштового сервера (як у цій демонстрації) листи нікуди не йдуть, але їх можна прочитати.</p>
    <ul class="mails">
      <li v-for="m in items" :key="m.id" class="card">
        <button class="line" type="button" :aria-expanded="open === m.id" @click="open = open === m.id ? '' : m.id">
          <span class="grow"><b>{{ m.subject }}</b><span class="small mute"> · {{ m.recipient }}</span></span>
          <span class="small mute nowrap">{{ fmt.full(m.created_at) }}</span>
        </button>
        <pre v-if="open === m.id">{{ m.body }}</pre>
      </li>
      <li v-if="!items.length" class="card empty">Листів ще немає.</li>
    </ul>
  </div>
</template>

<style scoped>
.mails {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 0.5rem;
}
.mails .card {
  padding: 0;
}
.line {
  width: 100%;
  display: flex;
  gap: 1rem;
  align-items: baseline;
  padding: 0.8rem 1rem;
  border: 0;
  background: none;
  text-align: left;
  cursor: pointer;
  border-radius: var(--radius);
}
pre {
  margin: 0;
  padding: 0 1rem 1rem;
  font: inherit;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
</style>
