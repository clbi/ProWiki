import { describe, expect, it } from 'vitest'
import { interval } from './durations'

describe('interval', () => {
  it('reads Go durations', () => {
    expect(interval('1h0m0s')).toBe('every 1 h')
    expect(interval('2m0s')).toBe('every 2 min')
    expect(interval('30s')).toBe('every 30 s')
    expect(interval('weird')).toBe('weird')
  })
})
