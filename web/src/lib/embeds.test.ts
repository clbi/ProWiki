import { describe, expect, it } from 'vitest'
import { defaultListColumns, embedSummary, normalizeKey, parseColumns } from './embeds'

describe('embeds', () => {
  it('normalizes item keys and item URLs', () => {
    expect(normalizeKey(' prod-12 ')).toBe('PROD-12')
    expect(normalizeKey('https://wiki.example.com/spaces/PROD/items/PROD-7')).toBe('PROD-7')
    expect(normalizeKey('nothing')).toBe('NOTHING')
  })
  it('summarizes settings', () => {
    expect(embedSummary('itemList', { space: 'PROD', query: 'type = bug' })).toBe('PROD · type = bug')
    expect(embedSummary('itemList', { query: 'assignee = me()' })).toBe('All spaces · assignee = me()')
    expect(embedSummary('boardEmbed', { space: 'OPS' })).toBe('Board OPS')
  })
  it('parses list columns', () => {
    expect(parseColumns('')).toEqual(defaultListColumns)
    expect(parseColumns('due, key,bogus')).toEqual(['key', 'title', 'due'])
    expect(parseColumns('bogus')).toEqual(defaultListColumns)
  })
})
