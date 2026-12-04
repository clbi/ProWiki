import { describe, expect, it } from 'vitest'
import type { Risk, RiskMatrix } from './api'
import { inputOf, levelFor, matrixProblem, requestsAcceptance, resizeMatrix, scoreOf } from './risks'

const matrix: RiskMatrix = {
  likelihood: ['Rare', 'Unlikely', 'Possible', 'Likely', 'Almost certain'],
  impact: ['Negligible', 'Minor', 'Moderate', 'Major', 'Severe'],
  levels: [
    { name: 'Low', color: '#16a34a', min: 1 },
    { name: 'Medium', color: '#eab308', min: 5 },
    { name: 'High', color: '#f97316', min: 10 },
    { name: 'Critical', color: '#dc2626', min: 17 },
  ],
  appetite: 9,
  approver: 'space_admin',
}

const risk: Risk = {
  itemId: 'x',
  category: '',
  owner: { id: 'u1', displayName: 'Ann', email: 'ann@example.com' },
  threat: '',
  vulnerability: '',
  assets: '',
  likelihood: 3,
  impact: 4,
  inherentScore: 12,
  inherentLevel: null,
  treatment: 'mitigate',
  treatmentPlan: '',
  residualLikelihood: 2,
  residualImpact: 3,
  residualScore: 6,
  residualLevel: null,
  aboveAppetite: false,
  reviewDate: null,
  reviewDue: false,
  acceptance: { status: '', requestedBy: null, decidedBy: null, decidedAt: null, note: '' },
  updatedAt: null,
}

describe('levelFor', () => {
  it('picks the highest level reached', () => {
    expect(levelFor(matrix, 1)?.name).toBe('Low')
    expect(levelFor(matrix, 9)?.name).toBe('Medium')
    expect(levelFor(matrix, 10)?.name).toBe('High')
    expect(levelFor(matrix, 25)?.name).toBe('Critical')
    expect(levelFor(matrix, null)).toBeNull()
  })
})

describe('scoreOf', () => {
  it('needs both values', () => {
    expect(scoreOf(3, 4)).toBe(12)
    expect(scoreOf(3, null)).toBeNull()
  })
})

describe('requestsAcceptance', () => {
  it('asks when switching to accept or changing scores while accepted', () => {
    const base = inputOf(risk)
    expect(base.ownerId).toBe('u1')
    expect(requestsAcceptance(risk, { ...base, treatment: 'accept' })).toBe(true)
    const accepted = { ...risk, treatment: 'accept' as const }
    expect(requestsAcceptance(accepted, { ...base, treatment: 'accept', treatmentPlan: 'x' })).toBe(false)
    expect(requestsAcceptance(accepted, { ...base, treatment: 'accept', residualImpact: 2 })).toBe(true)
    expect(requestsAcceptance(risk, base)).toBe(false)
  })
})

describe('matrixProblem', () => {
  it('accepts the default and follows the server rules', () => {
    expect(matrixProblem(matrix)).toBeNull()
    expect(matrixProblem({ ...matrix, impact: matrix.impact.slice(1) })).toMatch(/square/)
    expect(matrixProblem({ ...matrix, levels: [{ ...matrix.levels[0], min: 2 }, matrix.levels[1]] })).toMatch(/start at 1/)
    expect(matrixProblem({ ...matrix, levels: [matrix.levels[0], matrix.levels[2], matrix.levels[1]] })).toMatch(/increasing/)
    expect(matrixProblem({ ...matrix, appetite: 26 })).toMatch(/1 to 25/)
    expect(matrixProblem({ ...matrix, levels: [matrix.levels[0], { ...matrix.levels[1], color: 'red' }] })).toMatch(/colour/)
  })
})

describe('resizeMatrix', () => {
  it('keeps labels, fills new steps and scales levels', () => {
    const m = resizeMatrix(matrix, 3)
    expect(m.likelihood).toEqual(['Rare', 'Unlikely', 'Possible'])
    expect(m.levels.map((l) => l.min)).toEqual([1, 2, 4, 6])
    expect(m.appetite).toBe(3)
    expect(matrixProblem(m)).toBeNull()
    expect(resizeMatrix(m, 4).impact).toEqual(['Negligible', 'Minor', 'Moderate', '4'])
  })
})
