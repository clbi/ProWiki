/** Variables as editable text, one "name = path" per line. */
export function fieldsToText(fields: Record<string, string> | undefined): string {
  return Object.entries(fields ?? {})
    .map(([k, v]) => `${k} = ${v}`)
    .join('\n')
}

export function textToFields(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const i = line.indexOf('=')
    if (i < 0) continue
    const k = line.slice(0, i).trim()
    const v = line.slice(i + 1).trim()
    if (k && v) out[k] = v
  }
  return out
}
