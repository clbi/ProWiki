import { beforeEach, describe, expect, it } from 'vitest'
import { applyTheme, initialTheme } from './theme'

describe('theme', () => {
  beforeEach(() => localStorage.clear())

  it('remembers the chosen theme', () => {
    const el = document.createElement('html')
    applyTheme('dark', true, el)
    expect(el.classList.contains('dark')).toBe(true)
    expect(initialTheme()).toBe('dark')
    applyTheme('light', true, el)
    expect(el.classList.contains('dark')).toBe(false)
    expect(initialTheme()).toBe('light')
  })
})
