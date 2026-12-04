import { queryOptions, useSuspenseQuery } from '@tanstack/react-query'
import { api, ApiRequestError, type Me } from './api'

/** Query for the signed-in user; resolves to null when signed out. */
export const meQuery = queryOptions({
  queryKey: ['me'],
  queryFn: async () => {
    try {
      return await api<Me>('/me')
    } catch (e) {
      if (e instanceof ApiRequestError && e.status === 401) return null
      throw e
    }
  },
})

/** The signed-in user. Only use below the authenticated layout route. */
export function useMe(): Me {
  const { data } = useSuspenseQuery(meQuery)
  if (!data) throw new Error('useMe used outside an authenticated route')
  return data
}
