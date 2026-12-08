import { queryOptions } from '@tanstack/react-query'
import { api, type Group } from './api'

/** All groups, for pickers and the groups admin page. */
export const groupsQuery = queryOptions({
  queryKey: ['groups'],
  queryFn: () => api<{ groups: Group[] }>('/groups'),
})
