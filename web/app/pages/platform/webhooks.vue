<script setup lang="ts">
definePageMeta({ layout: 'platform', middleware: ['root-only', 'auth'] })
interface Hook { id: string; provider: string; event_id: string; kind: string; payload: unknown; received_at: string; processed_at: string | null; error: string }
const { items } = useList<Hook>(() => '/api/platform/webhooks', () => ({ limit: 100 }))
const kinds: Record<string, string> = { 'payment.succeeded': 'Оплата пройшла', 'payment.failed': 'Оплату відхилено', 'refund.succeeded': 'Гроші повернуто', 'refund.failed': 'Повернення не вдалося', '': 'Без дії' }
</script>

<template>
  <div>
    <PageHead title="Вебхуки" />
    <p class="mute" style="margin-bottom: 1rem">Усе, що надіслав платіжний провайдер. Кожне повідомлення спершу записується, потім обробляється рівно один раз, скільки б разів воно не прийшло.</p>
    <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
      <table class="data">
        <thead><tr><th>Отримано</th><th>Провайдер</th><th>Подія</th><th>Номер</th><th>Стан</th></tr></thead>
        <tbody>
          <tr v-for="h in items" :key="h.id">
            <td class="nowrap mute">{{ fmt.full(h.received_at) }}</td>
            <td>{{ h.provider }}</td>
            <td>{{ kinds[h.kind] ?? h.kind }}</td>
            <td><code>{{ h.event_id.slice(0, 18) }}</code></td>
            <td>
              <span v-if="h.processed_at" class="badge ok">Оброблено</span>
              <template v-else><span class="badge bad">Не оброблено</span><div class="small mute">{{ h.error }}</div></template>
            </td>
          </tr>
          <tr v-if="!items.length"><td colspan="5" class="empty">Провайдер ще нічого не надсилав.</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
