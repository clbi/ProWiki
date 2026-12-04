import { expect, test } from 'vitest'
import { boardConfig, editLabels } from './views'

test('boardConfig reads stored settings with defaults', () => {
  expect(boardConfig({})).toEqual({ typeFilter: '', lanes: 'none', mine: false, recentDone: true })
  expect(boardConfig({ typeFilter: 'bug', lanes: 'assignee', mine: true, recentDone: false })).toEqual({
    typeFilter: 'bug',
    lanes: 'assignee',
    mine: true,
    recentDone: false,
  })
  expect(boardConfig({ lanes: 'weird', typeFilter: 3 })).toMatchObject({ lanes: 'none', typeFilter: '' })
})

test('editLabels adds, removes and dedupes', () => {
  expect(editLabels(['a', 'b'], ['c', 'a'], ['b'])).toEqual(['a', 'c'])
})
