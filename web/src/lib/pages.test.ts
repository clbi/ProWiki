import { expect, test } from 'vitest'
import type { PageComment, PageNode } from './api'
import { buildTree, isSelfOrDescendant, threadsOf } from './pages'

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
