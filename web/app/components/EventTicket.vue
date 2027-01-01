<script setup lang="ts">
import type { EventCard } from '~/utils/types'

// An event in a list, shaped like a ticket: the poster, a perforated
// line, and a stub with the price.
const props = defineProps<{ event: EventCard; href: string; showOrganizer?: boolean; index?: number }>()

const past = computed(() => new Date(props.event.ends_at ?? props.event.starts_at).getTime() < Date.now() - 3 * 3600 * 1000)
const price = computed(() => {
  if (props.event.price_from === null) return ''
  return props.event.price_from === 0 ? 'Вхід вільний' : `від ${money(props.event.price_from)}`
})
</script>

<template>
  <a class="ticket rise" :class="{ past }" :href="href" :style="{ '--i': index ?? 0 }">
    <EventPoster :cover="event.cover" :title="event.title" :starts-at="event.starts_at" :accent="event.organizer_accent" />
    <div class="body">
      <div class="small mute">{{ categories[event.category] }}<template v-if="showOrganizer"> · {{ event.organizer_name }}</template></div>
      <h3>{{ event.title }}</h3>
      <div class="small">{{ fmt.when(event.starts_at) }}</div>
      <div class="small mute">{{ event.venue }}, {{ event.city }}</div>
    </div>
    <div class="stub">
      <span v-if="past" class="mute">Відбулася</span>
      <template v-else>
        <b>{{ event.left > 0 ? price : 'Квитків немає' }}</b>
        <span v-if="event.left > 0 && event.left <= 20" class="few">Залишилося {{ event.left }}</span>
      </template>
    </div>
  </a>
</template>

<style scoped>
.ticket {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border-radius: var(--radius);
  background: var(--surface);
  border: 1px solid var(--line);
  text-decoration: none;
  transition: transform 0.25s var(--ease), box-shadow 0.25s;
}
.ticket:hover {
  transform: translateY(-4px) rotate(-0.300deg);
  box-shadow: var(--shadow);
}
.ticket.past {
  filter: grayscale(0.7);
  opacity: 0.75;
}
.body {
  flex: 1;
  display: grid;
  gap: 0.25rem;
  align-content: start;
  padding: 1rem 1.1rem 1.1rem;
}
.body h3 {
  margin: 0.1rem 0 0.25rem;
}
/* The tear-off line: a dashed rule with a notch bitten out of each edge. */
.stub {
  position: relative;
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 0.5rem;
  padding: 0.8rem 1.1rem;
  border-top: 2px dashed var(--line-strong);
}
.stub::before,
.stub::after {
  content: '';
  position: absolute;
  top: -9px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--paper);
  border: 1px solid var(--line);
}
.stub::before {
  left: -9px;
}
.stub::after {
  right: -9px;
}
.few {
  font-size: 0.8125rem;
  font-weight: 700;
  color: var(--bad);
}
</style>
