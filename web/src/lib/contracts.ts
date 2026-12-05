import type { ContractRow } from './api.gen'

type Fields = Record<string, unknown>

/** Start and end of the term, or null when neither is known. */
export function contractTerm(f: Fields): [string, string] | null {
  const start = typeof f.start_date === 'string' ? f.start_date : ''
  const end = typeof f.end_date === 'string' ? f.end_date : ''
  if (!start && !end) return null
  return [start || '?', end || 'until further notice']
}

/** How far away the notice deadline is, in words. */
export function noticeText(days: number): string {
  if (days < -1) return `passed ${-days} days ago`
  if (days === -1) return 'passed yesterday'
  if (days === 0) return 'today'
  if (days === 1) return 'tomorrow'
  return `in ${days} days`
}

/** Sum of contract values per currency, such as "1 200 000 SEK, 30 000 EUR". */
export function sumByCurrency(rows: Pick<ContractRow, 'fields'>[]): string {
  const sums = new Map<string, number>()
  for (const r of rows) {
    const v = r.fields.value
    if (typeof v !== 'number') continue
    const c = typeof r.fields.currency === 'string' ? r.fields.currency : ''
    sums.set(c, (sums.get(c) ?? 0) + v)
  }
  return [...sums.entries()]
    .sort((a, b) => b[1] - a[1])
    .map(([c, v]) => `${v.toLocaleString('sv-SE')}${c ? ' ' + c : ''}`)
    .join(', ')
}
