import { queryOptions } from '@tanstack/react-query'
import { api, type Space } from './api'

export const spaceTypeLabel: Record<Space['type'], string> = {
  product: 'Product',
  'management-system': 'Management system',
  team: 'Team',
  general: 'General',
  support: 'Support',
  contracts: 'Contracts',
  vendors: 'Vendor management',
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
