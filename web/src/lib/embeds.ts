import { queryOptions } from '@tanstack/react-query'
import { api, type Item } from './api'

export type EmbedKind = 'itemEmbed' | 'itemList' | 'boardEmbed'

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
