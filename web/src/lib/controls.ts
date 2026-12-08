import { queryOptions } from '@tanstack/react-query'
import { api, type Control, type ControlInput, type ControlStatus, type Coverage, type Effectiveness, type Framework, type LibraryFramework, type Posture, type Requirement, type RequirementRef, type SoARow, type SoASummary } from './api'

export const frameworksQuery = queryOptions({
  queryKey: ['frameworks'],
  queryFn: () => api<{ frameworks: Framework[]; canManage: boolean }>('/frameworks'),
})

export const frameworkQuery = (key: string) =>
  queryOptions({
    queryKey: ['frameworks', key],
    queryFn: () => api<{ framework: Framework; requirements: Requirement[] }>(`/frameworks/${encodeURIComponent(key)}`),
  })

export const libraryQuery = queryOptions({
  queryKey: ['frameworks', 'library'],
  queryFn: () => api<{ frameworks: LibraryFramework[] }>('/framework-library').then((r) => r.frameworks),
})

export const requirementSearchQuery = (q: string, framework: string) =>
  queryOptions({
    queryKey: ['requirements', q, framework],
    queryFn: () =>
      api<{ requirements: RequirementRef[] }>(`/requirements?q=${encodeURIComponent(q)}&framework=${encodeURIComponent(framework)}`).then((r) => r.requirements),
    enabled: q.trim().length >= 1,
  })

export const controlsQuery = (spaceKey: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'controls'],
    queryFn: () => api<{ controls: Control[]; canEdit: boolean }>(`/spaces/${spaceKey}/controls`),
  })

export const soaQuery = (spaceKey: string, framework: string) =>
  queryOptions({
    queryKey: ['spaces', spaceKey, 'soa', framework],
    queryFn: () =>
      api<{ framework: Framework; rows: SoARow[]; summary: SoASummary; canEdit: boolean }>(`/spaces/${spaceKey}/soa?framework=${encodeURIComponent(framework)}`),
    enabled: !!framework,
  })

export const complianceQuery = queryOptions({
  queryKey: ['compliance'],
  queryFn: () => api<{ postures: Posture[] }>('/compliance').then((r) => r.postures),
})

export const controlStatuses: { value: ControlStatus; label: string; className: string }[] = [
  { value: 'planned', label: 'Planned', className: 'bg-slate-100 text-slate-700' },
  { value: 'in_progress', label: 'In progress', className: 'bg-blue-100 text-blue-800' },
  { value: 'implemented', label: 'Implemented', className: 'bg-green-100 text-green-800' },
  { value: 'not_applicable', label: 'Not applicable', className: 'bg-slate-100 text-slate-500' },
]

export const statusOf = (s: ControlStatus) => controlStatuses.find((x) => x.value === s) ?? controlStatuses[0]

export const effectivenessLabels: Record<Effectiveness, string> = {
  '': 'Not assessed',
  effective: 'Effective',
  partially_effective: 'Partially effective',
  ineffective: 'Ineffective',
}

export const coverageLabels: Record<Coverage, { label: string; className: string; bar: string }> = {
  covered: { label: 'Covered', className: 'bg-green-100 text-green-800', bar: 'bg-green-500' },
  partial: { label: 'Partial', className: 'bg-amber-100 text-amber-900', bar: 'bg-amber-400' },
  gap: { label: 'Gap', className: 'bg-red-100 text-red-800', bar: 'bg-red-400' },
  not_applicable: { label: 'Not applicable', className: 'bg-slate-100 text-slate-600', bar: 'bg-slate-300' },
}

/** Share of applicable requirements that are covered, in whole percent. */
export function coveragePercent(s: SoASummary): number {
  return s.applicable ? Math.round((s.covered / s.applicable) * 100) : 0
}

/** Groups rows by section, keeping their order. */
export function bySection<T extends { section: string }>(rows: T[]): [string, T[]][] {
  const out = new Map<string, T[]>()
  for (const r of rows) {
    const list = out.get(r.section)
    if (list) list.push(r)
    else out.set(r.section, [r])
  }
  return [...out.entries()]
}

export const emptyControl: ControlInput = {
  ref: '',
  title: '',
  description: '',
  ownerId: null,
  status: 'planned',
  effectiveness: '',
  testFrequencyMonths: null,
  lastTestedAt: null,
  evidence: '',
  evidenceFrequencyMonths: null,
  lastEvidenceAt: null,
  requirementIds: [],
  scheduleTests: false,
}

export function inputOfControl(c: Control): ControlInput {
  return {
    ref: c.ref,
    title: c.title,
    description: c.description,
    ownerId: c.owner?.id ?? null,
    status: c.status,
    effectiveness: c.effectiveness,
    testFrequencyMonths: c.testFrequencyMonths,
    lastTestedAt: c.lastTestedAt,
    evidence: c.evidence,
    evidenceFrequencyMonths: c.evidenceFrequencyMonths,
    lastEvidenceAt: c.lastEvidenceAt,
    requirementIds: c.requirements.map((r) => r.id),
    scheduleTests: c.testsScheduled,
  }
}

/** Suggests the next control ref from existing ones, such as C-07 after C-06. */
export function nextRef(controls: { ref: string }[]): string {
  let best: { prefix: string; n: number; width: number } | null = null
  for (const c of controls) {
    const m = /^(.*?)(\d+)$/.exec(c.ref)
    if (m && (!best || Number(m[2]) > best.n)) best = { prefix: m[1], n: Number(m[2]), width: m[2].length }
  }
  if (!best) return 'C-01'
  return best.prefix + String(best.n + 1).padStart(best.width, '0')
}

/** Filters controls by text, status and whether a test or evidence is overdue. */
export function filterControls(list: Control[], q: string, status: ControlStatus | '', overdue: boolean): Control[] {
  const needle = q.trim().toLowerCase()
  return list.filter(
    (c) =>
      (!status || c.status === status) &&
      (!overdue || c.testOverdue || c.evidenceOverdue) &&
      (!needle || `${c.ref} ${c.title} ${c.requirements.map((r) => r.ref).join(' ')}`.toLowerCase().includes(needle)),
  )
}
