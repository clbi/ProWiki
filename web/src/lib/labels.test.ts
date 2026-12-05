import { describe, expect, it } from 'vitest'
import { addLabels, labelItemQuery, normalizeLabel, suggestions } from './labels'

describe('labels', () => {
  it('normalizes typed labels', () => {
    expect(normalizeLabel('  GDPR ')).toBe('gdpr')
    expect(normalizeLabel('data breach')).toBe('data-breach')
    expect(normalizeLabel('x'.repeat(60))).toHaveLength(50)
  })
  it('adds labels without duplicates, sorted', () => {
    expect(addLabels(['nis2'], 'GDPR, nis2  iso27001')).toEqual(['gdpr', 'iso27001', 'nis2'])
    expect(addLabels(['a'], '  ')).toEqual(['a'])
  })
  it('suggests matching labels not already chosen', () => {
    const all = [
      { label: 'gdpr', count: 5 },
      { label: 'gdpr-art30', count: 2 },
      { label: 'nis2', count: 1 },
    ]
    expect(suggestions(all, ['gdpr'], 'GD').map((l) => l.label)).toEqual(['gdpr-art30'])
    expect(suggestions(all, [], '', 2).map((l) => l.label)).toEqual(['gdpr', 'gdpr-art30'])
  })
  it('builds an item query', () => {
    expect(labelItemQuery('gdpr')).toBe('label = "gdpr"')
  })
})
