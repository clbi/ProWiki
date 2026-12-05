import { queryOptions } from '@tanstack/react-query'
import { api, type SearchKind, type SearchResult } from './api'

export const searchQuery = (q: string, opts: { kind?: SearchKind; space?: string; label?: string; limit?: number } = {}) => {
  const params = new URLSearchParams({ q: q.trim() })
  if (opts.label) params.set('label', opts.label)
  if (opts.kind) params.set('kind', opts.kind)
  if (opts.space) params.set('space', opts.space)
  if (opts.limit) params.set('limit', String(opts.limit))
  return queryOptions({
    queryKey: ['search', q.trim(), opts.kind ?? '', opts.space ?? '', opts.label ?? '', opts.limit ?? 20],
    queryFn: () => api<{ results: SearchResult[] }>(`/search?${params}`),
    enabled: q.trim().length > 0 || !!opts.label,
    staleTime: 10_000,
  })
}

/** Splits a snippet into plain and highlighted parts (see SearchResult.snippet). */
export function snippetParts(snippet: string): { text: string; mark: boolean }[] {
  const parts: { text: string; mark: boolean }[] = []
  let mark = false
  let text = ''
  for (const ch of snippet) {
    if (ch === '\u0002' || ch === '\u0003') {
      if (text) parts.push({ text, mark })
      text = ''
      mark = ch === '\u0002'
    } else {
      text += ch
    }
  }
  if (text) parts.push({ text, mark })
  return parts
}

/** Where a result opens: route and params. */
export function resultTarget(r: SearchResult) {
  if (r.itemKey) return { to: '/spaces/$key/items/$itemKey' as const, params: { key: r.spaceKey, itemKey: r.itemKey } }
  return { to: '/spaces/$key/pages/$pageId' as const, params: { key: r.spaceKey, pageId: r.pageId ?? r.id } }
}
