import { describe, expect, it } from 'vitest'
import css from '../index.css?raw'
import { accentPalette, applyAccent, hexToOklch, neutrals, shades } from './accent'

describe('accent colour', () => {
  it('uses the lightness and chroma of the default palette in index.css', () => {
    for (const [name, table] of [
      ['brand', shades],
      ['slate', neutrals],
    ] as const) {
      for (const [n, l, c] of table) {
        const m = css.match(new RegExp(`--color-${name}-${n}: oklch\\(([0-9.]+) ([0-9.]+) `))
        expect(m, `--color-${name}-${n} in index.css`).not.toBeNull()
        expect([Number(m![1]), Number(m![2])]).toEqual([l, c])
      }
    }
  })

  it('reads the default petrol as about the default brand colour', () => {
    const { l, c, h } = hexToOklch('#183e4f')
    expect(l).toBeCloseTo(0.34, 1)
    expect(c).toBeGreaterThan(0.04)
    expect(c).toBeLessThan(0.07)
    expect(h).toBeGreaterThan(220)
    expect(h).toBeLessThan(240)
  })

  it('keeps the lightness ladder and takes the hue', () => {
    const p = accentPalette('#7a1f5c')
    const hue = hexToOklch('#7a1f5c').h.toFixed(1)
    expect(p['--color-brand-600']).toMatch(new RegExp(`^oklch\\(0\\.345 [0-9.]+ ${hue.replace('.', '\\.')}\\)$`))
    expect(p['--color-brand-50']).toMatch(/^oklch\(0\.97 /)
    expect(p['--color-slate-900']).toMatch(/^oklch\(0\.33 /)
  })

  it('caps strong colours and greys out grey', () => {
    const strong = accentPalette('#ff0000')['--color-brand-600']
    expect(Number(strong.split(' ')[1])).toBeLessThanOrEqual(0.052 * 3)
    const grey = accentPalette('#808080')['--color-brand-600']
    expect(Number(grey.split(' ')[1])).toBeLessThan(0.005)
  })

  it('is empty for the default or a bad value', () => {
    expect(accentPalette('')).toEqual({})
    expect(accentPalette('red')).toEqual({})
  })

  it('sets and clears the variables', () => {
    const el = document.createElement('div')
    applyAccent('#2e7d32', el)
    expect(el.style.getPropertyValue('--color-brand-600')).toMatch(/^oklch/)
    applyAccent('', el)
    expect(el.style.getPropertyValue('--color-brand-600')).toBe('')
  })
})
