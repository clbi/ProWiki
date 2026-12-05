import { describe, expect, it } from 'vitest'
import { contractTerm, noticeText, sumByCurrency } from './contracts'

describe('contracts', () => {
  it('describes the term', () => {
    expect(contractTerm({ start_date: '2026-01-01', end_date: '2027-12-31' })).toEqual(['2026-01-01', '2027-12-31'])
    expect(contractTerm({ start_date: '2026-01-01' })).toEqual(['2026-01-01', 'until further notice'])
    expect(contractTerm({})).toBeNull()
  })
  it('describes the notice deadline', () => {
    expect(noticeText(30)).toBe('in 30 days')
    expect(noticeText(0)).toBe('today')
    expect(noticeText(-3)).toBe('passed 3 days ago')
  })
  it('sums values per currency', () => {
    const s = sumByCurrency([{ fields: { value: 100, currency: 'SEK' } }, { fields: { value: 50, currency: 'EUR' } }, { fields: { value: 200, currency: 'SEK' } }, { fields: {} }])
    expect(s.replace(/\s/g, ' ')).toBe('300 SEK, 50 EUR')
  })
})
