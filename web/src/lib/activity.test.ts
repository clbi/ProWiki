import { expect, test } from 'vitest'
import { activityVerb, timeAgo } from './activity'

test('activityVerb names known actions and falls back', () => {
  expect(activityVerb('page.update')).toBe('edited')
  expect(activityVerb('comment.create')).toBe('commented on')
  expect(activityVerb('page.something')).toBe('changed')
})

test('timeAgo reads naturally', () => {
  const now = new Date('2026-12-06T12:00:00Z')
  expect(timeAgo('2026-12-06T11:59:40Z', now)).toBe('just now')
  expect(timeAgo('2026-12-06T11:55:00Z', now)).toBe('5 min ago')
  expect(timeAgo('2026-12-06T09:00:00Z', now)).toBe('3 h ago')
  expect(timeAgo('2026-12-05T10:00:00Z', now)).toBe('yesterday')
  expect(timeAgo('2026-12-02T10:00:00Z', now)).toBe('4 days ago')
  expect(timeAgo('2026-11-01T10:00:00Z', now)).toBe(new Date('2026-11-01T10:00:00Z').toLocaleDateString())
})
