import { expect, test } from 'vitest'
import { passwordProblem, safeRedirect } from './passwords'

test('passwordProblem checks length, email and confirmation', () => {
  expect(passwordProblem('short', 'short')).toMatch(/at least 12/)
  expect(passwordProblem('ada@example.com', 'ada@example.com', 'Ada@example.com')).toMatch(/email/)
  expect(passwordProblem('a long password', 'a long passw0rd')).toMatch(/do not match/)
  expect(passwordProblem('a long password', 'a long password')).toBe('')
})

test('safeRedirect keeps only local paths', () => {
  expect(safeRedirect('/spaces/PAY?x=1')).toBe('/spaces/PAY?x=1')
  expect(safeRedirect('//evil.example')).toBe('/')
  expect(safeRedirect('https://evil.example')).toBe('/')
  expect(safeRedirect('/\\evil.example')).toBe('/')
  expect(safeRedirect(undefined)).toBe('/')
})
