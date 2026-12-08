import { queryOptions } from '@tanstack/react-query'
import { api, type Recurrence, type WheelEvent } from './api'

export const recurrencesQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'recurrences'],
    queryFn: () => api<{ recurrences: Recurrence[]; canEdit: boolean }>(`/spaces/${spaceKey}/recurrences`),
  })

export const wheelQuery = (year: number, space: string) =>
  queryOptions({
    queryKey: ['wheel', year, space],
    queryFn: () => api<{ year: number; events: WheelEvent[] }>(`/wheel?year=${year}${space ? `&space=${encodeURIComponent(space)}` : ''}`),
  })

export const schedulePreviewQuery = (rrule: string, startDate: string) =>
  queryOptions({
    queryKey: ['schedule-preview', rrule, startDate],
    queryFn: () => api<{ rrule: string; dates: string[] }>('/schedule-preview', { method: 'POST', body: JSON.stringify({ rrule, startDate }) }),
    enabled: !!rrule && /^\d{4}-\d{2}-\d{2}$/.test(startDate),
    retry: false,
  })

export const monthNames = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
export const weekdayCodes = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const
export const weekdayNames: Record<string, string> = {
  MO: 'Monday',
  TU: 'Tuesday',
  WE: 'Wednesday',
  TH: 'Thursday',
  FR: 'Friday',
  SA: 'Saturday',
  SU: 'Sunday',
}
export const ordinals: [number, string][] = [
  [1, 'first'],
  [2, 'second'],
  [3, 'third'],
  [4, 'fourth'],
  [-1, 'last'],
]

/** A schedule as the simple builder edits it. */
export type Schedule = {
  repeat: 'yearly' | 'monthly' | 'weekly' | 'custom'
  /** Months between occurrences for monthly schedules (1, 3, 6). */
  every: number
  /** Month for yearly schedules, 1-12. */
  month: number
  /** Day rule: a day of the month (1-31, -1 for the last day) or a weekday in the month. */
  on: 'day' | 'weekday'
  day: number
  ordinal: number
  weekday: string
  /** Weekdays for weekly schedules. */
  weekdays: string[]
  custom: string
}

export const defaultSchedule: Schedule = {
  repeat: 'yearly',
  every: 1,
  month: 1,
  on: 'day',
  day: 1,
  ordinal: 1,
  weekday: 'MO',
  weekdays: ['MO'],
  custom: '',
}

/** Writes a builder schedule as an RRULE. */
export function toRRule(s: Schedule): string {
  const dayPart = s.on === 'day' ? `BYMONTHDAY=${s.day}` : `BYDAY=${s.ordinal}${s.weekday}`
  switch (s.repeat) {
    case 'yearly':
      return `FREQ=YEARLY;BYMONTH=${s.month};${dayPart}`
    case 'monthly':
      return `FREQ=MONTHLY${s.every > 1 ? `;INTERVAL=${s.every}` : ''};${dayPart}`
    case 'weekly':
      return `FREQ=WEEKLY;BYDAY=${(s.weekdays.length ? s.weekdays : ['MO']).join(',')}`
    default:
      return s.custom.trim().toUpperCase()
  }
}

function parts(rrule: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const p of rrule.replace(/^RRULE:/i, '').toUpperCase().split(';')) {
    const [k, v] = p.split('=')
    if (k && v) out[k] = v
  }
  return out
}

/** Reads an RRULE into the builder; rules it cannot show become custom. */
export function fromRRule(rrule: string): Schedule {
  const p = parts(rrule)
  const custom = { ...defaultSchedule, repeat: 'custom' as const, custom: rrule }
  const keys = Object.keys(p).filter((k) => k !== 'WKST')
  const dayRule = (): Partial<Schedule> | null => {
    if (p.BYMONTHDAY && !p.BYDAY && /^-?\d+$/.test(p.BYMONTHDAY)) return { on: 'day', day: Number(p.BYMONTHDAY) }
    const m = /^(-?\d)(MO|TU|WE|TH|FR|SA|SU)$/.exec(p.BYDAY ?? '')
    if (m && !p.BYMONTHDAY && ordinals.some(([n]) => n === Number(m[1]))) return { on: 'weekday', ordinal: Number(m[1]), weekday: m[2] }
    return null
  }
  if (p.FREQ === 'YEARLY' && /^\d+$/.test(p.BYMONTH ?? '') && !p.INTERVAL && keys.length === 3) {
    const d = dayRule()
    return d ? { ...defaultSchedule, repeat: 'yearly', month: Number(p.BYMONTH), ...d } : custom
  }
  if (p.FREQ === 'MONTHLY' && !p.BYMONTH && keys.length === (p.INTERVAL ? 3 : 2)) {
    const d = dayRule()
    return d ? { ...defaultSchedule, repeat: 'monthly', every: Number(p.INTERVAL ?? 1), ...d } : custom
  }
  if (p.FREQ === 'WEEKLY' && p.BYDAY && keys.length === 2 && p.BYDAY.split(',').every((d) => (weekdayCodes as readonly string[]).includes(d))) {
    return { ...defaultSchedule, repeat: 'weekly', weekdays: p.BYDAY.split(',') }
  }
  return custom
}

const dayText = (n: number) => (n === -1 ? 'the last day' : `day ${n}`)

/** Describes an RRULE in plain English, such as "Every year on the first Monday of March". */
export function describeRule(rrule: string): string {
  const s = fromRRule(rrule)
  const on = s.on === 'day' ? dayText(s.day) : `the ${ordinals.find(([n]) => n === s.ordinal)?.[1]} ${weekdayNames[s.weekday]}`
  switch (s.repeat) {
    case 'yearly':
      return s.on === 'day' && s.day > 0 ? `Every year on ${monthNames[s.month - 1]} ${s.day}` : `Every year on ${on} of ${monthNames[s.month - 1]}`
    case 'monthly': {
      const every = s.every === 1 ? 'Every month' : s.every === 3 ? 'Every quarter' : s.every === 6 ? 'Every six months' : `Every ${s.every} months`
      return `${every} on ${on}`
    }
    case 'weekly':
      return `Every week on ${s.weekdays.map((d) => weekdayNames[d]).join(', ')}`
    default: {
      const p = parts(rrule)
      const n = Number(p.INTERVAL ?? 1)
      const unit = { DAILY: 'day', WEEKLY: 'week', MONTHLY: 'month', YEARLY: 'year' }[p.FREQ ?? ''] ?? 'period'
      const simple = Object.keys(p).every((k) => k === 'FREQ' || k === 'INTERVAL' || k === 'WKST')
      const base = n > 1 ? `Every ${n} ${unit}s` : `Every ${unit}`
      return simple ? base : `${base} (${rrule})`
    }
  }
}

/** Fraction of the year (0 at January 1) where a date falls. */
export function yearFraction(date: string): number {
  const d = new Date(`${date}T00:00:00Z`)
  const start = Date.UTC(d.getUTCFullYear(), 0, 1)
  const end = Date.UTC(d.getUTCFullYear() + 1, 0, 1)
  return (d.getTime() - start) / (end - start)
}

/** A point on a circle, with 0 at the top and fractions running clockwise. */
export function polar(cx: number, cy: number, r: number, fraction: number): [number, number] {
  const a = fraction * 2 * Math.PI - Math.PI / 2
  return [cx + r * Math.cos(a), cy + r * Math.sin(a)]
}

/** An SVG path for a ring segment between two year fractions. */
export function ringSegment(cx: number, cy: number, r0: number, r1: number, f0: number, f1: number): string {
  const [x0, y0] = polar(cx, cy, r1, f0)
  const [x1, y1] = polar(cx, cy, r1, f1)
  const [x2, y2] = polar(cx, cy, r0, f1)
  const [x3, y3] = polar(cx, cy, r0, f0)
  const large = f1 - f0 > 0.5 ? 1 : 0
  const f = (n: number) => n.toFixed(2)
  return `M${f(x0)} ${f(y0)} A${r1} ${r1} 0 ${large} 1 ${f(x1)} ${f(y1)} L${f(x2)} ${f(y2)} A${r0} ${r0} 0 ${large} 0 ${f(x3)} ${f(y3)}Z`
}

/** Categories in a stable order: recurring categories by name, then reviews. */
export function categoriesOf(events: WheelEvent[]): string[] {
  const set = new Set(events.map((e) => e.category || 'Other'))
  const tail = ['Page reviews', 'Risk reviews', 'Control evidence']
  return [...[...set].filter((c) => !tail.includes(c)).sort(), ...tail.filter((c) => set.has(c))]
}

export type EventState = 'done' | 'overdue' | 'open' | 'planned'

export function eventState(e: WheelEvent, today: string): EventState {
  if (e.done) return 'done'
  if (e.kind === 'control_evidence' && e.status === 'overdue') return 'overdue'
  if (e.date < today && ((e.itemKey && !e.kind.startsWith('contract_')) || e.kind === 'page_review' || e.kind === 'control_evidence')) return 'overdue'
  return e.planned ? 'planned' : 'open'
}

/** Days of a month as calendar weeks starting on Monday; null pads the edges. */
export function monthGrid(year: number, month: number): (number | null)[][] {
  const first = new Date(Date.UTC(year, month - 1, 1))
  const days = new Date(Date.UTC(year, month, 0)).getUTCDate()
  const lead = (first.getUTCDay() + 6) % 7
  const cells: (number | null)[] = [...Array(lead).fill(null), ...Array.from({ length: days }, (_, i) => i + 1)]
  while (cells.length % 7) cells.push(null)
  const weeks: (number | null)[][] = []
  for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7))
  return weeks
}
