import { describe, expect, it } from 'vitest'
import { messageText, parseEvents } from './assistant'

describe('parseEvents', () => {
  it('emits complete events and keeps the rest', () => {
    const got: [string, string][] = []
    const rest = parseEvents('event: text\ndata: {"delta":"Hi"}\n\nevent: done\ndata: {"mess', (e, d) => got.push([e, d]))
    expect(got).toEqual([['text', '{"delta":"Hi"}']])
    expect(rest).toBe('event: done\ndata: {"mess')
    parseEvents(rest + 'ages":[]}\n\n', (e, d) => got.push([e, d]))
    expect(got[1]).toEqual(['done', '{"messages":[]}'])
  })
})

describe('messageText', () => {
  it('joins text blocks and skips tool calls', () => {
    expect(messageText({ role: 'assistant', content: [{ text: 'One' }, { toolUse: { id: '1', name: 'x', input: {} } }, { text: 'Two' }] })).toBe('One\n\nTwo')
  })
})
