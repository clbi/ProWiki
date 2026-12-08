import { queryOptions } from '@tanstack/react-query'
import { api, type User } from './api'

/** Active users matching q, for people pickers. */
export const userSearchQuery = (q: string) =>
  queryOptions({
    queryKey: ['users', q],
    queryFn: () => api<{ users: User[] }>(`/users?q=${encodeURIComponent(q)}`),
  })
