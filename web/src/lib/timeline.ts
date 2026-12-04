import { queryOptions } from '@tanstack/react-query'
import { api, type Item, type Timeline } from './api'

export const timelineQuery = (space: string, q: string) =>
  queryOptions({
    queryKey: ['timeline', space, q],
    queryFn: () => api<Timeline>(`/timeline?q=${encodeURIComponent(q)}${space ? `&space=${encodeURIComponent(space)}` : ''}`),
    retry: false,
  })

export type Zoom = 'weeks' | 'months' | 'quarters'
export type GroupBy = 'parent' | 'space' | 'assignee' | 'type' | 'none'

export const pxPerDay: Record<Zoom, number> = { weeks: 26, months: 7, quarters: 2.4 }

const ms = 86400000
const toUTC = (d: string) => Date.UTC(Number(d.slice(0, 4)), Number(d.slice(5, 7)) - 1, Number(d.slice(8, 10)))
const fromUTC = (t: number) => new Date(t).toISOString().slice(0, 10)

export const addDays = (d: string, n: number) => fromUTC(toUTC(d) + n * ms)
export const daysBetween = (a: string, b: string) => Math.round((toUTC(b) - toUTC(a)) / ms)

export type Span = { start: string; end: string }

/** The dates an item covers: start to due, or one day when only one is set. */
export function spanOf(it: Pick<Item, 'startDate' | 'dueDate'>): Span | null {
  const s = it.startDate
  const e = it.dueDate
  if (!s && !e) return null
  if (s && e) return s <= e ? { start: s, end: e } : { start: e, end: s }
  const d = (s ?? e)!
  return { start: d, end: d }
}

/** Whole months around the items' dates and today, with some room on both sides. */
export function rangeOf(spans: Span[], today: string): Span {
  let lo = addDays(today, -30)
  let hi = addDays(today, 90)
  for (const s of spans) {
    if (addDays(s.start, -14) < lo) lo = addDays(s.start, -14)
    if (addDays(s.end, 30) > hi) hi = addDays(s.end, 30)
  }
  const start = `${lo.slice(0, 7)}-01`
  const next = new Date(Date.UTC(Number(hi.slice(0, 4)), Number(hi.slice(5, 7)), 1))
  return { start, end: addDays(fromUTC(next.getTime()), -1) }
}

export type Tick = { label: string; start: string; days: number }

const monthShort = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

/** Header rows for a range: months over weeks, or quarters over months. */
export function ticks(range: Span, zoom: Zoom): { top: Tick[]; bottom: Tick[] } {
  const months: Tick[] = []
  for (let d = range.start; d <= range.end; ) {
    const y = Number(d.slice(0, 4))
    const m = Number(d.slice(5, 7))
    const next = fromUTC(Date.UTC(y, m, 1))
    const end = next > range.end ? addDays(range.end, 1) : next
    months.push({ label: `${monthShort[m - 1]} ${y}`, start: d, days: daysBetween(d, end) })
    d = next
  }
  if (zoom === 'quarters') {
    const quarters: Tick[] = []
    for (const m of months) {
      const q = `Q${Math.floor((Number(m.start.slice(5, 7)) - 1) / 3) + 1} ${m.start.slice(0, 4)}`
      const last = quarters[quarters.length - 1]
      if (last?.label === q) last.days += m.days
      else quarters.push({ label: q, start: m.start, days: m.days })
    }
    return { top: quarters, bottom: months.map((m) => ({ ...m, label: m.label.slice(0, 3) })) }
  }
  if (zoom === 'months') return { top: months, bottom: [] }
  // Weeks start on Monday; the first one may be cut by the range start.
  const weeks: Tick[] = []
  const first = toUTC(range.start)
  const dow = (new Date(first).getUTCDay() + 6) % 7
  let d = range.start
  let len = 7 - dow
  while (d <= range.end) {
    const days = Math.min(len, daysBetween(d, range.end) + 1)
    weeks.push({ label: String(Number(d.slice(8, 10))), start: d, days })
    d = addDays(d, days)
    len = 7
  }
  return { top: months, bottom: weeks }
}

export type Group = { key: string; label: string; header: Item | null; items: Item[] }

/** Groups items into rows. Grouping by parent puts parents in the list on their group's header row. */
export function groupItems(items: Item[], by: GroupBy): Group[] {
  if (by === 'none') return [{ key: '', label: '', header: null, items }]
  const byId = new Map(items.map((i) => [i.id, i]))
  const parentIds = new Set(items.map((i) => i.parentId).filter((id): id is string => !!id && byId.has(id)))
  const groups = new Map<string, Group>()
  const add = (key: string, label: string, it: Item | null, header: Item | null = null) => {
    let g = groups.get(key)
    if (!g) groups.set(key, (g = { key, label, header, items: [] }))
    if (header) g.header = header
    if (it) g.items.push(it)
  }
  for (const it of items) {
    switch (by) {
      case 'parent':
        if (parentIds.has(it.id)) add(it.id, `${it.key} ${it.title}`, null, it)
        else if (it.parentId) add(it.parentId, `${it.parentKey} ${it.parentTitle ?? ''}`.trim(), it)
        else add('', 'No parent', it)
        break
      case 'space':
        add(it.spaceKey, it.spaceKey, it)
        break
      case 'assignee':
        add(it.assignee?.id ?? '', it.assignee?.displayName ?? 'Unassigned', it)
        break
      case 'type':
        add(it.typeId, it.typeName, it)
        break
    }
  }
  const first = (g: Group) => {
    const dates = [g.header, ...g.items].map((i) => (i ? spanOf(i)?.start : undefined)).filter((d): d is string => !!d)
    return dates.length ? dates.sort()[0] : '9999'
  }
  return [...groups.values()].sort((a, b) => (a.key === '') !== (b.key === '') ? (a.key === '' ? 1 : -1) : first(a).localeCompare(first(b)) || a.label.localeCompare(b.label))
}

/** Sorts items in a group by start date, then key number. */
export function byStart(a: Item, b: Item): number {
  return (spanOf(a)?.start ?? '9999').localeCompare(spanOf(b)?.start ?? '9999') || a.number - b.number
}

export type DragMode = 'move' | 'start' | 'end'

/** A span after dragging it by some days, keeping the start on or before the end. */
export function dragSpan(s: Span, mode: DragMode, days: number): Span {
  if (mode === 'move') return { start: addDays(s.start, days), end: addDays(s.end, days) }
  if (mode === 'start') {
    const start = addDays(s.start, days)
    return { start: start > s.end ? s.end : start, end: s.end }
  }
  const end = addDays(s.end, days)
  return { start: s.start, end: end < s.start ? s.start : end }
}

/** The patch that saves a dragged span. Items with only a due date keep it that way. */
export function spanPatch(it: Pick<Item, 'startDate' | 'dueDate' | 'version'>, s: Span, milestone: boolean): Record<string, unknown> {
  if (milestone || (!it.startDate && it.dueDate)) return { dueDate: s.end, baseVersion: it.version }
  if (it.startDate && !it.dueDate && s.start === s.end) return { startDate: s.start, baseVersion: it.version }
  return { startDate: s.start, dueDate: s.end, baseVersion: it.version }
}

/** Combines a "hide done" filter with the user's query, keeping its ORDER BY at the end. */
export function withOpenOnly(q: string, openOnly: boolean): string {
  if (!openOnly) return q
  const m = /\border\s+by\b/i.exec(q)
  const where = (m ? q.slice(0, m.index) : q).trim()
  const order = m ? ' ' + q.slice(m.index).trim() : ''
  return (where ? `category != done AND (${where})` : 'category != done') + order
}

/** An elbow path from the end of one bar to the start of another. */
export function dependencyPath(x1: number, y1: number, x2: number, y2: number): string {
  if (x2 - x1 >= 16) {
    const mid = x1 + 8
    return `M${x1} ${y1} H${mid} V${y2} H${x2}`
  }
  const half = y2 > y1 ? 16 : -16
  return `M${x1} ${y1} H${x1 + 8} V${y1 + half} H${x2 - 8} V${y2} H${x2}`
}
