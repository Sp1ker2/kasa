<script setup lang="ts">
// Revenue by day as thin bars. One series, so no legend: the title names
// it. The same numbers are in a table for screen readers.
const props = defineProps<{ days: { day: string; revenue: number; tickets: number }[] }>()

const width = 720
const height = 200
const pad = { top: 12, right: 8, bottom: 24, left: 8 }
const max = computed(() => Math.max(...props.days.map((d) => d.revenue), 1))
const slot = computed(() => (width - pad.left - pad.right) / props.days.length)
const bars = computed(() =>
  props.days.map((d, i) => {
    const h = d.revenue ? Math.max(3, ((height - pad.top - pad.bottom) * d.revenue) / max.value) : 0
    return { ...d, x: pad.left + i * slot.value + 1, w: slot.value - 2, h, y: height - pad.bottom - h, label: i % 7 === props.days.length % 7 - 1 || i === props.days.length - 1 }
  }),
)
const hover = ref<number | null>(null)
const tip = computed(() => (hover.value === null ? null : bars.value[hover.value]))
</script>

<template>
  <figure class="chart">
    <svg :viewBox="`0 0 ${width} ${height}`" role="img" aria-label="Виторг за днями, останні 30 днів" @mouseleave="hover = null">
      <line :x1="pad.left" :x2="width - pad.right" :y1="height - pad.bottom" :y2="height - pad.bottom" class="axis" />
      <line :x1="pad.left" :x2="width - pad.right" :y1="pad.top" :y2="pad.top" class="grid" />
      <g v-for="(bar, i) in bars" :key="bar.day">
        <!-- The hit area is the whole column, so a short bar is easy to point at. -->
        <rect :x="bar.x - 1" :y="0" :width="slot" :height="height" fill="transparent" @mouseenter="hover = i" />
        <path v-if="bar.h" class="bar" :class="{ on: hover === i }" :d="`M${bar.x},${bar.y + bar.h} v${-(bar.h - Math.min(4, bar.h))} q0,${-Math.min(4, bar.h)} ${Math.min(4, bar.w / 2)},${-Math.min(4, bar.h)} h${bar.w - 2 * Math.min(4, bar.w / 2)} q${Math.min(4, bar.w / 2)},0 ${Math.min(4, bar.w / 2)},${Math.min(4, bar.h)} v${bar.h - Math.min(4, bar.h)} z`" />
        <text v-if="bar.label" :x="bar.x + bar.w / 2" :y="height - 6" text-anchor="middle" class="tick">{{ fmt.short(bar.day) }}</text>
      </g>
      <text :x="width - pad.right" :y="pad.top - 2" text-anchor="end" class="tick">{{ money(max) }}</text>
    </svg>
    <div v-if="tip" class="tip" :style="{ left: `${((tip.x + tip.w / 2) / width) * 100}%` }">
      <b>{{ money(tip.revenue) }}</b>
      <span class="small mute">{{ fmt.day(tip.day) }} · {{ ticketsWord(tip.tickets) }}</span>
    </div>
    <table class="visually-hidden">
      <caption>Виторг за днями</caption>
      <tbody>
        <tr v-for="d in days" :key="d.day"><th scope="row">{{ fmt.day(d.day) }}</th><td>{{ money(d.revenue) }}</td><td>{{ ticketsWord(d.tickets) }}</td></tr>
      </tbody>
    </table>
  </figure>
</template>

<style scoped>
.chart {
  position: relative;
  margin: 0;
}
svg {
  width: 100%;
  height: auto;
  overflow: visible;
}
.axis {
  stroke: var(--line-strong);
}
.grid {
  stroke: var(--line);
  stroke-dasharray: 3 4;
}
.bar {
  fill: var(--accent);
  transition: opacity 0.12s;
}
svg:hover .bar:not(.on) {
  opacity: 0.45;
}
.tick {
  fill: var(--mute);
  font-size: 11px;
}
.tip {
  position: absolute;
  top: 0;
  translate: -50% 0;
  display: grid;
  padding: 0.4rem 0.7rem;
  border-radius: var(--radius-s);
  background: var(--raised);
  border: 1px solid var(--line);
  box-shadow: var(--shadow);
  white-space: nowrap;
  pointer-events: none;
}
</style>
