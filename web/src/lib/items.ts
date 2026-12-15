import { type QueryClient, queryOptions } from '@tanstack/react-query'
import { api, type FieldDef, type Item, type ItemType, type ItemView, type Priority, type StatusCategory, type Workflow } from './api'

export const itemTypesQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'item-types'],
    queryFn: () => api<{ itemTypes: ItemType[] }>(`/spaces/${spaceKey}/item-types`).then((r) => r.itemTypes),
  })

export const workflowsQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'workflows'],
    queryFn: () => api<{ workflows: Workflow[] }>(`/spaces/${spaceKey}/workflows`).then((r) => r.workflows),
  })

export const itemsQuery = (spaceKey: string, q: string, limit = 500) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'items', q, limit],
    queryFn: () =>
      api<{ items: Item[]; truncated: boolean }>(`/spaces/${spaceKey}/items?q=${encodeURIComponent(q)}&limit=${limit}`),
    retry: false,
  })

export const itemQuery = (key: string) =>
  queryOptions({ queryKey: ['items', key], queryFn: () => api<ItemView>(`/items/${key}`) })

/** Top-level query keys of views built from items besides item lists: they go stale whenever an item changes. */
const itemDerived = new Set(['items', 'timeline', 'risks', 'ideas', 'wheel', 'activity', 'search', 'compliance', 'tests'])

/**
 * Call after any item change (create, edit, move, delete, risk assessment). It stores the
 * changed item's new view when there is one, and marks every list, board, count, timeline,
 * register and feed that shows items as stale, so no page keeps showing the old item.
 */
export function itemsChanged(qc: QueryClient, changed?: ItemView): Promise<void> {
  const own = changed ? itemQuery(changed.item.key).queryKey : undefined
  if (changed && own) qc.setQueryData(own, changed)
  return qc.invalidateQueries({
    predicate: ({ queryKey: k }) => {
      if (own && k.length === own.length && k[0] === own[0] && k[1] === own[1]) return false
      return (k[0] === 'spaces' && k[2] === 'items') || itemDerived.has(String(k[0]))
    },
  })
}

export const priorities: Priority[] = ['highest', 'high', 'medium', 'low', 'lowest']

export const categoryLabel: Record<StatusCategory, string> = { todo: 'To do', in_progress: 'In progress', done: 'Done' }

const categoryOrder: Record<StatusCategory, number> = { todo: 0, in_progress: 1, done: 2 }

// Static class names so Tailwind keeps them.
export const typeColorClass: Record<string, string> = {
  slate: 'bg-slate-500',
  red: 'bg-red-500',
  orange: 'bg-orange-500',
  amber: 'bg-amber-500',
  green: 'bg-green-600',
  teal: 'bg-teal-500',
  sky: 'bg-sky-500',
  blue: 'bg-blue-600',
  violet: 'bg-violet-500',
  pink: 'bg-pink-500',
}

export const typeColors = Object.keys(typeColorClass) as ItemType['color'][]

export const categoryClass: Record<StatusCategory, string> = {
  todo: 'bg-slate-100 text-slate-700',
  in_progress: 'bg-blue-100 text-blue-800',
  done: 'bg-green-100 text-green-800',
}

export type BoardColumn = {
  name: string
  category: StatusCategory
  /** Status id per workflow id: where an item of that workflow lands in this column. */
  statusByWorkflow: Record<string, string>
  wipLimit: number | null
}

/** Merges the statuses of the given workflows into board columns by name,
 * ordered by category and then by position. */
export function boardColumns(workflows: Workflow[]): BoardColumn[] {
  const cols = new Map<string, BoardColumn & { pos: number }>()
  for (const wf of workflows) {
    for (const s of wf.statuses) {
      const k = s.name.toLowerCase()
      let c = cols.get(k)
      if (!c) {
        c = { name: s.name, category: s.category, statusByWorkflow: {}, wipLimit: null, pos: s.position }
        cols.set(k, c)
      }
      c.statusByWorkflow[wf.id] = s.id
      c.pos = Math.min(c.pos, s.position)
      if (s.wipLimit) c.wipLimit = (c.wipLimit ?? 0) + s.wipLimit
    }
  }
  return [...cols.values()]
    .sort((a, b) => categoryOrder[a.category] - categoryOrder[b.category] || a.pos - b.pos)
    .map(({ pos: _pos, ...c }) => c)
}

/** Groups items into columns by status id, each sorted by rank. */
export function groupByColumn(columns: BoardColumn[], items: Item[]): Item[][] {
  const index = new Map<string, number>()
  columns.forEach((c, i) => Object.values(c.statusByWorkflow).forEach((id) => index.set(id, i)))
  const out = columns.map(() => [] as Item[])
  for (const it of items) {
    const i = index.get(it.statusId)
    if (i !== undefined) out[i].push(it)
  }
  out.forEach((list) => list.sort((a, b) => a.rank - b.rank))
  return out
}

/** Adds or replaces the ORDER BY part of a query. */
export function withOrder(q: string, field: string, desc: boolean): string {
  const base = q.replace(/\s*\border\s+by\b[\s\S]*$/i, '').trim()
  return `${base} ORDER BY ${field}${desc ? ' DESC' : ''}`.trim()
}

/** Reads the first ORDER BY field and direction of a query. */
export function currentOrder(q: string): { field: string; desc: boolean } | null {
  const m = /\border\s+by\s+([\w.]+)(\s+(asc|desc))?/i.exec(q)
  return m ? { field: m[1].toLowerCase(), desc: (m[3] ?? '').toLowerCase() === 'desc' } : null
}

/** Required fields of the item's type that have no value yet. */
export function missingRequired(fields: FieldDef[], values: Item['fields']): FieldDef[] {
  return fields.filter((f) => f.required && (values?.[f.key] === null || values?.[f.key] === undefined))
}

export function formatValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '—'
  if (Array.isArray(v)) return v.length ? v.join(', ') : '—'
  if (typeof v === 'boolean') return v ? 'Yes' : 'No'
  return String(v)
}
