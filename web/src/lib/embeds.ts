import { queryOptions } from '@tanstack/react-query'
import { api, type Item } from './api'

export type EmbedKind = 'itemEmbed' | 'itemList' | 'boardEmbed' | 'itemChart'

/** Items for a list embed: one space, or every space the reader can see. */
export const embedItemsQuery = (space: string, q: string, limit: number) =>
  queryOptions({
    queryKey: space ? ['spaces', space, 'items', q, limit] : ['items', 'query', q, limit],
    queryFn: () =>
      api<{ items: Item[]; truncated: boolean }>(`${space ? `/spaces/${space}` : ''}/items?q=${encodeURIComponent(q)}&limit=${limit}`),
  })

/** Turns " prod-12 " or a pasted item URL into PROD-12. */
export function normalizeKey(s: string): string {
  const m = /([A-Za-z][A-Za-z0-9]*-\d+)\s*\/?\s*$/.exec(s.trim())
  return (m ? m[1] : s.trim()).toUpperCase()
}

/** One line describing an embed's settings. */
export function embedSummary(kind: EmbedKind, a: { key?: string; space?: string; query?: string; limit?: number }): string {
  if (kind === 'itemEmbed') return a.key || 'Item'
  const where = a.space ? `${a.space}` : 'All spaces'
  const what = a.query ? ` · ${a.query}` : ''
  return kind === 'boardEmbed' ? `Board ${where}${what}` : `${where}${what}`
}

/** Columns an item list can show, in display order. */
export const listColumns = [
  { key: 'type', label: 'Type' },
  { key: 'key', label: 'Key' },
  { key: 'title', label: 'Title' },
  { key: 'status', label: 'Status' },
  { key: 'priority', label: 'Priority' },
  { key: 'assignee', label: 'Assignee' },
  { key: 'due', label: 'Due' },
  { key: 'labels', label: 'Labels' },
  { key: 'estimate', label: 'Estimate' },
  { key: 'updated', label: 'Updated' },
] as const

export type ListColumn = (typeof listColumns)[number]['key']

export const defaultListColumns: ListColumn[] = ['type', 'key', 'title', 'status', 'assignee']

/** Parses the columns attribute ("key,title,due"); empty or unknown means the defaults. Title is always shown. */
export function parseColumns(s: string | undefined): ListColumn[] {
  const known = new Set<string>(listColumns.map((c) => c.key))
  const chosen = new Set((s ?? '').split(',').map((c) => c.trim()).filter((c) => known.has(c)))
  if (chosen.size === 0) return defaultListColumns
  chosen.add('title')
  return listColumns.map((c) => c.key).filter((c) => chosen.has(c))
}
