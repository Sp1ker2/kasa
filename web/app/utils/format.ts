// Everything is shown in Kyiv time, whatever the visitor's clock says: an
// event starts when it starts. A fixed zone also keeps the page rendered
// on the server identical to the one in the browser.
const zone = 'Europe/Kyiv'

// Money and dates are written by our own code, not by Intl's Ukrainian
// locale: Node and browsers ship different versions of it ("₴" against
// "грн"), and a page rendered on the server must match the browser's.

// money: 125000 → "1 250 ₴", 125050 → "1 250,50 ₴".
export function money(kopecks: number) {
  const sign = kopecks < 0 ? '−' : ''
  const abs = Math.abs(kopecks)
  const whole = String(Math.floor(abs / 100)).replace(/\B(?=(\d{3})+$)/g, '\u00a0')
  const cents = abs % 100
  return `${sign}${whole}${cents ? ',' + String(cents).padStart(2, '0') : ''}\u00a0₴`
}

const months = ['січня', 'лютого', 'березня', 'квітня', 'травня', 'червня', 'липня', 'серпня', 'вересня', 'жовтня', 'листопада', 'грудня']
const monthsShort = ['січ', 'лют', 'бер', 'кві', 'тра', 'чер', 'лип', 'сер', 'вер', 'жов', 'лис', 'гру']
const weekdays = ['неділя', 'понеділок', 'вівторок', 'середа', 'четвер', 'п’ятниця', 'субота']

// Numbers only: those are the same in every version of Intl.
const partsOf = new Intl.DateTimeFormat('en-GB', {
  timeZone: zone, year: 'numeric', month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', weekday: 'short', hourCycle: 'h23',
})
const weekdayIndex: Record<string, number> = { Sun: 0, Mon: 1, Tue: 2, Wed: 3, Thu: 4, Fri: 5, Sat: 6 }

function kyiv(iso: string) {
  const p: Record<string, string> = {}
  for (const part of partsOf.formatToParts(new Date(iso))) p[part.type] = part.value
  return { day: Number(p.day), month: Number(p.month) - 1, year: Number(p.year), time: `${p.hour}:${p.minute}`, weekday: weekdayIndex[p.weekday!] ?? 0 }
}
const two = (n: number) => String(n).padStart(2, '0')

export const fmt = {
  // "14 лютого, субота, 19:00"
  when: (iso: string) => {
    const d = kyiv(iso)
    return `${d.day} ${months[d.month]}, ${weekdays[d.weekday]}, ${d.time}`
  },
  day: (iso: string) => {
    const d = kyiv(iso)
    return `${d.day} ${months[d.month]}`
  },
  short: (iso: string) => {
    const d = kyiv(iso)
    return `${d.day} ${monthsShort[d.month]}`
  },
  time: (iso: string) => kyiv(iso).time,
  // "14.02.2027, 19:00"
  full: (iso: string) => {
    const d = kyiv(iso)
    return `${two(d.day)}.${two(d.month + 1)}.${d.year}, ${d.time}`
  },
  dayNumber: (iso: string) => String(kyiv(iso).day),
  month: (iso: string) => monthsShort[kyiv(iso).month]!,
}

// plural picks the Ukrainian form for a number: 1 квиток, 2 квитки, 5 квитків.
export function plural(n: number, one: string, few: string, many: string) {
  const d = Math.abs(n) % 100
  const u = d % 10
  if (d > 10 && d < 20) return `${n} ${many}`
  if (u === 1) return `${n} ${one}`
  if (u >= 2 && u <= 4) return `${n} ${few}`
  return `${n} ${many}`
}

export const ticketsWord = (n: number) => plural(n, 'квиток', 'квитки', 'квитків')

export const categories: Record<string, string> = {
  concert: 'Концерт',
  theatre: 'Театр',
  standup: 'Стендап',
  lecture: 'Лекція',
  festival: 'Фестиваль',
  kids: 'Дітям',
  sport: 'Спорт',
  other: 'Інше',
}

export const orderStatus: Record<string, { text: string; tone: string }> = {
  pending: { text: 'Чекає оплати', tone: 'warn' },
  paid: { text: 'Оплачено', tone: 'ok' },
  expired: { text: 'Не оплачено вчасно', tone: '' },
  cancelled: { text: 'Скасовано', tone: '' },
  refunded: { text: 'Повернуто', tone: 'info' },
}

export const roles: Record<string, string> = {
  owner: 'Власник',
  manager: 'Менеджер',
  checker: 'Контролер',
}

// toLocalInput and fromLocalInput move a moment between the API (UTC) and
// <input type="datetime-local">, which has no zone. The organizer types
// Kyiv time wherever they are.
export function toLocalInput(iso: string | null) {
  if (!iso) return ''
  const parts = new Intl.DateTimeFormat('sv-SE', { dateStyle: 'short', timeStyle: 'short', timeZone: zone }).format(new Date(iso))
  return parts.replace(' ', 'T')
}

export function fromLocalInput(value: string) {
  if (!value) return null
  // Read the text as if it were UTC, then shift by Kyiv's offset at that moment.
  const asUtc = new Date(value + ':00Z')
  const shown = new Date(toLocalInput(asUtc.toISOString()) + ':00Z')
  return new Date(asUtc.getTime() - (shown.getTime() - asUtc.getTime())).toISOString()
}
