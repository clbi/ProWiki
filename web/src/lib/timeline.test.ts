import { describe, expect, it } from 'vitest'
import type { Item } from './api'
import { addDays, daysBetween, dependencyPath, dragSpan, groupItems, rangeOf, spanOf, spanPatch, ticks, withOpenOnly } from './timeline'

const item = (n: number, extra: Partial<Item> = {}): Item =>
  ({
    id: `i${n}`,
    key: `P-${n}`,
    number: n,
    spaceKey: 'P',
    typeId: 't',
    typeName: 'Story',
    title: `Item ${n}`,
    parentId: null,
    parentKey: null,
    parentTitle: null,
    assignee: null,
    startDate: null,
    dueDate: null,
    version: 1,
    ...extra,
  }) as Item

describe('dates', () => {
  it('adds and counts days across months and years', () => {
    expect(addDays('2027-01-30', 3)).toBe('2027-02-02')
    expect(addDays('2027-01-01', -1)).toBe('2026-12-31')
    expect(daysBetween('2027-02-27', '2027-03-01')).toBe(2)
  })
  it('spans items with one or both dates', () => {
    expect(spanOf({ startDate: null, dueDate: null })).toBeNull()
    expect(spanOf({ startDate: null, dueDate: '2027-03-01' })).toEqual({ start: '2027-03-01', end: '2027-03-01' })
    expect(spanOf({ startDate: '2027-03-05', dueDate: '2027-03-01' })).toEqual({ start: '2027-03-01', end: '2027-03-05' })
  })
  it('covers whole months around items and today', () => {
    expect(rangeOf([{ start: '2027-01-10', end: '2027-06-15' }], '2027-02-01')).toEqual({ start: '2026-12-01', end: '2027-07-31' })
  })
})

describe('ticks', () => {
  const range = { start: '2027-01-01', end: '2027-03-31' }
  it('lays out months and Monday weeks', () => {
    const t = ticks(range, 'weeks')
    expect(t.top.map((m) => m.days)).toEqual([31, 28, 31])
    expect(t.bottom[0]).toEqual({ label: '1', start: '2027-01-01', days: 3 })
    expect(t.bottom[1].start).toBe('2027-01-04')
    expect(t.bottom.reduce((n, w) => n + w.days, 0)).toBe(90)
  })
  it('puts quarters over months', () => {
    const t = ticks({ start: '2027-01-01', end: '2027-04-30' }, 'quarters')
    expect(t.top.map((q) => [q.label, q.days])).toEqual([
      ['Q1 2027', 90],
      ['Q2 2027', 30],
    ])
    expect(t.bottom.map((m) => m.label)).toEqual(['Jan', 'Feb', 'Mar', 'Apr'])
  })
})

describe('groupItems', () => {
  const epic = item(1, { title: 'Checkout', startDate: '2027-02-01' })
  const a = item(2, { parentId: 'i1', parentKey: 'P-1', parentTitle: 'Checkout', startDate: '2027-02-01' })
  const b = item(3, { parentId: 'i9', parentKey: 'P-9', parentTitle: 'Hidden epic', startDate: '2027-01-01' })
  const c = item(4)
  it('puts parents on header rows and items without a parent last', () => {
    const g = groupItems([a, epic, b, c], 'parent')
    expect(g.map((x) => [x.label, x.header?.key ?? null, x.items.map((i) => i.key)])).toEqual([
      ['P-9 Hidden epic', null, ['P-3']],
      ['P-1 Checkout', 'P-1', ['P-2']],
      ['No parent', null, ['P-4']],
    ])
  })
  it('groups by assignee', () => {
    const g = groupItems([a, item(5, { assignee: { id: 'u', displayName: 'Ann', email: '' } })], 'assignee')
    expect(g.map((x) => x.label).sort()).toEqual(['Ann', 'Unassigned'])
  })
})

describe('dragging', () => {
  const s = { start: '2027-03-01', end: '2027-03-10' }
  it('moves and resizes without crossing ends', () => {
    expect(dragSpan(s, 'move', 3)).toEqual({ start: '2027-03-04', end: '2027-03-13' })
    expect(dragSpan(s, 'start', 20)).toEqual({ start: '2027-03-10', end: '2027-03-10' })
    expect(dragSpan(s, 'end', -2)).toEqual({ start: '2027-03-01', end: '2027-03-08' })
  })
  it('patches only the dates an item uses', () => {
    expect(spanPatch({ startDate: null, dueDate: '2027-03-01', version: 4 }, { start: '2027-03-03', end: '2027-03-03' }, false)).toEqual({ dueDate: '2027-03-03', baseVersion: 4 })
    expect(spanPatch({ startDate: '2027-03-01', dueDate: '2027-03-02', version: 1 }, s, true)).toEqual({ dueDate: '2027-03-10', baseVersion: 1 })
    expect(spanPatch({ startDate: '2027-03-01', dueDate: '2027-03-02', version: 1 }, s, false)).toEqual({ startDate: '2027-03-01', dueDate: '2027-03-10', baseVersion: 1 })
  })
})

describe('withOpenOnly', () => {
  it('keeps ORDER BY at the end', () => {
    expect(withOpenOnly('', true)).toBe('category != done')
    expect(withOpenOnly('type = story or type = bug ORDER BY due', true)).toBe('category != done AND (type = story or type = bug) ORDER BY due')
    expect(withOpenOnly('type = story', false)).toBe('type = story')
  })
})

describe('dependencyPath', () => {
  it('routes around when the target starts before the source ends', () => {
    expect(dependencyPath(0, 10, 100, 50)).toBe('M0 10 H8 V50 H100')
    expect(dependencyPath(100, 10, 50, 50)).toBe('M100 10 H108 V26 H42 V50 H50')
  })
})
