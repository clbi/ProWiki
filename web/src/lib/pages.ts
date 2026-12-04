import { queryOptions } from '@tanstack/react-query'
import { api, type PageNode, type PageView } from './api'

export const pageTreeQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'pages'],
    queryFn: () => api<{ pages: PageNode[] }>(`/spaces/${spaceKey}/pages`),
  })

export const pageQuery = (id: string) =>
  queryOptions({ queryKey: ['pages', id], queryFn: () => api<PageView>(`/pages/${id}`) })

export type TreeItem = PageNode & { children: TreeItem[] }

/** Builds a nested tree from the flat, ordered list the API returns. */
export function buildTree(nodes: PageNode[]): TreeItem[] {
  const byId = new Map<string, TreeItem>()
  for (const n of nodes) byId.set(n.id, { ...n, children: [] })
  const roots: TreeItem[] = []
  for (const n of nodes) {
    const item = byId.get(n.id)!
    const parent = n.parentId ? byId.get(n.parentId) : undefined
    if (parent) parent.children.push(item)
    else if (!n.parentId) roots.push(item)
  }
  const sort = (items: TreeItem[]) => {
    items.sort((a, b) => a.position - b.position || a.title.localeCompare(b.title))
    items.forEach((i) => sort(i.children))
  }
  sort(roots)
  return roots
}

/** True if candidate is id itself or one of its descendants. */
export function isSelfOrDescendant(nodes: PageNode[], id: string, candidate: string): boolean {
  const parent = new Map(nodes.map((n) => [n.id, n.parentId]))
  for (let cur: string | null | undefined = candidate; cur; cur = parent.get(cur)) {
    if (cur === id) return true
  }
  return false
}
