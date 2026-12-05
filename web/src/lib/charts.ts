import { queryOptions } from '@tanstack/react-query'
import { api, type ItemStats, type ItemStatRow } from './api'
import { categoryLabel, priorities } from './items'

/**
 * Charts of items in pages: counts per status, type, assignee and so on,
 * computed by the server over every item the reader may see.
 */

export type ChartKind = 'bar' | 'pie' | 'number' | 'trend' | 'table'
/** count, estimate (sum of estimates) or field:<key> (sum of a number field). */
export type Measure = string
export type Interval = 'day' | 'week' | 'month' | 'quarter'

export type ChartAttrs = {
  space?: string
  query?: string
  chart?: ChartKind
  by?: string
  split?: string
  measure?: Measure
  interval?: Interval
  periods?: number
  title?: string
}

export const chartKinds: { value: ChartKind; label: string }[] = [
  { value: 'bar', label: 'Bar chart' },
  { value: 'pie', label: 'Donut chart' },
  { value: 'table', label: 'Table' },
  { value: 'number', label: 'Single number' },
  { value: 'trend', label: 'Created vs resolved' },
]

export const dimensions: { value: string; label: string }[] = [
  { value: 'status', label: 'Status' },
  { value: 'category', label: 'Status category' },
  { value: 'type', label: 'Type' },
  { value: 'priority', label: 'Priority' },
  { value: 'assignee', label: 'Assignee' },
  { value: 'reporter', label: 'Reporter' },
  { value: 'label', label: 'Label' },
  { value: 'parent', label: 'Parent' },
  { value: 'space', label: 'Space' },
  { value: 'created:month', label: 'Created (month)' },
  { value: 'resolved:month', label: 'Resolved (month)' },
  { value: 'due:month', label: 'Due (month)' },
]

export const intervals: Interval[] = ['day', 'week', 'month', 'quarter']

export const statsQuery = (space: string, q: string, by: string, split: string, measure: Measure) =>
  queryOptions({
    queryKey: ['items', 'stats', space, q, by, split, measure],
    queryFn: () => {
      const p = new URLSearchParams({ q })
      if (by) p.set('by', by)
      if (split) p.set('split', split)
      if (measure !== 'count') p.set('measure', measure)
      return api<ItemStats>(`${space ? `/spaces/${space}` : ''}/items/stats?${p}`)
    },
    retry: false,
  })

/** The name a dimension shows; custom fields as their key. */
export function dimensionLabel(by: string): string {
  const d = dimensions.find((x) => x.value === by)
  if (d) return d.label
  if (by.startsWith('field:')) return by.slice(6)
  return by
}

/** A group's display label: status categories and priorities read nicely. */
export function groupLabel(by: string, key: string, label: string): string {
  if (by === 'category' && key in categoryLabel) return categoryLabel[key as keyof typeof categoryLabel]
  if (by === 'priority' && key) return key[0].toUpperCase() + key.slice(1)
  if (/^[a-z]+:(day|week|month|quarter|year)$/.test(by) && key) return periodLabel(key, by.split(':')[1] as Interval)
  return label
}

/** Categorical palette in fixed order (validated for colour vision deficiency on adjacent pairs). */
export const palette = ['#257de0', '#f47230', '#00b894', '#f2a600', '#ee7fac', '#008a17', '#6a4ce2', '#ec4647']
export const otherColor = '#94a3b8'

export type Slice = { key: string; label: string; value: number; count: number; color: string }

/**
 * Turns rows into at most max slices, in the server's order (the dimension's
 * natural order, so colours stay with their group); the rest fold into Other.
 * Groups that are not kept are the smallest ones.
 */
export function slices(rows: ItemStatRow[], by: string, max: number): Slice[] {
  const keep = new Set(
    [...rows]
      .sort((a, b) => b.value - a.value)
      .slice(0, rows.length > max ? max - 1 : max)
      .map((r) => r.key),
  )
  const out: Slice[] = []
  let other: Slice | null = null
  for (const r of rows) {
    if (keep.has(r.key)) out.push({ key: r.key, label: groupLabel(by, r.key, r.label), value: r.value, count: r.count, color: palette[out.length % palette.length] })
    else {
      other ??= { key: '\u0000other', label: 'Other', value: 0, count: 0, color: otherColor }
      other.value += r.value
      other.count += r.count
    }
  }
  if (other) out.push(other)
  return out
}

export type Pivot = {
  rows: { key: string; label: string }[]
  cols: { key: string; label: string; color: string }[]
  /** cells[row key][col key] */
  cells: Record<string, Record<string, number>>
  rowTotals: Record<string, number>
}

/**
 * Pivots split rows into a grid. Split groups beyond maxCols fold into Other
 * (by total size) so the colours never run out.
 */
export function pivot(rows: ItemStatRow[], by: string, split: string, maxCols = 8): Pivot {
  const out: Pivot = { rows: [], cols: [], cells: {}, rowTotals: {} }
  const colTotals = new Map<string, { label: string; total: number }>()
  for (const r of rows) {
    const k = r.splitKey ?? ''
    const c = colTotals.get(k) ?? { label: groupLabel(split, k, r.splitLabel ?? ''), total: 0 }
    c.total += r.value
    colTotals.set(k, c)
  }
  const all = [...colTotals.keys()]
  const keep = new Set([...all].sort((a, b) => colTotals.get(b)!.total - colTotals.get(a)!.total).slice(0, all.length > maxCols ? maxCols - 1 : maxCols))
  // Priorities and status categories have a natural order; other columns go largest first.
  const natural = split === 'priority' ? priorities : split === 'category' ? ['todo', 'in_progress', 'done'] : null
  if (natural) all.sort((a, b) => natural.indexOf(a as never) - natural.indexOf(b as never))
  else all.sort((a, b) => colTotals.get(b)!.total - colTotals.get(a)!.total)
  for (const k of all) if (keep.has(k)) out.cols.push({ key: k, label: colTotals.get(k)!.label, color: palette[out.cols.length % palette.length] })
  if (keep.size < all.length) out.cols.push({ key: '\u0000other', label: 'Other', color: otherColor })
  for (const r of rows) {
    if (!(r.key in out.cells)) {
      out.cells[r.key] = {}
      out.rowTotals[r.key] = 0
      out.rows.push({ key: r.key, label: groupLabel(by, r.key, r.label) })
    }
    const col = keep.has(r.splitKey ?? '') ? (r.splitKey ?? '') : '\u0000other'
    out.cells[r.key][col] = (out.cells[r.key][col] ?? 0) + r.value
    out.rowTotals[r.key] += r.value
  }
  return out
}

/** Start of the period that contains d (UTC), as YYYY-MM-DD; weeks start on Monday as in Postgres. */
export function periodStart(d: Date, interval: Interval): string {
  const y = d.getUTCFullYear()
  const m = d.getUTCMonth()
  let s: Date
  if (interval === 'day') s = new Date(Date.UTC(y, m, d.getUTCDate()))
  else if (interval === 'week') s = new Date(Date.UTC(y, m, d.getUTCDate() - ((d.getUTCDay() + 6) % 7)))
  else if (interval === 'month') s = new Date(Date.UTC(y, m, 1))
  else s = new Date(Date.UTC(y, m - (m % 3), 1))
  return s.toISOString().slice(0, 10)
}

/** The last n period starts up to and including the one containing now, oldest first. */
export function lastPeriods(now: Date, interval: Interval, n: number): string[] {
  const out: string[] = []
  let cur = new Date(periodStart(now, interval) + 'T00:00:00Z')
  for (let i = 0; i < n; i++) {
    out.unshift(cur.toISOString().slice(0, 10))
    if (interval === 'day') cur = new Date(cur.getTime() - 86400000)
    else if (interval === 'week') cur = new Date(cur.getTime() - 7 * 86400000)
    else cur = new Date(Date.UTC(cur.getUTCFullYear(), cur.getUTCMonth() - (interval === 'month' ? 1 : 3), 1))
  }
  return out
}

const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

export function periodLabel(start: string, interval: Interval | 'year'): string {
  const [y, m, d] = start.split('-').map(Number)
  if (interval === 'year') return String(y)
  if (interval === 'quarter') return `Q${Math.floor((m - 1) / 3) + 1} ${y}`
  if (interval === 'month') return `${months[m - 1]} ${y}`
  return `${d} ${months[m - 1]}`
}

/** Values of rows (grouped by a date dimension) for the given periods; missing periods are 0. */
export function series(rows: ItemStatRow[], periods: string[]): number[] {
  const by = new Map(rows.map((r) => [r.key, r.value]))
  return periods.map((p) => by.get(p) ?? 0)
}

const quote = (s: string) => `"${s.replace(/\\/g, '\\\\').replace(/"/g, '\\"')}"`

/**
 * A query clause that selects one group, for drilling from a chart to the
 * item list; null where the query language cannot express it.
 */
export function groupClause(by: string, key: string): string | null {
  switch (by) {
    case 'status':
    case 'type':
    case 'priority':
    case 'space':
      return key ? `${by} = ${quote(key)}` : null
    case 'category':
      return `statusCategory = ${key}`
    case 'label':
      return key ? `label = ${quote(key)}` : 'label IS EMPTY'
    case 'parent':
      return key ? `parent = ${key}` : 'parent IS EMPTY'
  }
  return null
}

/** Combines a chart's query with a group clause, keeping any ORDER BY at the end. */
export function drillQuery(query: string, clause: string): string {
  const m = /\s*\bORDER\s+BY\b[\s\S]*$/i.exec(query)
  const where = (m ? query.slice(0, m.index) : query).trim()
  const order = m ? ' ' + m[0].trim() : ''
  return (where ? `(${where}) AND ${clause}` : clause) + order
}

/** Formats a measure value: whole numbers plain, others with one decimal. */
export function fmt(v: number): string {
  return Number.isInteger(v) ? v.toLocaleString('en') : v.toLocaleString('en', { maximumFractionDigits: 1 })
}
