import { describe, expect, it } from 'vitest'
import type { Control } from './api'
import { bySection, coveragePercent, filterControls, inputOfControl, nextRef } from './controls'

const control = (ref: string, extra: Partial<Control> = {}): Control => ({
  id: ref,
  spaceId: 's',
  spaceKey: 'ISMS',
  ref,
  title: `Control ${ref}`,
  description: '',
  owner: null,
  status: 'planned',
  effectiveness: '',
  testFrequencyMonths: null,
  lastTestedAt: null,
  nextTestDue: null,
  testOverdue: false,
  testsScheduled: false,
  evidence: '',
  evidenceFrequencyMonths: null,
  lastEvidenceAt: null,
  nextEvidenceDue: null,
  evidenceOverdue: false,
  requirements: [],
  links: [],
  updatedAt: '',
  ...extra,
})

describe('nextRef', () => {
  it('continues the highest number with its padding', () => {
    expect(nextRef([])).toBe('C-01')
    expect(nextRef([control('C-01'), control('C-09'), control('Policy')])).toBe('C-10')
    expect(nextRef([control('AC-007')])).toBe('AC-008')
  })
})

describe('coveragePercent', () => {
  it('counts covered among applicable', () => {
    expect(coveragePercent({ total: 10, applicable: 8, covered: 2, partial: 1, gap: 5, notApplicable: 2 })).toBe(25)
    expect(coveragePercent({ total: 1, applicable: 0, covered: 0, partial: 0, gap: 0, notApplicable: 1 })).toBe(0)
  })
})

describe('bySection', () => {
  it('keeps first-seen order', () => {
    expect(bySection([{ section: 'b' }, { section: 'a' }, { section: 'b' }]).map(([s, r]) => [s, r.length])).toEqual([
      ['b', 2],
      ['a', 1],
    ])
  })
})

describe('filterControls', () => {
  const list = [
    control('C-01', { status: 'implemented', requirements: [{ id: 'r', frameworkKey: 'iso', frameworkName: 'ISO', ref: 'A.5.15', title: 'Access control' }] }),
    control('C-02', { testOverdue: true }),
  ]
  it('matches text in requirements, status and overdue', () => {
    expect(filterControls(list, 'a.5.15', '', false).map((c) => c.ref)).toEqual(['C-01'])
    expect(filterControls(list, '', 'planned', false).map((c) => c.ref)).toEqual(['C-02'])
    expect(filterControls(list, '', '', true).map((c) => c.ref)).toEqual(['C-02'])
  })
  it('round-trips input', () => {
    expect(inputOfControl(list[0]).requirementIds).toEqual(['r'])
  })
})
