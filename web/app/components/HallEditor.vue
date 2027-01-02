<script setup lang="ts">
import type { Seat, TicketType } from '~/utils/types'
import type { Spot } from '~/utils/hall'

// The organizer draws the hall: picks a zone (a ticket type) and drags
// over the sheet, and every cell under the pointer becomes a seat. Empty
// cells are aisles. Rows and numbers are counted by themselves.
//
// The same can be done from the keyboard: arrows walk over the sheet,
// Enter or Space puts or erases a seat.
const props = defineProps<{ types: TicketType[]; seats: Seat[]; link: string }>()
const emit = defineEmits<{ saved: [hall: { types: TicketType[]; seats: Seat[] }] }>()
const api = useApi()
const toast = useToast()

interface Cell {
  type_id: string
  // A seat that is sold or in somebody's basket stays as it is.
  status: 'free' | 'held' | 'sold'
}
const cells = ref<Record<string, Cell>>({})
const saved = ref('')
const history = ref<string[]>([])

const spotsOf = (all: Record<string, Cell>): Spot[] =>
  Object.entries(all).map(([key, cell]) => {
    const [x, y] = key.split(',').map(Number) as [number, number]
    return { type_id: cell.type_id, x, y }
  })
const printOf = (all: Record<string, Cell>) =>
  JSON.stringify(spotsOf(all).sort((a, b) => a.y - b.y || a.x - b.x).map((s) => [s.x, s.y, s.type_id]))

function reset() {
  const fresh: Record<string, Cell> = {}
  for (const seat of props.seats) fresh[cellKey(seat.x, seat.y)] = { type_id: seat.type_id, status: seat.status ?? 'free' }
  cells.value = fresh
  saved.value = printOf(fresh)
  history.value = []
}
watch(() => props.seats, reset, { immediate: true })

const spots = computed(() => spotsOf(cells.value))
const labels = computed(() => numberSeats(spots.value))
const dirty = computed(() => printOf(cells.value) !== saved.value)
const zones = computed(() => props.types.map((type, index) => ({ type, tone: zoneTone(index), count: spots.value.filter((s) => s.type_id === type.id).length })))
const zoneOf = computed(() => new Map(zones.value.map((z) => [z.type.id, z])))

// The sheet grows as the drawing comes near its edge.
const width = computed(() => Math.min(HALL_WIDTH, Math.max(30, ...spots.value.map((s) => s.x + 4))))
const height = computed(() => Math.min(HALL_HEIGHT, Math.max(16, ...spots.value.map((s) => s.y + 4))))

// ── Tools ───────────────────────────────────────────────────────────────
// 'erase', 'scroll' (for a finger: move the sheet, draw nothing) or the id of a zone.
const tool = ref('')
const box = ref(false) // drag a rectangle instead of a free line
watch(
  () => props.types,
  (types) => {
    if (!types.some((t) => t.id === tool.value) && tool.value !== 'erase' && tool.value !== 'scroll') tool.value = types[0]?.id ?? 'erase'
  },
  { immediate: true },
)

let refused = false
function put(x: number, y: number) {
  if (x < 0 || y < 0 || x >= HALL_WIDTH || y >= HALL_HEIGHT) return
  const key = cellKey(x, y)
  const cell = cells.value[key]
  if (cell && cell.status !== 'free') {
    if (tool.value === 'erase' || cell.type_id !== tool.value) refused = true
    return
  }
  if (tool.value === 'erase') delete cells.value[key]
  else cells.value[key] = { type_id: tool.value, status: 'free' }
}
function begin() {
  refused = false
  history.value.push(JSON.stringify(cells.value))
  if (history.value.length > 60) history.value.shift()
}
function end() {
  if (history.value.at(-1) === JSON.stringify(cells.value)) history.value.pop() // nothing was changed
  if (refused) toast.bad('Зайняті місця не змінюються: на них уже є замовлення')
}
function undo() {
  const before = history.value.pop()
  if (before) cells.value = JSON.parse(before)
}
function clear() {
  begin()
  for (const [key, cell] of Object.entries(cells.value)) if (cell.status === 'free') delete cells.value[key]
  end()
}

// ── The pointer ─────────────────────────────────────────────────────────
const sheet = ref<HTMLElement>()
let drawing = false
let last: [number, number] | null = null
const from = ref<[number, number] | null>(null)
const to = ref<[number, number] | null>(null)
const hover = ref<[number, number] | null>(null)

function cellAt(e: PointerEvent): [number, number] | null {
  const el = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>('[data-cell]')
  if (!el || !sheet.value?.contains(el)) return null
  return el.dataset.cell!.split(',').map(Number) as [number, number]
}
function down(e: PointerEvent) {
  if (e.button !== 0 || tool.value === 'scroll') return
  const at = cellAt(e)
  if (!at) return
  e.preventDefault()
  sheet.value!.setPointerCapture(e.pointerId)
  drawing = true
  focus.value = at
  begin()
  if (box.value) from.value = to.value = at
  else put(...(last = at))
}
function move(e: PointerEvent) {
  const at = cellAt(e)
  hover.value = at
  if (!drawing || !at) return
  if (box.value) return void (to.value = at)
  // A fast hand skips cells: fill the straight line from the last one.
  const [x0, y0] = last ?? at
  const steps = Math.max(Math.abs(at[0] - x0), Math.abs(at[1] - y0), 1)
  for (let i = 1; i <= steps; i++) put(Math.round(x0 + ((at[0] - x0) * i) / steps), Math.round(y0 + ((at[1] - y0) * i) / steps))
  last = at
}
function up() {
  if (!drawing) return
  drawing = false
  last = null
  if (from.value && to.value) {
    const [x0, y0, x1, y1] = [Math.min(from.value[0], to.value[0]), Math.min(from.value[1], to.value[1]), Math.max(from.value[0], to.value[0]), Math.max(from.value[1], to.value[1])]
    for (let y = y0; y <= y1; y++) for (let x = x0; x <= x1; x++) put(x, y)
  }
  from.value = to.value = null
  end()
}
const inBox = (x: number, y: number) =>
  !!from.value && !!to.value &&
  x >= Math.min(from.value[0], to.value[0]) && x <= Math.max(from.value[0], to.value[0]) &&
  y >= Math.min(from.value[1], to.value[1]) && y <= Math.max(from.value[1], to.value[1])

// ── The keyboard ────────────────────────────────────────────────────────
const focus = ref<[number, number]>([0, 0])
function key(e: KeyboardEvent) {
  const arrows: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }
  const step = arrows[e.key]
  if (step) {
    e.preventDefault()
    focus.value = [Math.min(Math.max(focus.value[0] + step[0], 0), width.value - 1), Math.min(Math.max(focus.value[1] + step[1], 0), height.value - 1)]
    nextTick(() => sheet.value?.querySelector<HTMLElement>(`[data-cell="${focus.value.join(',')}"]`)?.focus())
  } else if (e.key === 'Enter' || e.key === ' ') {
    e.preventDefault()
    stamp(...focus.value)
  } else if (e.key.toLowerCase() === 'z' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    undo()
  }
}
// stamp is one press without a drag: it puts a seat, or takes away the one that is there.
function stamp(x: number, y: number) {
  const cell = cells.value[cellKey(x, y)]
  const held = tool.value
  begin()
  if (held === 'scroll' || (cell?.status === 'free' && cell.type_id === held)) tool.value = 'erase'
  put(x, y)
  tool.value = held
  end()
}
// A screen reader presses a cell without a pointer and without a key.
const pressed = (e: MouseEvent, x: number, y: number) => e.detail === 0 && stamp(x, y)

// ── Words ───────────────────────────────────────────────────────────────
function describe(x: number, y: number) {
  const cell = cells.value[cellKey(x, y)]
  if (!cell) return 'порожньо'
  const label = labels.value.get(cellKey(x, y))!
  const state = cell.status === 'sold' ? ', продано' : cell.status === 'held' ? ', у кошику' : ''
  return `${zoneOf.value.get(cell.type_id)?.type.name}, ряд ${label.row}, місце ${label.number}${state}`
}
const status = computed(() => (hover.value ? describe(...hover.value) : 'Наведіть на клітинку, щоб побачити ряд і місце'))

// ── Saving ──────────────────────────────────────────────────────────────
const busy = ref(false)
async function save() {
  busy.value = true
  try {
    const hall = await api<{ types: TicketType[]; seats: Seat[] }>(`${props.link}/hall`, { method: 'PUT', body: { seats: spots.value } })
    emit('saved', hall)
    toast.ok('Залу збережено')
  } catch (e) {
    toast.bad(problemOf(e).message)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="editor">
    <p v-if="!types.length" class="notice">Спершу додайте вид квитків: це зона зали зі своєю ціною. Потім намалюйте її місця.</p>
    <template v-else>
      <div class="tools" role="toolbar" aria-label="Чим малювати">
        <button v-for="z in zones" :key="z.type.id" type="button" class="tool" :class="`tone-${z.tone}`" :aria-pressed="tool === z.type.id" @click="tool = z.type.id">
          <i class="swatch" aria-hidden="true" />{{ z.type.name }} <span class="num count">{{ z.count }}</span>
        </button>
        <button type="button" class="tool" :aria-pressed="tool === 'erase'" @click="tool = 'erase'">Гумка</button>
        <button type="button" class="tool touch" :aria-pressed="tool === 'scroll'" @click="tool = 'scroll'">Рухати аркуш</button>
        <label class="box"><input v-model="box" type="checkbox" /> Прямокутником</label>
      </div>

      <div class="scroll" :class="{ free: tool === 'scroll' }">
        <div class="floor">
          <div class="stage" aria-hidden="true">Сцена</div>
          <div
            ref="sheet"
            class="sheet"
            role="group"
            aria-label="Аркуш зали. Стрілки рухають, Enter ставить або прибирає місце"
            :style="{ gridTemplateColumns: `repeat(${width}, 26px)` }"
            @pointerdown="down"
            @pointermove="move"
            @pointerup="up"
            @pointercancel="up"
            @pointerleave="hover = null"
            @keydown="key"
          >
            <template v-for="y in height" :key="y">
              <button
                v-for="x in width"
                :key="x"
                type="button"
                class="cell"
                :class="[
                  cells[cellKey(x - 1, y - 1)] ? `seat tone-${zoneOf.get(cells[cellKey(x - 1, y - 1)]!.type_id)?.tone}` : '',
                  cells[cellKey(x - 1, y - 1)]?.status,
                  { boxed: inBox(x - 1, y - 1) },
                ]"
                :data-cell="cellKey(x - 1, y - 1)"
                :tabindex="focus[0] === x - 1 && focus[1] === y - 1 ? 0 : -1"
                :aria-label="`Клітинка ${y}:${x}. ${describe(x - 1, y - 1)}`"
                @focus="focus = [x - 1, y - 1]"
                @click="pressed($event, x - 1, y - 1)"
              >
                {{ cells[cellKey(x - 1, y - 1)] ? labels.get(cellKey(x - 1, y - 1))?.number : '' }}
              </button>
            </template>
          </div>
        </div>
      </div>

      <p class="small mute status" aria-live="off">{{ status }}</p>
      <div class="row">
        <button class="btn" type="button" :disabled="busy || !dirty" @click="save">
          <span v-if="busy" class="spinner" aria-hidden="true" />Зберегти залу
        </button>
        <button class="btn ghost" type="button" :disabled="!history.length" @click="undo">Скасувати крок</button>
        <button class="btn quiet" type="button" :disabled="!spots.length" @click="clear">Стерти вільні місця</button>
        <span v-if="dirty" class="small unsaved" role="status">Є незбережені зміни</span>
      </div>
      <p class="small mute">
        Виберіть зону й ведіть мишкою по аркушу: кожна клітинка стане місцем. Порожні клітинки залишаються проходами. Ряди рахуються від сцени, місця зліва направо.
        Чорні місця вже продано, пунктирні лежать у чиємусь кошику: їх не можна ні стерти, ні перенумерувати.
      </p>
    </template>
  </div>
</template>

<style scoped>
.editor {
  display: grid;
  gap: 0.75rem;
}
.tools {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 0.5rem;
}
.tool {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  min-height: 40px;
  padding: 0.3rem 0.8rem;
  border: 2px solid var(--zone, var(--line-strong));
  border-radius: 999px;
  background: var(--raised);
  color: var(--ink);
  font: inherit;
  font-size: 0.9rem;
  font-weight: 700;
  cursor: pointer;
}
.tool[aria-pressed='true'] {
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
}
.tool .count {
  font-weight: 600;
  opacity: 0.75;
}
.swatch {
  width: 12px;
  height: 12px;
  border-radius: 4px;
  background: var(--zone);
}
/* Moving the sheet with a tool is for fingers; a mouse has a wheel. */
.touch {
  display: none;
}
@media (pointer: coarse) {
  .touch {
    display: inline-flex;
  }
}
.box {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  min-height: 40px;
  font-weight: 600;
  cursor: pointer;
}
.box input {
  width: 18px;
  height: 18px;
  accent-color: var(--accent);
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
  gap: 1rem;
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
.sheet {
  display: grid;
  grid-auto-rows: 26px;
  gap: 3px;
  touch-action: none;
  user-select: none;
  cursor: crosshair;
}
.scroll.free .sheet {
  touch-action: auto;
  cursor: grab;
}
.cell {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  padding: 0;
  border: 1px dashed var(--line);
  border-radius: 6px;
  background: none;
  color: var(--ink);
  font: inherit;
  font-size: 0.68rem;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  cursor: inherit;
}
.cell:hover {
  border-color: var(--line-strong);
}
.cell.seat {
  border: 2px solid var(--zone);
  border-radius: 7px 7px 4px 4px;
  background: color-mix(in oklab, var(--zone) 14%, var(--raised));
}
.cell.held {
  border-style: dashed;
}
.cell.sold {
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
}
.cell.boxed {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.status {
  min-height: 1.4em;
  margin: 0;
}
.unsaved {
  font-weight: 700;
  color: var(--warn, var(--ink));
}
</style>
