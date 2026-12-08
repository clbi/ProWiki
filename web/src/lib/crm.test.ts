import { describe, expect, it } from 'vitest'
import type { CrmDeal, CrmStage } from './api.gen'
import { columns, crmAllows, crmRoleOf, dueState, positionAt, totals } from './crm'

const stage = (id: string, position: number): CrmStage => ({ id, name: id, position, probability: 50, openDeals: 0, openValue: 0 })
const deal = (id: string, stageId: string, position: number, extra: Partial<CrmDeal> = {}) =>
  ({ id, title: id, value: 100, currency: 'SEK', probability: 50, status: 'open', stage: { id: stageId, name: stageId }, position, ...extra }) as CrmDeal

describe('crm', () => {
  it('ranks roles', () => {
    expect(crmAllows('', 'viewer')).toBe(false)
    expect(crmAllows('viewer', 'editor')).toBe(false)
    expect(crmAllows('manager', 'editor')).toBe(true)
  })

  it('maps space roles to CRM roles', () => {
    expect(crmRoleOf('admin')).toBe('manager')
    expect(crmRoleOf('editor')).toBe('editor')
    expect(crmRoleOf('viewer')).toBe('viewer')
    expect(crmRoleOf('none')).toBe('')
    expect(crmRoleOf(undefined)).toBe('')
  })

  it('sums per currency and weights by probability', () => {
    const ds = [deal('a', 's', 1, { value: 1000 }), deal('b', 's', 2, { value: 200, currency: 'EUR', probability: 10 })]
    expect(totals(ds).replace(/\s/g, ' ')).toBe('1 000 SEK · 200 EUR')
    expect(totals(ds, true).replace(/\s/g, ' ')).toBe('500 SEK · 20 EUR')
    expect(totals([]).replace(/\s/g, ' ')).toBe('0 SEK')
  })

  it('groups open deals by stage in order', () => {
    const cols = columns([stage('one', 0), stage('two', 1)], [deal('b', 'one', 2), deal('a', 'one', 1), deal('c', 'two', 1, { status: 'won' })])
    expect(cols.map((c) => c.deals.map((d) => d.id))).toEqual([['a', 'b'], []])
  })

  it('places dropped cards between neighbours', () => {
    const others = [{ position: 1 }, { position: 2 }]
    expect(positionAt([], 0)).toBe(1)
    expect(positionAt(others, 0)).toBe(0)
    expect(positionAt(others, 1)).toBe(1.5)
    expect(positionAt(others, 2)).toBe(3)
  })

  it('tells overdue from today', () => {
    const now = new Date('2026-12-07T12:00:00')
    expect(dueState({ dueAt: '2026-12-05T09:00:00', done: false }, now)).toBe('overdue')
    expect(dueState({ dueAt: new Date('2026-12-07T08:00:00').toISOString(), done: false }, now)).toBe('today')
    expect(dueState({ dueAt: '2026-12-09T09:00:00', done: false }, now)).toBe('later')
    expect(dueState({ dueAt: '2026-12-05T09:00:00', done: true }, now)).toBe('none')
  })
})
