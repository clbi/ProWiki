import { describe, expect, it } from 'vitest'
import type { ItemStatRow } from './api'
import { drillQuery, groupClause, groupLabel, lastPeriods, periodLabel, periodStart, pivot, series, slices } from './charts'

const row = (key: string, value: number, splitKey?: string): ItemStatRow => ({
  key,
  label: key || 'None',
  count: value,
  value,
  ...(splitKey !== undefined ? { splitKey, splitLabel: splitKey || 'None' } : {}),
})

describe('charts', () => {
  it('keeps the order and folds the smallest groups into Other', () => {
    const s = slices([row('a', 1), row('b', 9), row('c', 2), row('d', 5)], 'status', 3)
    expect(s.map((x) => `${x.label}=${x.value}`)).toEqual(['b=9', 'd=5', 'Other=3'])
    expect(s[0].color).not.toBe(s[1].color)
    expect(slices([row('a', 1), row('b', 2)], 'status', 3).map((x) => x.label)).toEqual(['a', 'b'])
  })

  it('labels categories, priorities and periods', () => {
    expect(groupLabel('category', 'in_progress', 'in_progress')).toBe('In progress')
    expect(groupLabel('priority', 'high', 'high')).toBe('High')
    expect(groupLabel('created:month', '2026-03-01', '2026-03-01')).toBe('Mar 2026')
    expect(groupLabel('assignee', '', 'Unassigned')).toBe('Unassigned')
  })

  it('pivots split rows', () => {
    const p = pivot([row('Bug', 2, 'high'), row('Bug', 1, 'low'), row('Story', 3, 'high')], 'type', 'priority')
    expect(p.rows.map((r) => r.label)).toEqual(['Bug', 'Story'])
    expect(p.cols.map((c) => c.label)).toEqual(['High', 'Low'])
    expect(pivot([row('Bug', 1, 'low'), row('Bug', 5, 'medium'), row('Story', 1, 'highest')], 'type', 'priority').cols.map((c) => c.key)).toEqual([
      'highest',
      'medium',
      'low',
    ])
    expect(p.cells.Bug).toEqual({ high: 2, low: 1 })
    expect(p.rowTotals.Story).toBe(3)
    const folded = pivot([row('x', 5, 'a'), row('x', 1, 'b'), row('x', 1, 'c')], 'type', 'label', 2)
    expect(folded.cols.map((c) => c.label)).toEqual(['a', 'Other'])
    expect(folded.cells.x).toEqual({ a: 5, '\u0000other': 2 })
  })

  it('computes periods like Postgres date_trunc', () => {
    const now = new Date('2026-12-05T10:00:00Z') // a Saturday
    expect(periodStart(now, 'week')).toBe('2026-11-30')
    expect(periodStart(now, 'quarter')).toBe('2026-10-01')
    expect(lastPeriods(now, 'month', 3)).toEqual(['2026-10-01', '2026-11-01', '2026-12-01'])
    expect(lastPeriods(now, 'week', 2)).toEqual(['2026-11-23', '2026-11-30'])
    expect(lastPeriods(new Date('2026-02-10T00:00:00Z'), 'quarter', 2)).toEqual(['2025-10-01', '2026-01-01'])
    expect(periodLabel('2026-11-30', 'week')).toBe('30 Nov')
    expect(periodLabel('2026-10-01', 'quarter')).toBe('Q4 2026')
    expect(series([row('2026-11-01', 4)], ['2026-10-01', '2026-11-01'])).toEqual([0, 4])
  })

  it('builds drill-down queries', () => {
    expect(groupClause('status', 'In "review"')).toBe('status = "In \\"review\\""')
    expect(groupClause('label', '')).toBe('label IS EMPTY')
    expect(groupClause('assignee', 'abc')).toBeNull()
    expect(drillQuery('type = bug ORDER BY priority DESC', 'status = "Open"')).toBe('(type = bug) AND status = "Open" ORDER BY priority DESC')
    expect(drillQuery('', 'priority = "high"')).toBe('priority = "high"')
  })
})
