import { describe, expect, it } from 'vitest'
import { fieldsToText, textToFields } from './webhooks'

describe('webhook variables', () => {
  it('round-trips name = path lines', () => {
    const f = { title: 'incident.title', severity: 'incident.labels.0' }
    expect(textToFields(fieldsToText(f))).toEqual(f)
  })
  it('skips blank and malformed lines and keeps = in paths out', () => {
    expect(textToFields('a = x.y\n\nnope\n = z\nb=c')).toEqual({ a: 'x.y', b: 'c' })
  })
})
