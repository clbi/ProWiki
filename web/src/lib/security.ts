import type { SecurityCategory, SecuritySeverity } from './api.gen'

export const securityCategories: { value: SecurityCategory; label: string; hint: string }[] = [
  { value: 'attack', label: 'Attacks', hint: 'Path traversal, scanner probes, script or SQL injection in input' },
  { value: 'upload', label: 'Uploads', hint: 'Executables, disguised files, SVG or HTML with scripts' },
  { value: 'auth', label: 'Sign-ins', hint: 'Failed and blocked sign-ins, invalid tokens' },
  { value: 'access', label: 'Denied', hint: 'Requests refused for lack of permission' },
  { value: 'admin', label: 'Admin changes', hint: 'Users, roles, permissions, tokens and settings' },
]

export const severities: SecuritySeverity[] = ['info', 'low', 'medium', 'high']

/** Builds the query string for the security log API from the filters. */
export function securityQuery(f: { category: string; severity: string; q: string; ip: string }, before?: number) {
  const p = new URLSearchParams({ limit: '50' })
  if (f.category) p.set('category', f.category)
  if (f.severity) p.set('severity', f.severity)
  if (f.q.trim()) p.set('q', f.q.trim())
  if (f.ip) p.set('ip', f.ip)
  if (before) p.set('before', String(before))
  return p.toString()
}
