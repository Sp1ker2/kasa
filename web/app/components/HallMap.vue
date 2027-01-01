<script setup lang="ts">
// The hall as the audience sees it: the stage on top, then each zone with
// its rows. A free seat is a button. What a seat is (free, chosen, taken)
// is told by its shape and its label too, not by colour alone.
export interface HallZone { id: string; name: string; price: number; seat_rows: number; max_per_order?: number }
export interface HallSeat { id: string; type_id: string; row: number; number: number; free?: boolean; status?: string }

const props = defineProps<{
  zones: HallZone[]
  seats: HallSeat[]
  modelValue?: string[]
  // The cabinet looks at the hall and does not buy: seats are not buttons there.
  readonly?: boolean
}>()
const emit = defineEmits<{ 'update:modelValue': [ids: string[]]; limit: [zone: HallZone] }>()

const chosen = computed(() => new Set(props.modelValue ?? []))
const plan = computed(() =>
  props.zones
    .filter((z) => z.seat_rows > 0)
    .map((zone, index) => {
      const rows = new Map<number, HallSeat[]>()
      for (const seat of props.seats) {
        if (seat.type_id !== zone.id) continue
        if (!rows.has(seat.row)) rows.set(seat.row, [])
        rows.get(seat.row)!.push(seat)
      }
      return {
        zone,
        tone: (index % 4) + 1,
        rows: [...rows.entries()].sort((a, b) => a[0] - b[0]).map(([row, list]) => ({ row, seats: list.sort((a, b) => a.number - b.number) })),
      }
    }),
)

const isFree = (seat: HallSeat) => seat.free ?? seat.status === 'free'
const stateOf = (seat: HallSeat) => (chosen.value.has(seat.id) ? 'обрано' : isFree(seat) ? 'вільне' : seat.status === 'held' ? 'у кошику' : 'зайняте')

function toggle(zone: HallZone, seat: HallSeat) {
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
      <li><i class="seat sample" /> вільне</li>
      <li v-if="!readonly"><i class="seat sample picked" /> ваше</li>
      <li v-if="readonly"><i class="seat sample held" /> у кошику</li>
      <li><i class="seat sample taken" /> зайняте</li>
    </ul>
    <div class="scroll" tabindex="0" role="region" aria-label="Схема зали">
      <div class="floor">
        <div class="stage" aria-hidden="true">Сцена</div>
        <section v-for="block in plan" :key="block.zone.id" class="zone" :class="`tone-${block.tone}`" :aria-label="block.zone.name">
          <h3><i class="swatch" aria-hidden="true" />{{ block.zone.name }} <span class="num">{{ block.zone.price ? money(block.zone.price) : 'вільний вхід' }}</span></h3>
          <div v-for="line in block.rows" :key="line.row" class="line" role="group" :aria-label="`Ряд ${line.row}`">
            <span class="rowno" aria-hidden="true">{{ line.row }}</span>
            <template v-for="seat in line.seats" :key="seat.id">
              <span v-if="readonly" class="seat" :class="{ taken: seat.status === 'sold', held: seat.status === 'held' }" :title="`Ряд ${seat.row}, місце ${seat.number}: ${stateOf(seat)}`">{{ seat.status === 'sold' ? '' : seat.number }}</span>
              <button
                v-else
                type="button"
                class="seat"
                :class="{ picked: chosen.has(seat.id), taken: !isFree(seat) && !chosen.has(seat.id) }"
                :disabled="!isFree(seat) && !chosen.has(seat.id)"
                :aria-pressed="chosen.has(seat.id)"
                :aria-label="`${block.zone.name}, ряд ${seat.row}, місце ${seat.number}, ${stateOf(seat)}`"
                @click="toggle(block.zone, seat)"
              >
                {{ !isFree(seat) && !chosen.has(seat.id) ? '' : seat.number }}
              </button>
            </template>
            <span class="rowno" aria-hidden="true">{{ line.row }}</span>
          </div>
        </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
.hall {
  --zone-1: #b23a0a;
  --zone-2: #0f766e;
  --zone-3: #6d28d9;
  --zone-4: #1d4ed8;
  display: grid;
  gap: 0.75rem;
}
:root[data-theme='dark'] .hall {
  --zone-1: #ff9466;
  --zone-2: #4fd1c5;
  --zone-3: #b79cff;
  --zone-4: #8ab4ff;
}
.legend {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem 1.1rem;
  list-style: none;
  margin: 0;
  padding: 0;
  font-size: 0.875rem;
  color: var(--mute);
}
.legend li {
  display: flex;
  align-items: center;
  gap: 0.4rem;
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
.zone {
  display: grid;
  gap: 5px;
  justify-items: center;
}
.tone-1 { --zone: var(--zone-1); }
.tone-2 { --zone: var(--zone-2); }
.tone-3 { --zone: var(--zone-3); }
.tone-4 { --zone: var(--zone-4); }
.zone h3 {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  margin: 0 0 0.2rem;
  font-family: var(--text, inherit);
  font-size: 0.9rem;
  font-weight: 800;
}
.zone h3 span {
  font-weight: 600;
  color: var(--mute);
}
.swatch {
  width: 12px;
  height: 12px;
  border-radius: 4px;
  background: var(--zone);
}
.line {
  display: flex;
  align-items: center;
  gap: 5px;
}
.rowno {
  width: 1.4rem;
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
}
button.seat {
  cursor: pointer;
  transition: transform 0.12s var(--ease), background 0.12s, color 0.12s;
}
button.seat:hover:not(:disabled):not(.picked) {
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
  border-style: solid;
  border-color: var(--line);
  background: var(--line);
  cursor: not-allowed;
  background-image: linear-gradient(45deg, transparent 44%, var(--line-strong) 44% 56%, transparent 56%),
    linear-gradient(-45deg, transparent 44%, var(--line-strong) 44% 56%, transparent 56%);
}
.seat.held {
  border-style: dashed;
  background: color-mix(in oklab, var(--zone) 22%, var(--raised));
}
.seat.sample {
  width: 18px;
  height: 18px;
  border-radius: 5px 5px 3px 3px;
  --zone: var(--mute);
  animation: none;
  transform: none;
}
@keyframes pop {
  from {
    transform: scale(0.8);
  }
}
@media (prefers-reduced-motion: reduce) {
  .seat,
  button.seat:hover:not(:disabled) {
    transition: none;
    animation: none;
    transform: none;
  }
}
</style>
