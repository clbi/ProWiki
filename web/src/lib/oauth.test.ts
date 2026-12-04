import { expect, test } from 'vitest'
import { authorizeParams } from './oauth'

test('authorizeParams keeps values as strings and fills missing ones', () => {
  const p = authorizeParams('?client_id=https%3A%2F%2Fapp.example%2Fc.json&state=123&scope=mcp%3Aread+mcp%3Awrite&extra=x')
  expect(p.client_id).toBe('https://app.example/c.json')
  expect(p.state).toBe('123')
  expect(p.scope).toBe('mcp:read mcp:write')
  expect(p.redirect_uri).toBe('')
  expect(Object.keys(p)).not.toContain('extra')
})
