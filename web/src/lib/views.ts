import { queryOptions } from '@tanstack/react-query'
import { api } from './api'

export type ViewKind = 'list' | 'board'

export type SavedView = {
  id: string
  ownerId: string
  ownerName: string
  kind: ViewKind
  name: string
  query: string
  config: Record<string, unknown>
  shared: boolean
  updatedAt: string
}

export type ViewInput = { kind: ViewKind; name: string; query: string; config: Record<string, unknown>; shared: boolean }

export const viewsQuery = (spaceKey: string, kind: ViewKind) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'views', kind],
    queryFn: () => api<{ views: SavedView[] }>(`/spaces/${spaceKey}/views?kind=${kind}`).then((r) => r.views),
  })

/** Board settings stored in a board view. */
export type BoardConfig = { typeFilter: string; lanes: 'none' | 'assignee' | 'parent'; mine: boolean; recentDone: boolean }

export const defaultBoardConfig: BoardConfig = { typeFilter: '', lanes: 'none', mine: false, recentDone: true }

/** Reads a stored board config, falling back to defaults for unknown or missing values. */
export function boardConfig(raw: Record<string, unknown>): BoardConfig {
  const lanes = raw.lanes === 'assignee' || raw.lanes === 'parent' ? raw.lanes : 'none'
  return {
    typeFilter: typeof raw.typeFilter === 'string' ? raw.typeFilter : '',
    lanes,
    mine: raw.mine === true,
    recentDone: raw.recentDone !== false,
  }
}

/** Adds and removes labels the way the bulk endpoint does. */
export function editLabels(labels: string[], add: string[], remove: string[]): string[] {
  const drop = new Set(remove)
  return [...new Set([...labels, ...add])].filter((l) => !drop.has(l))
}
