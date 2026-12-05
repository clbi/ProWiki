import type { FieldDef, ReportForm } from './api'

/** Identifies a report form across spaces, as SPACE/type. */
export const formKey = (f: Pick<ReportForm, 'spaceKey' | 'typeKey'>) => `${f.spaceKey}/${f.typeKey}`

/** The values to send for a report: only the form's fields, without unanswered ones. */
export function reportFieldValues(fields: FieldDef[], values: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const f of fields) {
    const v = values[f.key]
    if (v === undefined || v === null || v === '' || (Array.isArray(v) && v.length === 0)) continue
    out[f.key] = v
  }
  return out
}
