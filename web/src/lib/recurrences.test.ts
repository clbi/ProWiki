import { describe, expect, it } from 'vitest'
import type { WheelEvent } from './api'
import { categoriesOf, defaultSchedule, describeRule, eventState, fromRRule, monthGrid, toRRule, yearFraction } from './recurrences'

describe('schedule builder', () => {
  it('round-trips simple rules', () => {
    for (const r of ['FREQ=YEARLY;BYMONTH=3;BYDAY=1MO', 'FREQ=MONTHLY;INTERVAL=3;BYMONTHDAY=15', 'FREQ=MONTHLY;BYMONTHDAY=-1', 'FREQ=WEEKLY;BYDAY=TU,TH']) {
      expect(toRRule(fromRRule(r))).toBe(r)
    }
  })
  it('falls back to custom', () => {
    expect(fromRRule('FREQ=DAILY;INTERVAL=10').repeat).toBe('custom')
    expect(fromRRule('FREQ=YEARLY;BYMONTH=3,9;BYMONTHDAY=1').repeat).toBe('custom')
    expect(toRRule({ ...defaultSchedule, repeat: 'custom', custom: ' freq=daily ' })).toBe('FREQ=DAILY')
  })
  it('describes rules', () => {
    expect(describeRule('FREQ=YEARLY;BYMONTH=3;BYDAY=1MO')).toBe('Every year on the first Monday of March')
    expect(describeRule('FREQ=YEARLY;BYMONTH=11;BYMONTHDAY=15')).toBe('Every year on November 15')
    expect(describeRule('FREQ=MONTHLY;INTERVAL=3;BYDAY=-1FR')).toBe('Every quarter on the last Friday')
    expect(describeRule('FREQ=MONTHLY;BYMONTHDAY=-1')).toBe('Every month on the last day')
    expect(describeRule('FREQ=MONTHLY;INTERVAL=6')).toBe('Every 6 months')
    expect(describeRule('FREQ=DAILY;BYDAY=MO,TU')).toBe('Every day (FREQ=DAILY;BYDAY=MO,TU)')
  })
})

describe('wheel helpers', () => {
  const ev = (date: string, extra: Partial<WheelEvent> = {}): WheelEvent => ({ date, title: 't', category: 'Audit', kind: 'recurrence', spaceKey: 'S', done: false, planned: false, ...extra })
  it('places dates in the year', () => {
    expect(yearFraction('2027-01-01')).toBe(0)
    expect(yearFraction('2027-07-02')).toBeCloseTo(0.5, 2)
  })
  it('orders categories with reviews last', () => {
    expect(categoriesOf([ev('2027-01-01', { category: 'Risk reviews' }), ev('2027-01-01', { category: 'Training' }), ev('2027-01-01', { category: '' })])).toEqual([
      'Other',
      'Training',
      'Risk reviews',
    ])
  })
  it('derives state', () => {
    expect(eventState(ev('2027-01-01', { itemKey: 'S-1' }), '2027-02-01')).toBe('overdue')
    expect(eventState(ev('2027-03-01', { planned: true }), '2027-02-01')).toBe('planned')
    expect(eventState(ev('2027-01-01', { done: true, itemKey: 'S-1' }), '2027-02-01')).toBe('done')
  })
  it('builds month grids from Monday', () => {
    const g = monthGrid(2027, 3)
    expect(g[0]).toEqual([1, 2, 3, 4, 5, 6, 7])
    expect(monthGrid(2026, 12)[0].slice(0, 2)).toEqual([null, 1])
  })
})
