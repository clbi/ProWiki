import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type AdminUser, api, type Group, type PasswordLink, type User } from './api'
import type { GraphSync, SCIMToken } from './api.gen'
import { groupsQuery } from './groups'

/** The people directory for admins: users, groups and their members, SCIM
 * tokens and Graph group sync. Screens use these queries and mutations
 * instead of calling the API, so cache keys and refreshes live in one place. */

export type UsersView = { users: AdminUser[]; localAccounts: boolean; emailEnabled: boolean }
export type GroupMember = { userId: string; displayName: string; email: string; source: string }

export const directoryKeys = {
  users: ['admin-users'] as const,
  usersMatching: (q: string) => ['admin-users', q] as const,
  members: (groupId: string) => ['groups', groupId, 'members'] as const,
  scim: ['scim'] as const,
  graphSync: ['graph-sync'] as const,
}

export const adminUsersQuery = (q: string) =>
  queryOptions({ queryKey: directoryKeys.usersMatching(q), queryFn: () => api<UsersView>(`/admin/users?q=${encodeURIComponent(q)}`) })

export const groupMembersQuery = (groupId: string) =>
  queryOptions({ queryKey: directoryKeys.members(groupId), queryFn: () => api<{ members: GroupMember[] }>(`/groups/${groupId}/members`) })

export const scimQuery = queryOptions({ queryKey: directoryKeys.scim, queryFn: () => api<{ url: string; tokens: SCIMToken[] }>('/admin/scim') })

export const graphSyncQuery = queryOptions({ queryKey: directoryKeys.graphSync, queryFn: () => api<GraphSync>('/admin/graph-sync') })

export const useAdminUsers = (q: string) => useQuery(adminUsersQuery(q))

/** Invites a local account; the result carries the invite link. */
export function useInviteUser() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: { email: string; displayName: string; globalRole: User['globalRole']; sendEmail: boolean }) =>
      api<{ user: User; invite: PasswordLink }>('/admin/users', { method: 'POST', body: JSON.stringify(v) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: directoryKeys.users }),
  })
}

/** Changes a user's global role or status. */
export function useUpdateUser(userId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (patch: Partial<Pick<User, 'globalRole' | 'status'>>) =>
      api<{ user: User }>(`/admin/users/${userId}`, { method: 'PATCH', body: JSON.stringify(patch) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: directoryKeys.users }),
  })
}

/** Makes a password reset link for a user, emailing it when sendEmail is set. */
export function usePasswordLink(userId: string) {
  return useMutation({
    mutationFn: (sendEmail: boolean) => api<PasswordLink>(`/admin/users/${userId}/password-link`, { method: 'POST', body: JSON.stringify({ sendEmail }) }),
  })
}

export function useCreateGroup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => api<Group>('/groups', { method: 'POST', body: JSON.stringify({ name, description: '' }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: groupsQuery.queryKey }),
  })
}

/** Adds or removes a group member. */
export function useGroupMembership(groupId: string) {
  const qc = useQueryClient()
  const onSuccess = () => qc.invalidateQueries({ queryKey: directoryKeys.members(groupId) })
  return {
    add: useMutation({
      mutationFn: (userId: string) => api(`/groups/${groupId}/members`, { method: 'POST', body: JSON.stringify({ userId }) }),
      onSuccess,
    }),
    remove: useMutation({ mutationFn: (userId: string) => api(`/groups/${groupId}/members/${userId}`, { method: 'DELETE' }), onSuccess }),
  }
}

/** Creates and revokes SCIM tokens. A new token's secret is shown once. */
export function useScimTokens() {
  const qc = useQueryClient()
  const onSuccess = () => qc.invalidateQueries({ queryKey: directoryKeys.scim })
  return {
    create: useMutation({
      mutationFn: (name: string) => api<{ secret: string }>('/admin/scim/tokens', { method: 'POST', body: JSON.stringify({ name }) }),
      onSuccess,
    }),
    revoke: useMutation({ mutationFn: (id: string) => api(`/admin/scim/tokens/${id}`, { method: 'DELETE' }), onSuccess }),
  }
}

/** Runs Graph group sync now; groups are refreshed afterwards. */
export function useRunGraphSync() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api<GraphSync>('/admin/graph-sync', { method: 'POST' }),
    onSuccess: (r) => {
      qc.setQueryData(directoryKeys.graphSync, r)
      void qc.invalidateQueries({ queryKey: groupsQuery.queryKey })
    },
  })
}
