/** "1h0m0s" → "1 h", "30s" → "30 s", "2m0s" → "2 min". */
export function interval(every: string): string {
  const m = /^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+(?:\.\d+)?)s)?$/.exec(every)
  if (!m) return every
  const [h, min, s] = [Number(m[1] ?? 0), Number(m[2] ?? 0), Number(m[3] ?? 0)]
  const parts = [h && `${h} h`, min && `${min} min`, s && `${s} s`].filter(Boolean)
  return parts.length ? `every ${parts.join(' ')}` : every
}

