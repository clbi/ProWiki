import { describe, expect, it } from 'vitest'
import { answerReady, disagreement, formatCode, percent, toggleOption } from './polls'

const risk = (cells: number[][]) => ({ cells, averageLikelihood: 0, averageImpact: 0, likelihood: 1, impact: 1 })

describe('polls', () => {
  it('formats the code', () => {
    expect(formatCode('12345678')).toBe('1234 5678')
  })

  it('picks options within the limit', () => {
    expect(toggleOption(['a'], 'b', 1)).toEqual(['b'])
    expect(toggleOption(['a'], 'b', 2)).toEqual(['a', 'b'])
    expect(toggleOption(['a', 'b'], 'c', 2)).toEqual(['a', 'b'])
    expect(toggleOption(['a', 'b'], 'a', 2)).toEqual(['b'])
  })

  it('knows when an answer can be sent', () => {
    expect(answerReady({ type: 'risk' }, { likelihood: 2 })).toBe(false)
    expect(answerReady({ type: 'risk' }, { likelihood: 2, impact: 1 })).toBe(true)
    expect(answerReady({ type: 'text' }, { text: ' ' })).toBe(false)
    expect(answerReady({ type: 'rating' }, { ratings: { a: 1 } })).toBe(true)
  })

  it('points out where people disagree', () => {
    // Rows are likelihood, columns impact.
    expect(disagreement(risk([[1, 0, 1], [0, 0, 0], [0, 0, 0]]))).toEqual(['impact'])
    expect(disagreement(risk([[1, 0, 0], [0, 3, 0], [0, 0, 0]]))).toEqual([])
    expect(disagreement(risk([[1, 0, 0], [0, 0, 0], [0, 0, 1]]))).toEqual(['likelihood', 'impact'])
  })

  it('handles no votes', () => {
    expect(percent(0, 0)).toBe(0)
    expect(percent(1, 3)).toBe(33)
  })
})
