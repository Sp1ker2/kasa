<script setup lang="ts">
import type { EventItem } from '~/utils/types'

// The door. A phone's camera reads QR codes; each read asks the server,
// which lets a ticket in exactly once. Typing the code by hand works too.
definePageMeta({ layout: 'cabinet', middleware: ['root-only', 'auth', 'cabinet'] })
interface DoorTicket { code: string; type_name: string; seat: string; status: string; used_at: string | null; holder: string; order: string }
interface Result { result: 'ok' | 'used' | 'void' | 'wrong_event' | 'unknown'; message: string; ticket?: { holder: string; type_name: string; seat: string; used_at: string | null } }

const api = useApi()
const route = useRoute()
const { base, isStaff } = useCabinet()
const events = ref<EventItem[]>([])
const eventId = ref(String(route.query.event ?? ''))
const door = ref<{ tickets: DoorTicket[]; total: number; used: number } | null>(null)

onMounted(async () => {
  events.value = (await api<EventItem[]>(`${base.value}/events`)).filter((e) => e.status !== 'draft')
  if (!eventId.value) {
    // The nearest event that has not ended is the one at the door now.
    const soon = [...events.value].sort((a, b) => a.starts_at.localeCompare(b.starts_at)).find((e) => new Date(e.ends_at ?? e.starts_at).getTime() > Date.now() - 6 * 3600e3)
    eventId.value = soon?.id ?? events.value[0]?.id ?? ''
  }
})
async function loadDoor() {
  door.value = eventId.value ? await api(`${base.value}/events/${eventId.value}/door`) : null
}
watch(eventId, loadDoor, { immediate: true })

// ── Checking ────────────────────────────────────────────────────────────
const last = ref<Result | null>(null)
const manual = ref('')
let lastScan = ''
let lastAt = 0

async function check(scan: string) {
  // A camera sees the same code many times a second: ask once.
  if (scan === lastScan && Date.now() - lastAt < 4000) return
  lastScan = scan
  lastAt = Date.now()
  try {
    last.value = await api<Result>(`${base.value}/checkin`, { method: 'POST', body: { scan, event_id: eventId.value } })
  } catch (e) {
    last.value = { result: 'unknown', message: problemOf(e).message }
  }
  navigator.vibrate?.(last.value.result === 'ok' ? 80 : [60, 60, 60])
  loadDoor()
}
function submitManual() {
  if (manual.value.trim()) check(manual.value.trim())
  manual.value = ''
}
async function undo(code: string) {
  await api(`${base.value}/checkin/undo`, { method: 'POST', body: { code } })
  loadDoor()
}

// ── Camera ──────────────────────────────────────────────────────────────
const video = ref<HTMLVideoElement>()
const scanning = ref(false)
const cameraError = ref('')
let stream: MediaStream | null = null
let frame = 0

async function start() {
  cameraError.value = ''
  try {
    stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' } })
  } catch {
    cameraError.value = 'Немає доступу до камери. Дозвольте його в браузері або введіть код вручну.'
    return
  }
  scanning.value = true
  await nextTick()
  video.value!.srcObject = stream
  await video.value!.play()

  // Browsers with a built-in detector use it; the rest load a small library.
  const Native = (window as unknown as { BarcodeDetector?: new (o: object) => { detect(s: CanvasImageSource): Promise<{ rawValue: string }[]> } }).BarcodeDetector
  const native = Native ? new Native({ formats: ['qr_code'] }) : null
  const jsQR = native ? null : (await import('jsqr')).default
  const canvas = document.createElement('canvas')
  const context = canvas.getContext('2d', { willReadFrequently: true })!

  const loop = async () => {
    if (!scanning.value || !video.value) return
    if (video.value.readyState >= 2) {
      try {
        if (native) {
          const found = await native.detect(video.value)
          if (found[0]) check(found[0].rawValue)
        } else if (jsQR) {
          canvas.width = video.value.videoWidth
          canvas.height = video.value.videoHeight
          context.drawImage(video.value, 0, 0)
          const found = jsQR(context.getImageData(0, 0, canvas.width, canvas.height).data, canvas.width, canvas.height)
          if (found) check(found.data)
        }
      } catch {
        // one unreadable frame is nothing
      }
    }
    frame = window.setTimeout(loop, 200)
  }
  loop()
}
function stop() {
  scanning.value = false
  clearTimeout(frame)
  stream?.getTracks().forEach((t) => t.stop())
  stream = null
}
onBeforeUnmount(stop)

const search = ref('')
const guests = computed(() => {
  const q = search.value.trim().toLowerCase()
  return (door.value?.tickets ?? []).filter((t) => !q || t.holder.toLowerCase().includes(q) || t.code.toLowerCase().includes(q) || t.order.toLowerCase().includes(q))
})
</script>

<template>
  <div class="stack" style="--gap: 1.25rem">
    <PageHead title="Вхід">
      <label class="visually-hidden" for="event">Подія</label>
      <select id="event" v-model="eventId" class="input" style="width: auto; max-width: 100%">
        <option v-for="e in events" :key="e.id" :value="e.id">{{ e.title }} · {{ fmt.short(e.starts_at) }}</option>
      </select>
    </PageHead>

    <div class="cols">
      <section class="card stack">
        <div v-if="last" class="result" :class="last.result" role="status" aria-live="assertive">
          <b>{{ last.message }}</b>
          <span v-if="last.ticket?.holder">{{ last.ticket.holder }} · {{ last.ticket.type_name }}</span>
          <b v-if="last.ticket?.seat" class="where">{{ last.ticket.seat }}</b>
          <span v-if="last.result === 'used' && last.ticket?.used_at">Вхід був {{ fmt.full(last.ticket.used_at) }}</span>
        </div>
        <div v-else class="result idle">Наведіть камеру на QR-код квитка</div>

        <div v-show="scanning" class="camera"><video ref="video" playsinline muted /><i aria-hidden="true" /></div>
        <p v-if="cameraError" class="notice warn">{{ cameraError }}</p>
        <button v-if="!scanning" class="btn block" @click="start">Увімкнути камеру</button>
        <button v-else class="btn ghost block" @click="stop">Вимкнути камеру</button>

        <form class="row" @submit.prevent="submitManual">
          <label class="visually-hidden" for="code">Код квитка</label>
          <input id="code" v-model="manual" class="input grow" placeholder="Або код із квитка: 7KQ2M9XB4T" autocapitalize="characters" autocomplete="off" />
          <button class="btn ghost">Перевірити</button>
        </form>
      </section>

      <section class="stack">
        <div v-if="door" class="card count">
          <div class="num big">{{ door.used }} <span class="mute">з {{ door.total }}</span></div>
          <div class="mute">уже зайшли</div>
          <div class="meter" role="presentation"><i :style="{ width: door.total ? `${(door.used / door.total) * 100}%` : 0 }" /></div>
        </div>
        <label class="visually-hidden" for="guest">Пошук гостя</label>
        <input id="guest" v-model="search" class="input" type="search" placeholder="Знайти гостя за іменем" />
        <div class="table-wrap guests" tabindex="0" role="region" aria-label="Таблиця">
          <table class="data">
            <tbody>
              <tr v-for="t in guests.slice(0, 200)" :key="t.code">
                <td>{{ t.holder }}<div class="small mute">{{ t.type_name }}<template v-if="t.seat"> · {{ t.seat }}</template> · <code>{{ t.code }}</code></div></td>
                <td class="right nowrap">
                  <template v-if="t.status === 'used'">
                    <span class="badge ok">Зайшов {{ t.used_at ? fmt.time(t.used_at) : '' }}</span>
                    <button v-if="isStaff" class="btn quiet small" :aria-label="`Скасувати вхід ${t.holder}`" @click="undo(t.code)">Скасувати</button>
                  </template>
                  <button v-else class="btn ghost small" :aria-label="`Впустити ${t.holder}`" @click="check(t.code)">Впустити</button>
                </td>
              </tr>
              <tr v-if="!guests.length"><td class="empty">Гостей не знайдено.</td></tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>
</template>

<style scoped>
.cols {
  display: grid;
  gap: 1.25rem;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 21rem), 1fr));
  align-items: start;
}
.result {
  display: grid;
  gap: 0.2rem;
  padding: 1.1rem;
  border-radius: var(--radius-s);
  text-align: center;
  background: var(--bad-soft);
  color: var(--bad);
  animation: rise 0.25s var(--ease);
}
.result b {
  font-size: 1.25rem;
}
.result.ok {
  background: var(--ok-soft);
  color: var(--ok);
}
.result.used {
  background: var(--warn-soft);
  color: var(--warn);
}
.result.idle {
  background: var(--paper);
  color: var(--mute);
  animation: none;
}
.camera {
  position: relative;
  border-radius: var(--radius);
  overflow: hidden;
  background: #000;
  aspect-ratio: 1;
}
.camera video {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.camera i {
  position: absolute;
  inset: 18%;
  border: 3px solid #fff;
  border-radius: 16px;
  box-shadow: 0 0 0 100vmax rgb(0 0 0 / 0.35);
}
.count {
  display: grid;
  gap: 0.25rem;
}
.big {
  font-family: var(--display);
  font-size: 2rem;
  font-weight: 700;
  line-height: 1.1;
}
.meter {
  height: 8px;
  border-radius: 4px;
  background: var(--line);
  overflow: hidden;
  margin-top: 0.4rem;
}
.meter i {
  display: block;
  height: 100%;
  border-radius: 4px;
  background: var(--ok);
  transition: width 0.4s var(--ease);
}
.guests {
  max-height: 28rem;
  overflow-y: auto;
}
</style>
