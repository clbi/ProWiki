import { describe, expect, it } from 'vitest'
import { snippetParts } from './search'

describe('snippetParts', () => {
  it('splits highlights', () => {
    expect(snippetParts('Roll back \u0002Swish\u0003 when \u0002pay\u0003ments fail')).toEqual([
      { text: 'Roll back ', mark: false },
      { text: 'Swish', mark: true },
      { text: ' when ', mark: false },
      { text: 'pay', mark: true },
      { text: 'ments fail', mark: false },
    ])
  })
  it('handles plain text and an unclosed mark', () => {
    expect(snippetParts('plain')).toEqual([{ text: 'plain', mark: false }])
    expect(snippetParts('a \u0002b')).toEqual([
      { text: 'a ', mark: false },
      { text: 'b', mark: true },
    ])
  })
})
