<script setup lang="ts">
import type { Seat } from '~/utils/types'

// The hall as the audience sees it: the stage on top and every seat where
// the organizer has drawn it. A free seat is a button. What a seat is
// (free, chosen, taken) is told by its shape and its label too, not by
// colour alone.
export interface HallZone { id: string; name: string; price: number; seated: boolean; max_per_order?: number }

const props = defineProps<{ zones: HallZone[]; seats: Seat[]; modelValue?: string[] }>()
const emit = defineEmits<{ 'update:modelValue': [ids: string[]]; limit: [zone: HallZone] }>()

const chosen = computed(() => new Set(props.modelValue ?? []))
const zones = computed(() => props.zones.map((zone, index) => ({ zone, tone: zoneTone(index) })).filter((z) => z.zone.seated))
const zoneOf = computed(() => new Map(zones.value.map((z) => [z.zone.id, z])))

// The drawing is moved to the corner: empty rows above and columns on the
// left are of no use to a buyer.
const plan = computed(() => {
  const seats = props.seats.filter((s) => zoneOf.value.has(s.type_id)).sort((a, b) => a.y - b.y || a.x - b.x)
  const left = Math.min(...seats.map((s) => s.x))
  const top = Math.min(...seats.map((s) => s.y))
  const width = seats.length ? Math.max(...seats.map((s) => s.x)) - left + 1 : 0
  const lines = new Map<number, Seat[]>()
  for (const seat of seats) lines.set(seat.y, [...(lines.get(seat.y) ?? []), seat])
  return {
    width,
    seats: seats.map((seat) => ({ seat, ...zoneOf.value.get(seat.type_id)!, column: seat.x - left + 2, line: seat.y - top + 1 })),
    // The row number stands on both sides; a line may be shared by two zones.
    rows: [...lines.entries()].map(([y, list]) => ({ line: y - top + 1, left: list[0]!.row, right: list[list.length - 1]!.row })),
  }
})

const stateOf = (seat: Seat) => (chosen.value.has(seat.id) ? 'обрано' : seat.free ? 'вільне' : 'зайняте')

function toggle(zone: HallZone, seat: Seat) {
  const ids = [...(props.modelValue ?? [])]
  const at = ids.indexOf(seat.id)
  if (at >= 0) ids.splice(at, 1)
  else {
    const inZone = props.seats.filter((s) => s.type_id === zone.id && chosen.value.has(s.id)).length
    if (zone.max_per_order && inZone >= zone.max_per_order) return emit('limit', zone)
    ids.push(seat.id)
  }
  emit('update:modelValue', ids)
}
</script>

<template>
  <div class="hall">
    <ul class="legend" aria-label="Позначення">
      <li v-for="z in zones" :key="z.zone.id" :class="`tone-${z.tone}`">
        <i class="swatch" aria-hidden="true" /><b>{{ z.zone.name }}</b>
        <span class="num">{{ z.zone.price ? money(z.zone.price) : 'вільний вхід' }}</span>
      </li>
      <li><i class="seat sample picked" aria-hidden="true" /> ваше</li>
      <li><i class="seat sample taken" aria-hidden="true" /> зайняте</li>
    </ul>
    <div class="scroll" tabindex="0" role="region" aria-label="Схема зали">
      <div class="floor">
        <div class="stage" aria-hidden="true">Сцена</div>
        <div class="seats" :style="{ gridTemplateColumns: `1.4rem repeat(${plan.width}, 30px) 1.4rem` }">
          <template v-for="row in plan.rows" :key="row.line">
            <span class="rowno" aria-hidden="true" :style="{ gridRow: row.line, gridColumn: 1 }">{{ row.left }}</span>
            <span class="rowno" aria-hidden="true" :style="{ gridRow: row.line, gridColumn: plan.width + 2 }">{{ row.right }}</span>
          </template>
          <button
            v-for="s in plan.seats"
            :key="s.seat.id"
            type="button"
            class="seat"
            :class="[`tone-${s.tone}`, { picked: chosen.has(s.seat.id), taken: !s.seat.free && !chosen.has(s.seat.id) }]"
            :style="{ gridRow: s.line, gridColumn: s.column }"
            :disabled="!s.seat.free && !chosen.has(s.seat.id)"
            :aria-pressed="chosen.has(s.seat.id)"
            :aria-label="`${s.zone.name}, ряд ${s.seat.row}, місце ${s.seat.number}, ${stateOf(s.seat)}`"
            @click="toggle(s.zone, s.seat)"
          >
            {{ !s.seat.free && !chosen.has(s.seat.id) ? '' : s.seat.number }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hall {
  display: grid;
  gap: 0.75rem;
}
.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem 1.1rem;
  list-style: none;
  margin: 0;
  padding: 0;
  font-size: 0.875rem;
}
.legend li {
  display: flex;
  align-items: center;
  gap: 0.4rem;
}
.legend span {
  color: var(--mute);
}
.swatch {
  width: 12px;
  height: 12px;
  border-radius: 4px;
  background: var(--zone);
}
.scroll {
  overflow-x: auto;
  padding: 1rem;
  border: 1px solid var(--line);
  border-radius: var(--radius);
  background: var(--surface);
}
.floor {
  display: grid;
  gap: 1.1rem;
  width: max-content;
  min-width: 100%;
  justify-items: center;
}
.stage {
  width: min(100%, 26rem);
  padding: 0.35rem 1rem 0.5rem;
  border-radius: 6px 6px 50% 50% / 6px 6px 100% 100%;
  background: var(--ink);
  color: var(--paper);
  text-align: center;
  font-family: var(--display);
  font-size: 0.75rem;
  font-weight: 700;
  letter-spacing: 0.2em;
  text-transform: uppercase;
}
.seats {
  display: grid;
  grid-auto-rows: 30px;
  gap: 5px;
  align-items: center;
}
.rowno {
  text-align: center;
  font-size: 0.75rem;
  font-weight: 700;
  color: var(--mute);
}
.seat {
  display: inline-grid;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 0;
  border: 2px solid var(--zone, var(--line-strong));
  border-radius: 8px 8px 5px 5px;
  background: var(--raised);
  color: var(--ink);
  font: inherit;
  font-size: 0.72rem;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  cursor: pointer;
  transition: transform 0.12s var(--ease), background 0.12s, color 0.12s;
}
.seat:hover:not(:disabled):not(.picked) {
  transform: translateY(-2px) scale(1.08);
  background: color-mix(in oklab, var(--zone) 18%, var(--raised));
}
.seat.picked {
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
  transform: scale(1.06);
  animation: pop 0.2s var(--ease);
}
.seat.taken {
  border-color: var(--line);
  background: var(--line);
  cursor: not-allowed;
  background-image: linear-gradient(45deg, transparent 44%, var(--line-strong) 44% 56%, transparent 56%),
    linear-gradient(-45deg, transparent 44%, var(--line-strong) 44% 56%, transparent 56%);
}
.seat.sample {
  width: 18px;
  height: 18px;
  border-radius: 5px 5px 3px 3px;
  animation: none;
  transform: none;
  cursor: default;
}
@keyframes pop {
  from {
    transform: scale(0.8);
  }
}
@media (prefers-reduced-motion: reduce) {
  .seat,
  .seat:hover:not(:disabled):not(.picked) {
    transition: none;
    animation: none;
    transform: none;
  }
}
</style>
