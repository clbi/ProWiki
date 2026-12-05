import { describe, expect, it } from 'vitest'
import { joinAddresses, splitAddresses, waitingStatus } from './support'

describe('support helpers', () => {
  it('splits addresses on commas, semicolons and spaces', () => {
    expect(splitAddresses(' a@x.se, b@y.se;c@z.se  d@w.se ')).toEqual(['a@x.se', 'b@y.se', 'c@z.se', 'd@w.se'])
    expect(splitAddresses('')).toEqual([])
    expect(joinAddresses(['a@x.se', 'b@y.se'])).toBe('a@x.se, b@y.se')
  })
  it('suggests waiting on customer after a reply', () => {
    const statuses = ['New', 'Open', 'Waiting on customer', 'Resolved']
    expect(waitingStatus(statuses, 'Open')).toBe('Waiting on customer')
    expect(waitingStatus(statuses, 'Waiting on customer')).toBe('')
    expect(waitingStatus(['To do', 'Done'], 'To do')).toBe('')
  })
})
