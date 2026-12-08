import { QueryClient, type QueryKey } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import type { FieldDef, Item, ItemView, Workflow } from './api'
import { boardColumns, currentOrder, groupByColumn, itemsChanged, missingRequired, withOrder } from './items'

const wf = (id: string, statuses: [string, Workflow['statuses'][number]['category'], number?][]): Workflow => ({
  id,
  spaceId: 's',
  name: id,
  transitions: [],
  statuses: statuses.map(([name, category, wipLimit], position) => ({ id: `${id}:${name}`, name, category, position, wipLimit: wipLimit ?? null })),
})

describe('boardColumns', () => {
  it('merges statuses by name and orders by category then position', () => {
    const cols = boardColumns([
      wf('a', [['Backlog', 'todo'], ['In progress', 'in_progress', 3], ['Done', 'done']]),
      wf('b', [['Open', 'todo'], ['Review', 'in_progress'], ['in progress', 'in_progress', 2], ['Done', 'done']]),
    ])
    expect(cols.map((c) => c.name)).toEqual(['Backlog', 'Open', 'In progress', 'Review', 'Done'])
    const ip = cols.find((c) => c.name === 'In progress')!
    expect(ip.statusByWorkflow).toEqual({ a: 'a:In progress', b: 'b:in progress' })
    expect(ip.wipLimit).toBe(5)
  })
})

describe('groupByColumn', () => {
  it('puts items in their column sorted by rank', () => {
    const cols = boardColumns([wf('a', [['To do', 'todo'], ['Done', 'done']])])
    const items = [
      { id: '1', statusId: 'a:To do', rank: 20 },
      { id: '2', statusId: 'a:To do', rank: 10 },
      { id: '3', statusId: 'a:Done', rank: 5 },
      { id: '4', statusId: 'other', rank: 1 },
    ] as Item[]
    expect(groupByColumn(cols, items).map((l) => l.map((i) => i.id))).toEqual([['2', '1'], ['3']])
  })
})

describe('order helpers', () => {
  it('replaces ORDER BY and reads it back', () => {
    expect(withOrder('type = story', 'priority', true)).toBe('type = story ORDER BY priority DESC')
    expect(withOrder('type = story order by due', 'key', false)).toBe('type = story ORDER BY key')
    expect(withOrder('', 'updated', true)).toBe('ORDER BY updated DESC')
    expect(currentOrder('x = 1 ORDER BY due desc')).toEqual({ field: 'due', desc: true })
    expect(currentOrder('x = 1')).toBeNull()
  })
})

describe('missingRequired', () => {
  const field = (key: string, required: boolean): FieldDef => ({
    id: key,
    key,
    name: key.toUpperCase(),
    type: 'text',
    options: [],
    required,
    group: '',
    createsType: '',
    createsTitle: '',
    restrictedGroups: [],
    onReport: false,
  })
  it('lists required fields without a value', () => {
    const fields = [field('role', true), field('purpose', true), field('notes', false), field('ok', true)]
    expect(missingRequired(fields, { purpose: null, ok: false }).map((f) => f.key)).toEqual(['role', 'purpose'])
  })
})

describe('itemsChanged', () => {
  it('stores the changed item and marks every item view stale, nothing else', async () => {
    const qc = new QueryClient()
    const keys: QueryKey[] = [
      ['spaces', 'PAY', 'items', 'q', 500],
      ['spaces', 'OPS', 'items', '', 500],
      ['items', 'PAY-2'],
      ['items', 'stats', 'PAY'],
      ['timeline', 'PAY', ''],
      ['risks', '', false],
      ['ideas', ''],
      ['wheel', 2026, ''],
      ['activity', '', 20],
      ['search', 'x'],
      ['compliance'],
      ['spaces', 'PAY'],
      ['spaces', 'PAY', 'item-types'],
      ['groups'],
    ]
    for (const k of keys) qc.setQueryData(k, {})
    const view = { item: { key: 'PAY-1' } } as ItemView
    qc.setQueryData(['items', 'PAY-1'], {})
    await itemsChanged(qc, view)
    const stale = (k: QueryKey) => qc.getQueryState(k)?.isInvalidated
    expect(qc.getQueryData(['items', 'PAY-1'])).toEqual(view)
    expect(stale(['items', 'PAY-1'])).toBe(false)
    for (const k of keys.slice(0, 11)) expect(stale(k), JSON.stringify(k)).toBe(true)
    for (const k of keys.slice(11)) expect(stale(k), JSON.stringify(k)).toBe(false)
  })
})
