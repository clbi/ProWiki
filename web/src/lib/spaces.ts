import { queryOptions, useQuery } from '@tanstack/react-query'
import { api, type Space, type SpaceTypeInfo } from './api'

/** The space types from the server's registry, in the order to offer them. */
export const spaceTypesQuery = queryOptions({
  queryKey: ['space-types'],
  queryFn: () => api<{ types: SpaceTypeInfo[] }>('/space-types').then((r) => r.types),
  staleTime: Infinity,
})

/** Looks up a space type; undefined while the types load. */
export function useSpaceType(type: Space['type'] | undefined): SpaceTypeInfo | undefined {
  const types = useQuery(spaceTypesQuery)
  return types.data?.find((t) => t.key === type)
}

export const spacesQuery = queryOptions({
  queryKey: ['spaces'],
  queryFn: () => api<{ spaces: Space[]; canCreate: boolean }>('/spaces'),
})

export const archivedSpacesQuery = queryOptions({
  queryKey: ['archived-spaces'],
  queryFn: () => api<{ spaces: Space[] }>('/archived-spaces').then((r) => r.spaces),
})

export const spaceQuery = (key: string) =>
  queryOptions({ queryKey: ['spaces', key], queryFn: () => api<Space>(`/spaces/${key}`) })

/** Suggests a space key from a name: initials of words, or the first letters. */
export function suggestKey(name: string): string {
  const words = name
    .normalize('NFD')
    .replace(/[^A-Za-z0-9 ]/g, '')
    .split(/\s+/)
    .filter(Boolean)
  if (words.length === 0) return ''
  const key = words.length > 1 ? words.map((w) => w[0]).join('') : words[0].slice(0, 4)
  return key.toUpperCase().replace(/^[0-9]+/, '').slice(0, 10)
}
