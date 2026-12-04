import { queryOptions } from '@tanstack/react-query'
import { api, type Classification, type PageComment, type PageDraft, type PageNode, type PageStatus, type PageTemplate, type PageView, type RegisterRow } from './api'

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

export const pageCommentsQuery = (pageId: string) =>
  queryOptions({
    queryKey: ['pages', pageId, 'comments'],
    queryFn: () => api<{ comments: PageComment[] }>(`/pages/${pageId}/comments`),
  })

/** Groups comments into threads: each root in order, with its replies. */
export function threadsOf(comments: PageComment[]): { root: PageComment; replies: PageComment[] }[] {
  const byRoot = new Map<string, PageComment[]>()
  for (const c of comments) if (c.parentId) byRoot.set(c.parentId, [...(byRoot.get(c.parentId) ?? []), c])
  return comments.filter((c) => !c.parentId).map((root) => ({ root, replies: byRoot.get(root.id) ?? [] }))
}

export const templatesQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'templates'],
    queryFn: () => api<{ templates: PageTemplate[]; canManage: boolean; canManageGlobal: boolean }>(`/spaces/${spaceKey}/templates`),
  })

export const pageRegisterQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'page-register'],
    queryFn: () => api<{ pages: RegisterRow[] }>(`/spaces/${spaceKey}/page-register`),
  })

export const statusLabels: Record<Exclude<PageStatus, ''>, string> = {
  draft: 'Draft',
  in_review: 'In review',
  approved: 'Approved',
  retired: 'Retired',
}

export const classificationLabels: Record<Exclude<Classification, ''>, string> = {
  public: 'Public',
  internal: 'Internal',
  confidential: 'Confidential',
  restricted: 'Restricted',
}

/** How a review date reads, relative to today (YYYY-MM-DD strings). */
export function reviewState(reviewDate: string | null, today: string): { label: string; tone: 'none' | 'ok' | 'soon' | 'overdue' } {
  if (!reviewDate) return { label: 'No review date', tone: 'none' }
  const days = Math.round((Date.parse(reviewDate) - Date.parse(today)) / 86_400_000)
  if (days < 0) return { label: `Review overdue by ${-days} ${-days === 1 ? 'day' : 'days'}`, tone: 'overdue' }
  if (days === 0) return { label: 'Review due today', tone: 'overdue' }
  if (days <= 30) return { label: `Review in ${days} ${days === 1 ? 'day' : 'days'}`, tone: 'soon' }
  return { label: `Review ${reviewDate}`, tone: 'ok' }
}

/** Today's date in the browser's time zone as YYYY-MM-DD. */
export function todayISO(): string {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Groups templates for the picker: this space, global, then built-in. */
export function groupTemplates(list: PageTemplate[]): { label: string; templates: PageTemplate[] }[] {
  const groups = [
    { label: 'This space', templates: list.filter((t) => t.scope === 'space') },
    { label: 'Organization', templates: list.filter((t) => t.scope === 'global') },
    { label: 'Built-in', templates: list.filter((t) => t.scope === 'builtin') },
  ]
  return groups.filter((g) => g.templates.length > 0)
}

export const draftQuery = (pageId: string) => ({
  queryKey: ['pages', pageId, 'draft'],
  queryFn: () => api<PageDraft>(`/pages/${pageId}/draft`),
})

/** Plain text of a document, for word diffs. */
export function docText(doc: unknown): string {
  const out: string[] = []
  const walk = (n: unknown) => {
    if (!n || typeof n !== 'object') return
    const node = n as { type?: string; text?: string; content?: unknown[] }
    if (node.type === 'text' && node.text) out.push(node.text)
    for (const c of node.content ?? []) walk(c)
    if (node.type && node.type !== 'text' && node.type !== 'doc') out.push('\n')
  }
  walk(doc)
  return out.join('').replace(/\n{2,}/g, '\n').trim()
}
