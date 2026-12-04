import { expect, test } from 'vitest'
import { suggestKey } from './spaces'

test('suggestKey', () => {
  expect(suggestKey('Payments')).toBe('PAYM')
  expect(suggestKey('Information Security Management')).toBe('ISM')
  expect(suggestKey('Ärenden & Åtgärder')).toBe('AA')
  expect(suggestKey('2024 plan')).toBe('P')
  expect(suggestKey('')).toBe('')
})
