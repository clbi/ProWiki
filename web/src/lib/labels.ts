import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api } from './api'

export type LabelCount = { label: string; count: number }

/** Labels in use on visible pages and items that start with prefix, most used first. */
export const labelsQuery = (prefix: string, space?: string) => {
  const params = new URLSearchParams({ q: normalizeLabel(prefix) })
  if (space) params.set('space', space)
  return queryOptions({
    queryKey: ['labels', normalizeLabel(prefix), space ?? ''],
    queryFn: () => api<{ labels: LabelCount[] }>(`/labels?${params}`),
    staleTime: 30_000,
    placeholderData: keepPreviousData,
  })
}

/** Labels are lowercase single words; spaces and commas become dashes. */
export function normalizeLabel(s: string): string {
  return s
    .trim()
    .toLowerCase()
    .replace(/[\s,]+/g, '-')
    .slice(0, 50)
}

/** Adds labels typed as text ("GDPR, nis2") to a list, without duplicates, sorted. */
export function addLabels(labels: string[], text: string): string[] {
  const added = text.split(/[\s,]+/).map(normalizeLabel).filter(Boolean)
  return [...new Set([...labels, ...added])].sort()
}

/** Suggestions for the input: matches not already chosen, the typed text first if new. */
export function suggestions(all: LabelCount[], chosen: string[], typed: string, max = 8): LabelCount[] {
  const t = normalizeLabel(typed)
  const list = all.filter((l) => !chosen.includes(l.label) && l.label.startsWith(t))
  return list.slice(0, max)
}

/** Item query that finds items with the label. */
export function labelItemQuery(label: string): string {
  return `label = "${label.replace(/["\\]/g, '')}"`
}
