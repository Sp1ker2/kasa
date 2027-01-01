<script setup lang="ts">
// Who did what. Action names are the server's; here they get human words.
interface Record { id: number; at: string; actor_email: string; action: string; target: string; details: unknown; ip: string }
const props = defineProps<{ path: string }>()
const { items, loading } = useList<Record>(() => props.path, () => ({ limit: 200 }))
const words: { [key: string]: string } = {
  login: 'Вхід', 'login.failed': 'Невдалий вхід', 'password.changed': 'Зміна пароля',
  'organizer.registered': 'Реєстрація організатора', 'organizer.updated': 'Налаштування змінено', 'platform.organizer': 'Рішення платформи',
  'event.created': 'Подію створено', 'event.updated': 'Подію змінено', 'event.published': 'Подію опубліковано', 'event.draft': 'Подію знято з продажу',
  'event.cancelled': 'Подію скасовано', 'event.deleted': 'Подію видалено', 'tickets.saved': 'Квитки змінено', 'promo.created': 'Промокод створено',
  'order.refund': 'Повернення коштів', 'payout.requested': 'Запит на виплату', 'payout.paid': 'Виплату надіслано', 'payout.rejected': 'Виплату відхилено',
  'team.invited': 'Запрошення до команди', 'team.joined': 'Прийнято запрошення', 'team.removed': 'Вилучено з команди',
  'domain.added': 'Домен додано', 'domain.verified': 'Домен підтверджено', 'domain.removed': 'Домен прибрано', 'checkin.undone': 'Вхід скасовано', 'job.retry': 'Повтор задачі',
}
</script>

<template>
  <div class="table-wrap" tabindex="0" role="region" aria-label="Таблиця">
    <table class="data">
      <thead><tr><th>Коли</th><th>Хто</th><th>Що</th><th>Над чим</th><th>Адреса</th></tr></thead>
      <tbody>
        <tr v-for="r in items" :key="r.id">
          <td class="nowrap mute">{{ fmt.full(r.at) }}</td>
          <td>{{ r.actor_email || '—' }}</td>
          <td><b>{{ words[r.action] ?? r.action }}</b></td>
          <td>{{ r.target }}</td>
          <td class="mute"><code>{{ r.ip }}</code></td>
        </tr>
        <tr v-if="!loading && !items.length"><td colspan="5" class="empty">Записів ще немає.</td></tr>
      </tbody>
    </table>
  </div>
</template>
