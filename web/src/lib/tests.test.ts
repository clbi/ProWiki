import { describe, expect, it } from 'vitest'
import type { TestCase } from './api.gen'
import { deriveStatus, folderTree, inFolder, progress, traceability } from './tests'

const ref = (key: string) => ({ key, title: key, statusName: 'To do', statusCategory: 'todo' as const, typeKey: 'story', typeName: 'Story', typeColor: 'green' })
const tc = (key: string, folder: string, covers: string[], last?: 'pass' | 'fail'): TestCase => ({
  ...ref(key),
  typeKey: 'test-case',
  priority: 'medium',
  labels: [],
  folder,
  component: '',
  steps: 1,
  covers: covers.map(ref),
  lastRun: last ? { status: last, cycleKey: 'QA-9', executedAt: null } : null,
})

describe('tests', () => {
  it('derives a run result from its steps', () => {
    expect(deriveStatus([])).toBe('not_executed')
    expect(deriveStatus([{ status: 'pass' }, { status: 'not_executed' }])).toBe('in_progress')
    expect(deriveStatus([{ status: 'pass' }, { status: 'pass' }])).toBe('pass')
    expect(deriveStatus([{ status: 'blocked' }, { status: 'fail' }])).toBe('fail')
    expect(deriveStatus([{ status: 'blocked' }, { status: 'pass' }])).toBe('blocked')
  })

  it('builds the folder tree', () => {
    const tree = folderTree([tc('QA-1', 'Login/SSO', []), tc('QA-2', 'Login', []), tc('QA-3', ' Billing / Invoices ', []), tc('QA-4', '', [])])
    expect(tree.map((f) => [f.path, f.count])).toEqual([
      ['Billing', 1],
      ['Login', 2],
    ])
    expect(tree[1].children[0]).toMatchObject({ path: 'Login/SSO', count: 1 })
    expect(inFolder('Login/SSO', 'Login')).toBe(true)
    expect(inFolder('Loginx', 'Login')).toBe(false)
    expect(inFolder(' Billing / Invoices', 'Billing/Invoices')).toBe(true)
  })

  it('computes progress', () => {
    expect(progress({ pass: 2, fail: 1, not_executed: 1 }, 4)).toEqual({ executed: 75, passed: 50 })
    expect(progress({}, 0)).toEqual({ executed: 0, passed: 0 })
  })

  it('traces requirements to their tests', () => {
    const t = traceability([tc('QA-1', '', ['APP-2', 'APP-10'], 'pass'), tc('QA-2', '', ['APP-2'], 'fail'), tc('QA-3', '', ['APP-3'])])
    expect(t.map((x) => [x.item.key, x.cases.length, x.status])).toEqual([
      ['APP-2', 2, 'fail'],
      ['APP-3', 1, 'untested'],
      ['APP-10', 1, 'pass'],
    ])
  })
})
