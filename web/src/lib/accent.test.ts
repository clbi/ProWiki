import { describe, expect, it } from 'vitest'
import css from '../index.css?raw'
import { accentPalette, applyAccent, darkNeutrals, darkShades, defaultAccent, hexToOklch, neutrals, shades } from './accent'

describe('accent colour', () => {
  it('uses the lightness and chroma of the default palette in index.css', () => {
    for (const [name, table] of [
      ['brand-light', shades],
      ['brand-dark', darkShades],
      ['slate-light', neutrals],
      ['slate-dark', darkNeutrals],
    ] as const) {
      for (const [n, l, c] of table) {
        const m = css.match(new RegExp(`--${name}-${n}: oklch\\(([0-9.]+) ([0-9.]+) `))
        expect(m, `--${name}-${n} in index.css`).not.toBeNull()
        expect([Number(m![1]), Number(m![2])]).toEqual([l, c])
      }
    }
  })

  it('reads the default ink indigo as about the default brand colour', () => {
    const { l, c, h } = hexToOklch(defaultAccent)
    expect(l).toBeCloseTo(0.345, 1)
    expect(c).toBeGreaterThan(0.08)
    expect(c).toBeLessThan(0.12)
    expect(h).toBeGreaterThan(270)
    expect(h).toBeLessThan(290)
  })

  it('keeps the lightness ladder and takes the hue', () => {
    const p = accentPalette('#7a1f5c')
    const hue = hexToOklch('#7a1f5c').h.toFixed(1)
    expect(p['--brand-light-600']).toMatch(new RegExp(`^oklch\\(0\\.345 [0-9.]+ ${hue.replace('.', '\\.')}\\)$`))
    expect(p['--brand-light-50']).toMatch(/^oklch\(0\.97 /)
    expect(p['--slate-light-900']).toMatch(/^oklch\(0\.33 /)
    expect(p['--brand-dark-600']).toMatch(/^oklch\(0\.56 /)
    expect(p['--slate-dark-50']).toMatch(/^oklch\(0\.16 /)
  })

  it('caps strong colours and greys out grey', () => {
    const strong = accentPalette('#ff0000')['--brand-light-600']
    expect(Number(strong.split(' ')[1])).toBeLessThanOrEqual(0.1 * 2)
    const grey = accentPalette('#808080')['--brand-light-600']
    expect(Number(grey.split(' ')[1])).toBeLessThan(0.005)
  })

  it('is empty for the default or a bad value', () => {
    expect(accentPalette('')).toEqual({})
    expect(accentPalette('red')).toEqual({})
  })

  it('sets and clears the variables', () => {
    const el = document.createElement('div')
    applyAccent('#2e7d32', el)
    expect(el.style.getPropertyValue('--brand-dark-600')).toMatch(/^oklch/)
    applyAccent('', el)
    expect(el.style.getPropertyValue('--brand-dark-600')).toBe('')
  })
})
