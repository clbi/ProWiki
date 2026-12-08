/** Turns the accent colour from the system settings into the brand palette. */

// Lightness and chroma of each brand shade for the default petrol accent,
// copied from index.css (accent.test.ts checks they match). A custom
// accent keeps the lightness, so text on and next to brand colours stays
// as readable, and takes its hue and saturation from the picked colour.
export const shades: [number, number, number][] = [
  [50, 0.97, 0.012],
  [100, 0.94, 0.022],
  [200, 0.88, 0.035],
  [300, 0.78, 0.05],
  [400, 0.64, 0.06],
  [500, 0.5, 0.065],
  [600, 0.345, 0.052],
  [700, 0.29, 0.045],
  [800, 0.25, 0.038],
  [900, 0.21, 0.03],
  [950, 0.17, 0.024],
]

// Neutrals lean towards the brand hue with these chromas (index.css too).
export const neutrals: [number, number, number][] = [
  [50, 0.977, 0.005],
  [100, 0.953, 0.008],
  [200, 0.912, 0.011],
  [300, 0.85, 0.015],
  [400, 0.7, 0.021],
  [500, 0.56, 0.027],
  [600, 0.47, 0.033],
  [700, 0.41, 0.04],
  [800, 0.37, 0.046],
  [900, 0.33, 0.05],
  [950, 0.23, 0.031],
]

const defaultChroma = 0.052
// The most saturation a custom accent gets, three times the default, so
// strong colours stay calm enough for large surfaces.
const maxScale = 3

/** The default petrol accent, close to brand-600, for the colour picker. */
export const defaultAccent = '#183e4f'

export function isAccentColor(c: string): boolean {
  return /^#[0-9a-f]{6}$/i.test(c)
}

/** Converts #rrggbb to OKLCH: lightness 0..1, chroma and hue in degrees. */
export function hexToOklch(hex: string): { l: number; c: number; h: number } {
  const lin = [1, 3, 5].map((i) => {
    const v = parseInt(hex.slice(i, i + 2), 16) / 255
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  })
  const [r, g, b] = lin
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s
  const h = (Math.atan2(B, A) * 180) / Math.PI
  return { l: L, c: Math.hypot(A, B), h: h < 0 ? h + 360 : h }
}

const fmt = (n: number, d: number) => String(Number(n.toFixed(d)))

/**
 * The CSS variables for an accent colour: the brand shades and the
 * neutrals tinted towards its hue. Empty for the default accent.
 */
export function accentPalette(hex: string | undefined): Record<string, string> {
  if (!hex || !isAccentColor(hex)) return {}
  const { c, h } = hexToOklch(hex)
  const scale = Math.min(c / defaultChroma, maxScale)
  const tint = Math.min(scale, 1)
  const out: Record<string, string> = {}
  for (const [n, l, ch] of shades) out[`--color-brand-${n}`] = `oklch(${l} ${fmt(ch * scale, 4)} ${fmt(h, 1)})`
  for (const [n, l, ch] of neutrals) out[`--color-slate-${n}`] = `oklch(${l} ${fmt(ch * tint, 4)} ${fmt(h, 1)})`
  return out
}

/** Sets the accent's CSS variables on the page, or removes them for the default. */
export function applyAccent(hex: string | undefined, el: HTMLElement = document.documentElement) {
  const vars = accentPalette(hex)
  for (const [n] of shades) el.style.removeProperty(`--color-brand-${n}`)
  for (const [n] of neutrals) el.style.removeProperty(`--color-slate-${n}`)
  for (const [k, v] of Object.entries(vars)) el.style.setProperty(k, v)
}
