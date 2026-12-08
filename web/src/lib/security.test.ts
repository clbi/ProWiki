import { describe, expect, it } from 'vitest'
import { niceMax, securityQuery, splitLink } from './security'

describe('securityQuery', () => {
  it('sends only the filters that are set', () => {
    expect(securityQuery({ category: '', severity: '', q: '  ', ip: '' })).toBe('limit=50')
    expect(securityQuery({ category: 'attack', severity: 'high', q: ' xss ', ip: '203.0.113.7' }, 42)).toBe(
      'limit=50&category=attack&severity=high&q=xss&ip=203.0.113.7&before=42',
    )
  })
})

describe('niceMax', () => {
  it('rounds up to a round axis maximum', () => {
    expect([0, 3, 7, 12, 23, 180, 999].map(niceMax)).toEqual([4, 4, 10, 20, 25, 200, 1000])
  })
})

describe('splitLink', () => {
  it('separates the search from the path', () => {
    expect(splitLink('/settings/security?ip=2001:db8::7')).toEqual({ to: '/settings/security', search: { ip: '2001:db8::7' } })
    expect(splitLink('/spaces/A/items/A-1')).toEqual({ to: '/spaces/A/items/A-1' })
  })
})
