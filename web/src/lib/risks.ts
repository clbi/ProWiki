import { queryOptions } from '@tanstack/react-query'
import { api, type Risk, type RiskInput, type RiskLevel, type RiskMatrix, type RiskRegister, type Treatment } from './api'

export const riskMatrixQuery = queryOptions({
  queryKey: ['risk-matrix'],
  queryFn: () => api<{ matrix: RiskMatrix; canEdit: boolean }>('/risk-matrix'),
  select: (r) => r.matrix,
})

export const riskMatrixSettingsQuery = queryOptions({
  queryKey: ['risk-matrix'],
  queryFn: () => api<{ matrix: RiskMatrix; canEdit: boolean }>('/risk-matrix'),
})

export const riskRegisterQuery = (space: string, open: boolean) =>
  queryOptions({
    queryKey: ['risks', space, open],
    queryFn: () => api<RiskRegister>(`/risks?open=${open}${space ? `&space=${encodeURIComponent(space)}` : ''}`),
  })

export const treatments: { value: Treatment; label: string; hint: string }[] = [
  { value: '', label: 'Not decided', hint: '' },
  { value: 'mitigate', label: 'Mitigate', hint: 'Reduce the risk with controls or changes.' },
  { value: 'accept', label: 'Accept', hint: 'Live with the residual risk. Needs approval.' },
  { value: 'transfer', label: 'Transfer', hint: 'Move the risk to a third party, such as insurance or a supplier.' },
  { value: 'avoid', label: 'Avoid', hint: 'Stop the activity that causes the risk.' },
]

export const treatmentLabel = (t: Treatment) => treatments.find((x) => x.value === t)?.label ?? t

/** The level a score falls in: the highest level whose minimum it reaches. */
export function levelFor(m: RiskMatrix, score: number | null): RiskLevel | null {
  if (!score) return null
  let out: RiskLevel | null = null
  for (const l of [...m.levels].sort((a, b) => a.min - b.min)) if (score >= l.min) out = l
  return out
}

export function scoreOf(likelihood: number | null, impact: number | null): number | null {
  return likelihood && impact ? likelihood * impact : null
}

/** Cell or badge colours for a level: a light tint of its colour with a solid border. */
export function levelStyle(l: RiskLevel | null): { backgroundColor: string; borderColor: string } {
  return l ? { backgroundColor: `${l.color}33`, borderColor: l.color } : { backgroundColor: '#ffffff', borderColor: '#e2e8f0' }
}

/** The input that saves a risk unchanged, to patch one field at a time. */
export function inputOf(r: Risk): RiskInput {
  return {
    category: r.category,
    ownerId: r.owner?.id ?? null,
    threat: r.threat,
    vulnerability: r.vulnerability,
    assets: r.assets,
    likelihood: r.likelihood,
    impact: r.impact,
    treatment: r.treatment,
    treatmentPlan: r.treatmentPlan,
    residualLikelihood: r.residualLikelihood,
    residualImpact: r.residualImpact,
    reviewDate: r.reviewDate,
  }
}

/** Whether saving the input asks for a new acceptance decision, as the server decides it. */
export function requestsAcceptance(before: Risk, next: RiskInput): boolean {
  if (next.treatment !== 'accept') return false
  return (
    before.treatment !== 'accept' ||
    before.likelihood !== next.likelihood ||
    before.impact !== next.impact ||
    before.residualLikelihood !== next.residualLikelihood ||
    before.residualImpact !== next.residualImpact
  )
}

/** Checks a matrix before saving, with the server's rules; returns a message or null. */
export function matrixProblem(m: RiskMatrix): string | null {
  const n = m.likelihood.length
  if (n < 3 || n > 6 || m.impact.length !== n) return 'The matrix must be square, 3x3 to 6x6.'
  if ([...m.likelihood, ...m.impact].some((s) => !s.trim() || s.length > 40)) return 'Axis labels must be 1 to 40 characters.'
  if (m.levels.length < 2 || m.levels.length > 6) return 'Use 2 to 6 levels.'
  if (m.levels.some((l) => !l.name.trim() || !/^#[0-9a-fA-F]{6}$/.test(l.color))) return 'Each level needs a name and a colour.'
  if (m.levels[0].min !== 1) return 'The first level must start at 1.'
  if (m.levels.some((l, i) => i > 0 && l.min <= m.levels[i - 1].min)) return 'Levels must start at increasing scores.'
  if (m.levels[m.levels.length - 1].min > n * n) return `The highest level must start at or below ${n * n}.`
  if (m.appetite < 1 || m.appetite > n * n) return `Risk appetite must be 1 to ${n * n}.`
  return null
}

/** Resizes a matrix to n steps, keeping labels that exist and scaling level starts and appetite to the new score range. */
export function resizeMatrix(m: RiskMatrix, n: number): RiskMatrix {
  const fit = (labels: string[]) => Array.from({ length: n }, (_, i) => labels[i] ?? String(i + 1))
  const old = m.likelihood.length
  if (old === n) return { ...m, likelihood: fit(m.likelihood), impact: fit(m.impact) }
  const scale = (n * n) / (old * old)
  let prev = 0
  const levels = m.levels.map((l, i) => {
    const min = i === 0 ? 1 : Math.max(prev + 1, Math.round(l.min * scale))
    prev = min
    return { ...l, min }
  })
  return { ...m, likelihood: fit(m.likelihood), impact: fit(m.impact), levels, appetite: Math.min(n * n, Math.max(1, Math.round(m.appetite * scale))) }
}
