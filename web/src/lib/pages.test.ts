import { expect, test } from 'vitest'
import type { PageComment, PageNode, PageTemplate } from './api'
import { buildTree, docText, groupTemplates, isSelfOrDescendant, reviewState, threadsOf } from './pages'

const n = (id: string, parentId: string | null, position: number): PageNode => ({
  id,
  parentId,
  position,
  title: id,
  canEdit: true,
  restricted: false,
})

const nodes = [n('b', null, 1), n('a', null, 0), n('a2', 'a', 1), n('a1', 'a', 0), n('orphan', 'hidden', 0)]

test('buildTree nests and orders pages, dropping children of hidden parents', () => {
  const tree = buildTree(nodes)
  expect(tree.map((t) => t.id)).toEqual(['a', 'b'])
  expect(tree[0].children.map((t) => t.id)).toEqual(['a1', 'a2'])
})

test('isSelfOrDescendant', () => {
  expect(isSelfOrDescendant(nodes, 'a', 'a1')).toBe(true)
  expect(isSelfOrDescendant(nodes, 'a', 'a')).toBe(true)
  expect(isSelfOrDescendant(nodes, 'a1', 'a')).toBe(false)
  expect(isSelfOrDescendant(nodes, 'a', 'b')).toBe(false)
})

test('threadsOf groups replies under their root in order', () => {
  const c = (id: string, parentId: string | null): PageComment => ({
    id,
    parentId,
    author: null,
    body: { type: 'doc' },
    quote: '',
    resolvedAt: null,
    resolvedBy: null,
    createdAt: '',
    updatedAt: '',
  })
  const t = threadsOf([c('a', null), c('b', null), c('a1', 'a'), c('b1', 'b'), c('a2', 'a')])
  expect(t.map((x) => [x.root.id, x.replies.map((r) => r.id)])).toEqual([
    ['a', ['a1', 'a2']],
    ['b', ['b1']],
  ])
})

test('reviewState describes the review date relative to today', () => {
  expect(reviewState(null, '2026-12-04')).toEqual({ label: 'No review date', tone: 'none' })
  expect(reviewState('2026-12-01', '2026-12-04')).toEqual({ label: 'Review overdue by 3 days', tone: 'overdue' })
  expect(reviewState('2026-12-04', '2026-12-04').tone).toBe('overdue')
  expect(reviewState('2026-12-05', '2026-12-04')).toEqual({ label: 'Review in 1 day', tone: 'soon' })
  expect(reviewState('2027-06-01', '2026-12-04')).toEqual({ label: 'Review 2027-06-01', tone: 'ok' })
})

test('groupTemplates orders space, organization and built-in templates and drops empty groups', () => {
  const t = (id: string, scope: PageTemplate['scope']) => ({ id, scope }) as PageTemplate
  const g = groupTemplates([t('b1', 'builtin'), t('s1', 'space'), t('b2', 'builtin')])
  expect(g.map((x) => [x.label, x.templates.map((y) => y.id)])).toEqual([
    ['This space', ['s1']],
    ['Built-in', ['b1', 'b2']],
  ])
})

test('docText keeps blocks on their own lines for diffs', () => {
  const doc = {
    type: 'doc',
    content: [
      { type: 'heading', content: [{ type: 'text', text: 'Purpose' }] },
      { type: 'paragraph', content: [{ type: 'text', text: 'Protect ' }, { type: 'text', text: 'data.' }] },
      { type: 'bulletList', content: [{ type: 'listItem', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'MFA' }] }] }] },
    ],
  }
  expect(docText(doc)).toBe('Purpose\nProtect data.\nMFA')
})
