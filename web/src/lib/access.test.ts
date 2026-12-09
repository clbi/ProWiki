import { describe, expect, it } from 'vitest'
import type { AccessGrant, AccessSpace, UserAccess } from './api.gen'
import { blockedSummary, grantSource, grantsByRole, principalName, restrictionSummary, roleReason, spaceMatches } from './access'

const user = (name: string, role: AccessGrant['role'], email = ''): AccessGrant => ({ type: 'user', id: name, name, email, role })
const group = (name: string, role: AccessGrant['role']): AccessGrant => ({ type: 'group', id: name, name, members: 3, role })

const space: AccessSpace = {
  id: 's',
  key: 'OPS',
  name: 'Operations',
  type: 'product',
  archived: false,
  aiEnabled: true,
  grants: [user('Ada', 'admin', 'ada@example.com'), group('HR', 'viewer'), user('Bob', 'editor')],
  denied: [{ type: 'group', id: 'c', name: 'Contractors' }],
  restrictedPages: 2,
  restrictedItems: 1,
  restrictedTypes: 0,
  restrictedFields: 0,
}

type UserSpace = UserAccess['spaces'][number]
const us = (patch: Partial<UserSpace>): UserSpace => ({
  id: 's',
  key: 'OPS',
  name: 'Operations',
  type: 'product',
  archived: false,
  role: 'editor',
  grants: [],
  deniedBy: [],
  bypassesRestrictions: false,
  pages: [],
  items: [],
  types: [],
  hiddenFields: [],
  ...patch,
})

describe('grantsByRole', () => {
  it('splits grants by role', () => {
    const r = grantsByRole(space.grants)
    expect([r.admin.length, r.editor.length, r.viewer.length]).toEqual([1, 1, 1])
  })
})

describe('restrictionSummary', () => {
  it('lists only kinds that are restricted', () => {
    expect(restrictionSummary(space)).toBe('2 pages, 1 item')
    expect(restrictionSummary({ restrictedPages: 0, restrictedItems: 0, restrictedTypes: 1, restrictedFields: 2 })).toBe('1 item type, 2 fields')
    expect(restrictionSummary({ restrictedPages: 0, restrictedItems: 0, restrictedTypes: 0, restrictedFields: 0 })).toBe('')
  })
})

describe('names', () => {
  it('says how a grant applies and names deleted principals', () => {
    expect(grantSource(user('Ada', 'viewer'))).toBe('Directly')
    expect(grantSource(group('HR', 'viewer'))).toBe('Group HR')
    expect(principalName({ type: 'group', id: 'x', name: '', missing: true })).toBe('(deleted group)')
  })
})

describe('spaceMatches', () => {
  it('matches key, name, people, emails and denied groups', () => {
    expect(spaceMatches(space, '')).toBe(true)
    expect(spaceMatches(space, 'ops')).toBe(true)
    expect(spaceMatches(space, 'ADA@')).toBe(true)
    expect(spaceMatches(space, 'contract')).toBe(true)
    expect(spaceMatches(space, 'zed')).toBe(false)
  })
})

describe('blockedSummary', () => {
  it('counts what restrictions hide from the user', () => {
    const s = us({
      pages: [
        { pageId: '1', title: 'Salaries', canView: false, canEdit: false },
        { pageId: '2', title: 'Policy', canView: true, canEdit: false },
      ],
      items: [{ id: 'i', key: 'OPS-1', title: 'Leak', canView: false }],
      hiddenFields: ['Bug: Cost'],
    })
    expect(blockedSummary(s)).toBe('1 page hidden, 1 read-only, 1 item hidden, 1 field hidden')
    expect(blockedSummary({ ...s, bypassesRestrictions: true })).toBe('')
    expect(blockedSummary({ ...s, role: 'none' })).toBe('')
  })
})

describe('roleReason', () => {
  it('explains denials, archives and global admins', () => {
    expect(roleReason(us({ role: 'none', deniedBy: [{ type: 'group', id: 'c', name: 'Contractors' }] }), false)).toMatch(/Denied through Contractors/)
    expect(roleReason(us({ role: 'viewer', archived: true, grants: [user('Ada', 'editor')] }), false)).toMatch(/Archived/)
    expect(roleReason(us({}), true)).toMatch(/Global admin/)
    expect(roleReason(us({}), false)).toBe('')
  })
})
