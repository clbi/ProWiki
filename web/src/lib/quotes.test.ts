import { describe, expect, it } from 'vitest'
import { findQuoteRanges } from './quotes'

describe('findQuoteRanges', () => {
  const blocks = [
    [{ text: 'Hello world', pos: 1 }],
    [
      { text: 'Data is ', pos: 14 },
      { text: 'stored  in', pos: 22 },
      { text: ' the EU.', pos: 33 },
    ],
  ]

  it('finds a quote inside one run', () => {
    expect(findQuoteRanges(blocks, ['world'])).toEqual([[7, 12]])
  })

  it('finds a quote across marks and collapses whitespace', () => {
    // "is stored in the" spans three runs; the double space matches one.
    expect(findQuoteRanges(blocks, ['is stored in the'])).toEqual([[19, 37]])
  })

  it('matches a multi-line quote by its first line and skips missing ones', () => {
    expect(findQuoteRanges(blocks, ['Hello\nData is', 'nowhere', ''])).toEqual([[1, 6]])
  })
})
