<script setup lang="ts">
// A poster drawn by the browser: organizers need no designer and no image
// hosting, and every event still looks different. The pattern is chosen by
// the event's "cover" key, the colour by the organizer.
const props = defineProps<{ cover: string; title: string; startsAt: string; accent?: string; large?: boolean }>()

const pattern = computed(() => (/^p[1-6]$/.test(props.cover) ? props.cover : 'p1'))
const style = computed(() => (props.accent ? { '--poster': props.accent, '--on-poster': onAccent(props.accent) } : {}))
</script>

<template>
  <div class="poster" :class="[pattern, { large }]" :style="style" aria-hidden="true">
    <div class="date">
      <b>{{ fmt.dayNumber(startsAt) }}</b>
      <span>{{ fmt.month(startsAt) }}</span>
    </div>
    <div class="word">{{ title }}</div>
  </div>
</template>

<style scoped>
.poster {
  --poster: var(--accent);
  --on-poster: var(--on-accent);
  --dark: color-mix(in oklab, var(--poster) 55%, #000);
  --light: color-mix(in oklab, var(--poster) 70%, #fff);
  position: relative;
  aspect-ratio: 16 / 10;
  overflow: hidden;
  background: var(--poster);
  color: var(--on-poster);
  container-type: inline-size;
}
.poster.large {
  aspect-ratio: 3 / 1;
  border-radius: var(--radius);
}
@media (max-width: 640px) {
  .poster.large {
    aspect-ratio: 16 / 10;
  }
}
.p1 {
  background: radial-gradient(circle at 85% 15%, var(--light) 0 18%, transparent 18.500%),
    radial-gradient(circle at 15% 110%, var(--dark) 0 45%, transparent 45.500%), var(--poster);
}
.p2 {
  background: repeating-linear-gradient(115deg, transparent 0 9%, color-mix(in oklab, var(--dark) 55%, transparent) 9% 10%),
    linear-gradient(160deg, var(--light), var(--poster) 45%, var(--dark));
}
.p3 {
  background: conic-gradient(from 210deg at 70% 60%, var(--dark), var(--poster), var(--light), var(--poster), var(--dark));
}
.p4 {
  background: radial-gradient(circle at 50% 120%, transparent 0 38%, var(--dark) 38.500% 44%, transparent 44.500% 52%, var(--dark) 52.500% 58%, transparent 58.500% 66%, var(--dark) 66.500% 72%, transparent 72.500%),
    linear-gradient(var(--poster), var(--light));
}
.p5 {
  background: linear-gradient(90deg, var(--dark) 0 33.400%, transparent 33.400%),
    radial-gradient(circle at 66% 50%, var(--light) 0 24%, transparent 24.500%), var(--poster);
}
.p6 {
  background: repeating-radial-gradient(circle at 100% 0, transparent 0 7%, color-mix(in oklab, var(--light) 50%, transparent) 7% 8%),
    linear-gradient(200deg, var(--poster), var(--dark));
}
.date {
  position: absolute;
  top: 6cqw;
  left: 6cqw;
  display: grid;
  line-height: 1;
  font-family: var(--display);
}
.date b {
  font-size: 15cqw;
  font-weight: 700;
}
.date span {
  font-size: 4.500cqw;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  margin-top: 1cqw;
}
.large .date b {
  font-size: 9cqw;
}
.large .date span {
  font-size: 2.600cqw;
}
/* The title runs off the edge as a texture; the real title is text below. */
.word {
  position: absolute;
  inset: auto -2cqw -3cqw 5cqw;
  font-family: var(--display);
  font-weight: 800;
  font-size: 13cqw;
  line-height: 0.95;
  white-space: nowrap;
  opacity: 0.16;
  text-transform: uppercase;
}
.large .word {
  font-size: 9cqw;
}
</style>
