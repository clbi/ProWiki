import { queryOptions } from '@tanstack/react-query'
import { api } from './api'
import type { AccessGrant, AccessPrincipal, AccessRestrictions, AccessSpace, UserAccess } from './api.gen'

/** The access overview for global admins: who has access to which space
 * and why, and one user's effective access. Read-only. */

export const accessKeys = {
  spaces: ['access', 'spaces'] as const,
  space: (key: string) => ['access', 'spaces', key] as const,
  user: (id: string) => ['access', 'users', id] as const,
}

export const accessSpacesQuery = queryOptions({
  queryKey: accessKeys.spaces,
  queryFn: () => api<{ spaces: AccessSpace[] }>('/admin/access/spaces'),
})

export const accessRestrictionsQuery = (key: string) =>
  queryOptions({ queryKey: accessKeys.space(key), queryFn: () => api<AccessRestrictions>(`/admin/access/spaces/${key}`) })

export const userAccessQuery = (id: string) =>
  queryOptions({ queryKey: accessKeys.user(id), queryFn: () => api<UserAccess>(`/admin/access/users/${id}`) })

export type AccessRole = AccessGrant['role']
export const roles: AccessRole[] = ['admin', 'editor', 'viewer']
export const roleLabel: Record<AccessRole | 'none', string> = { admin: 'Admin', editor: 'Editor', viewer: 'Viewer', none: 'No access' }

/** Splits a space's grants by role, highest first. */
export function grantsByRole(grants: AccessGrant[]): Record<AccessRole, AccessGrant[]> {
  const out: Record<AccessRole, AccessGrant[]> = { admin: [], editor: [], viewer: [] }
  for (const g of grants) out[g.role].push(g)
  return out
}

/** A short summary of the restrictions inside a space, or '' when there are none. */
export function restrictionSummary(s: Pick<AccessSpace, 'restrictedPages' | 'restrictedItems' | 'restrictedTypes' | 'restrictedFields'>) {
  const parts: string[] = []
  const add = (n: number, one: string, many: string) => n > 0 && parts.push(`${n} ${n === 1 ? one : many}`)
  add(s.restrictedPages, 'page', 'pages')
  add(s.restrictedItems, 'item', 'items')
  add(s.restrictedTypes, 'item type', 'item types')
  add(s.restrictedFields, 'field', 'fields')
  return parts.join(', ')
}

/** How a grant reaches the user: directly or through a group. */
export function grantSource(g: AccessGrant) {
  return g.type === 'user' ? 'Directly' : `Group ${g.name || '(deleted)'}`
}

/** A principal's display name, also for users and groups that were deleted. */
export function principalName(p: AccessPrincipal) {
  if (p.missing) return p.type === 'user' ? '(deleted user)' : '(deleted group)'
  return p.name || p.email || p.id
}

/** True when anyone matches the filter text: the space's key or name, or a
 * user or group granted or denied the space. */
export function spaceMatches(s: AccessSpace, q: string) {
  const t = q.trim().toLowerCase()
  if (!t) return true
  const names = [s.key, s.name, ...s.grants.map(principalName), ...s.grants.map((g) => g.email ?? ''), ...s.denied.map(principalName)]
  return names.some((n) => n.toLowerCase().includes(t))
}

type UserSpace = UserAccess['spaces'][number]

/** What a user cannot reach inside a space they have access to. */
export function blockedSummary(s: UserSpace) {
  if (s.role === 'none' || s.bypassesRestrictions) return ''
  const parts: string[] = []
  const hiddenPages = s.pages.filter((p) => !p.canView).length
  const readOnlyPages = s.pages.filter((p) => p.canView && !p.canEdit).length
  const hiddenItems = s.items.filter((i) => !i.canView).length
  const hiddenTypes = s.types.filter((t) => !t.canView).length
  if (hiddenPages) parts.push(`${hiddenPages} ${hiddenPages === 1 ? 'page' : 'pages'} hidden`)
  if (readOnlyPages && s.role !== 'viewer') parts.push(`${readOnlyPages} read-only`)
  if (hiddenItems) parts.push(`${hiddenItems} ${hiddenItems === 1 ? 'item' : 'items'} hidden`)
  if (hiddenTypes) parts.push(`${hiddenTypes} item ${hiddenTypes === 1 ? 'type' : 'types'} hidden`)
  if (s.hiddenFields.length) parts.push(`${s.hiddenFields.length} ${s.hiddenFields.length === 1 ? 'field' : 'fields'} hidden`)
  return parts.join(', ')
}

/** Why the user has the role they have in the space, in one sentence. */
export function roleReason(s: UserSpace, globalAdmin: boolean) {
  if (globalAdmin) return 'Global admin: admin in every space'
  if (s.deniedBy.length) return `Denied through ${s.deniedBy.map(principalName).join(', ')}; a denial wins over every grant`
  if (s.archived && s.grants.some((g) => g.role !== 'viewer')) return 'Archived space: everyone is read-only'
  return ''
}
