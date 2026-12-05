import { describe, expect, it } from 'vitest'
import type { FieldDef } from './api'
import { formKey, reportFieldValues } from './reports'

const field = (key: string): FieldDef => ({ id: key, key, name: key, type: 'text', options: [], required: false, group: '', createsType: '', createsTitle: '', restrictedGroups: [], onReport: true })

describe('reports', () => {
  it('keys forms by space and type', () => {
    expect(formKey({ spaceKey: 'ISMS', typeKey: 'incident' })).toBe('ISMS/incident')
  })
  it('sends only answered form fields', () => {
    const fields = [field('severity'), field('personal_data'), field('systems'), field('tags')]
    expect(reportFieldValues(fields, { severity: 'High', personal_data: false, systems: '', tags: [], other: 'x' })).toEqual({ severity: 'High', personal_data: false })
  })
})
