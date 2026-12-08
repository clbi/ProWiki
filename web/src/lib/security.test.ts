import { describe, expect, it } from 'vitest'
import { securityQuery } from './security'

describe('securityQuery', () => {
  it('sends only the filters that are set', () => {
    expect(securityQuery({ category: '', severity: '', q: '  ', ip: '' })).toBe('limit=50')
    expect(securityQuery({ category: 'attack', severity: 'high', q: ' xss ', ip: '203.0.113.7' }, 42)).toBe(
      'limit=50&category=attack&severity=high&q=xss&ip=203.0.113.7&before=42',
    )
  })
})
