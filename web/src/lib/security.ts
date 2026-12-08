import type { SecurityCategory, SecuritySeverity } from './api.gen'
import { palette } from './charts'

export const securityCategories: { value: SecurityCategory; label: string; hint: string }[] = [
  { value: 'attack', label: 'Attacks', hint: 'Path traversal, scanner probes, script or SQL injection in input' },
  { value: 'upload', label: 'Uploads', hint: 'Executables, disguised files, SVG or HTML with scripts' },
  { value: 'auth', label: 'Sign-ins', hint: 'Failed and blocked sign-ins, invalid tokens' },
  { value: 'access', label: 'Denied', hint: 'Requests refused for lack of permission' },
  { value: 'admin', label: 'Admin changes', hint: 'Users, roles, permissions, tokens and settings' },
]

export const severities: SecuritySeverity[] = ['info', 'low', 'medium', 'high']

/** Each category keeps its colour, in the fixed order of the chart palette. */
export const categoryColor: Record<SecurityCategory, string> = Object.fromEntries(
  securityCategories.map((c, i) => [c.value, palette[i]]),
) as Record<SecurityCategory, string>

export type SecurityFilters = { category: string; severity: string; q: string; ip: string; from?: string; to?: string }

/** Builds the query string for the security log API from the filters. */
export function securityQuery(f: SecurityFilters, before?: number) {
  const p = new URLSearchParams({ limit: '50' })
  if (f.category) p.set('category', f.category)
  if (f.severity) p.set('severity', f.severity)
  if (f.q.trim()) p.set('q', f.q.trim())
  if (f.ip) p.set('ip', f.ip)
  if (f.from) p.set('from', f.from)
  if (f.to) p.set('to', f.to)
  if (before) p.set('before', String(before))
  return p.toString()
}

/** A rounded maximum for a chart axis, so gridlines fall on round numbers. */
export function niceMax(n: number) {
  if (n <= 4) return 4
  const step = 10 ** Math.floor(Math.log10(n))
  for (const m of [1, 2, 2.5, 5, 10]) if (m * step >= n) return m * step
  return 10 * step
}

/** Splits a link such as "/settings/security?ip=1.2.3.4" into a path and search params. */
export function splitLink(link: string): { to: string; search?: Record<string, string> } {
  const [to, q] = link.split('?', 2)
  return q ? { to, search: Object.fromEntries(new URLSearchParams(q)) } : { to }
}
