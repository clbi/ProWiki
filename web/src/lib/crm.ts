import type { CrmActivity, CrmActivityKind, CrmDeal, CrmStage, SpaceRole } from './api.gen'

/** What a person may do in a CRM space: viewer reads, editor also adds
 * and changes records, manager (a space admin) also deletes records and
 * shapes the pipeline. */
export type CrmRole = 'viewer' | 'editor' | 'manager'

/** The CRM role for a space role; '' without access. */
export function crmRoleOf(role: SpaceRole | 'none' | undefined): CrmRole | '' {
  if (role === 'admin') return 'manager'
  if (role === 'editor' || role === 'viewer') return role
  return ''
}

/** Whether a CRM role allows at least min. An empty role is no access. */
export function crmAllows(role: CrmRole | '' | undefined, min: CrmRole): boolean {
  const rank = { viewer: 1, editor: 2, manager: 3 } as const
  return !!role && rank[role] >= rank[min]
}

/** A money amount such as "120 000 SEK". */
export function money(value: number, currency: string): string {
  return `${Math.round(value).toLocaleString('sv-SE')} ${currency}`
}

/** Sum per currency, largest first, such as "1 200 000 SEK · 30 000 EUR".
 * Weighted sums multiply each deal by its stage's win probability. */
export function totals(deals: Pick<CrmDeal, 'value' | 'currency' | 'probability'>[], weighted = false): string {
  const sums = new Map<string, number>()
  for (const d of deals) sums.set(d.currency, (sums.get(d.currency) ?? 0) + (weighted ? (d.value * d.probability) / 100 : d.value))
  if (sums.size === 0) return money(0, 'SEK')
  return [...sums.entries()]
    .sort((a, b) => b[1] - a[1])
    .map(([c, v]) => money(v, c))
    .join(' · ')
}

/** Open deals per stage, in pipeline order and by position within a stage. */
export function columns(stages: CrmStage[], deals: CrmDeal[]): { stage: CrmStage; deals: CrmDeal[] }[] {
  return stages.map((stage) => ({
    stage,
    deals: deals.filter((d) => d.status === 'open' && d.stage.id === stage.id).sort((a, b) => a.position - b.position),
  }))
}

/** The position for a card dropped at index among others (the column
 * without the dragged card): between its neighbours. */
export function positionAt(others: Pick<CrmDeal, 'position'>[], index: number): number {
  const prev = others[index - 1]?.position
  const next = others[index]?.position
  if (prev === undefined && next === undefined) return 1
  if (prev === undefined) return next! - 1
  if (next === undefined) return prev + 1
  return (prev + next) / 2
}

/** Due state of an activity relative to now: overdue, today or later. */
export function dueState(a: Pick<CrmActivity, 'dueAt' | 'done'>, now = new Date()): 'overdue' | 'today' | 'later' | 'none' {
  if (!a.dueAt || a.done) return 'none'
  const due = new Date(a.dueAt)
  const sameDay = due.toDateString() === now.toDateString()
  if (due < now && !sameDay) return 'overdue'
  if (sameDay) return 'today'
  return 'later'
}

/** Days since a date, for "idle for" hints on deals. */
export function daysSince(iso: string, now = new Date()): number {
  return Math.floor((now.getTime() - new Date(iso).getTime()) / 86_400_000)
}

export const activityKinds: { kind: CrmActivityKind; label: string }[] = [
  { kind: 'call', label: 'Call' },
  { kind: 'meeting', label: 'Meeting' },
  { kind: 'email', label: 'Email' },
  { kind: 'task', label: 'Task' },
  { kind: 'note', label: 'Note' },
]
