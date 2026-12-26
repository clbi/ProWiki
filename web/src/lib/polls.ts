import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from './api'
import type { Poll, PollAnswerInput, PollInput, PollOption, PollQuestion, PollQuestionInput, PollQuestionType, PollResults, PollRiskResult, PollView } from './api.gen'

export type { Poll, PollAnswerInput, PollInput, PollOption, PollQuestion, PollQuestionInput, PollQuestionType, PollResults, PollRiskResult, PollView }

export const questionTypes: { value: PollQuestionType; label: string; hint: string }[] = [
  { value: 'choice', label: 'Multiple choice', hint: 'Pick one or more of the options.' },
  { value: 'rating', label: 'Rating', hint: 'Rate each option on a scale.' },
  { value: 'risk', label: 'Risk', hint: 'Place a risk on the risk matrix.' },
  { value: 'text', label: 'Free text', hint: 'Answer in your own words.' },
]

export const questionTypeLabel = (t: PollQuestionType) => questionTypes.find((x) => x.value === t)?.label ?? t

export const stateLabel: Record<Poll['state'], string> = { draft: 'Draft', open: 'Open', closed: 'Closed' }

/** The code as people read it aloud: 1234 5678. */
export const formatCode = (code: string) => code.replace(/^(\d{4})(\d+)$/, '$1 $2')

export const joinUrl = (code: string) => `${window.location.origin}/vote/${code}`

export const pollsQuery = (spaceKey: string) =>
  queryOptions({ queryKey: ['polls', 'space', spaceKey], queryFn: () => api<{ polls: Poll[] }>(`/spaces/${spaceKey}/polls`).then((r) => r.polls) })

/** How often to ask for new votes and presenter changes: often while a poll runs. */
const interval = (p: PollView | undefined) => (p?.state === 'closed' ? 15_000 : 2_000)

export const pollQuery = (id: string) =>
  queryOptions({ queryKey: ['polls', 'poll', id], queryFn: () => api<PollView>(`/polls/${id}`), refetchInterval: (q) => interval(q.state.data), retry: false })

export const joinQuery = (code: string) =>
  queryOptions({
    queryKey: ['polls', 'join', code],
    queryFn: () => api<PollView>(`/poll-codes/${encodeURIComponent(code)}`),
    refetchInterval: (q) => (q.state.error ? false : interval(q.state.data)),
    retry: false,
  })

/** Call with the poll the server answered a change with. */
export function pollChanged(qc: QueryClient, p: PollView) {
  // A refetch under way could bring back the poll as it was before the change.
  void qc.cancelQueries({ queryKey: ['polls', 'poll', p.id] })
  qc.setQueryData(pollQuery(p.id).queryKey, p)
  void qc.invalidateQueries({ queryKey: ['polls', 'space'] })
}

/** The input that saves a question unchanged. */
export function questionInput(q: PollQuestion): PollQuestionInput {
  return {
    type: q.type,
    prompt: q.prompt,
    description: q.description,
    options: q.options,
    maxChoices: q.maxChoices,
    scaleMax: q.scaleMax,
    risk: q.risk?.key ?? '',
    residual: q.residual,
  }
}

/** Whether an answer is complete enough to send. */
export function answerReady(q: Pick<PollQuestion, 'type'>, a: PollAnswerInput): boolean {
  switch (q.type) {
    case 'choice':
      return (a.options?.length ?? 0) > 0
    case 'rating':
      return Object.keys(a.ratings ?? {}).length > 0
    case 'risk':
      return !!a.likelihood && !!a.impact
    case 'text':
      return !!a.text?.trim()
  }
}

/** Picks or unpicks an option. With one choice, picking replaces; otherwise the limit holds. */
export function toggleOption(picked: string[], id: string, max: number): string[] {
  if (max === 1) return [id]
  if (picked.includes(id)) return picked.filter((x) => x !== id)
  return picked.length < max ? [...picked, id] : picked
}

export const percent = (n: number, of: number) => (of === 0 ? 0 : Math.round((n * 100) / of))

/** Lowest and highest step someone picked for likelihood and impact. */
export function riskRange(r: PollRiskResult): { likelihood: [number, number]; impact: [number, number] } {
  const ls: number[] = []
  const is: number[] = []
  r.cells.forEach((row, l) =>
    row.forEach((n, i) => {
      if (n > 0) {
        ls.push(l + 1)
        is.push(i + 1)
      }
    }),
  )
  return { likelihood: [Math.min(...ls), Math.max(...ls)], impact: [Math.min(...is), Math.max(...is)] }
}

/** On what people are two or more steps apart, which is worth talking about before settling a score. */
export function disagreement(r: PollRiskResult): ('likelihood' | 'impact')[] {
  const range = riskRange(r)
  return (['likelihood', 'impact'] as const).filter((k) => range[k][1] - range[k][0] >= 2)
}

/** An answer in words, for the list of who answered what. */
export function answerText(q: PollQuestion, a: PollAnswerInput, axes?: { likelihood: string[]; impact: string[] }): string {
  const name = (id: string) => q.options.find((o) => o.id === id)?.text ?? id
  switch (q.type) {
    case 'choice':
      return (a.options ?? []).map(name).join(', ')
    case 'rating':
      return q.options
        .filter((o) => a.ratings?.[o.id])
        .map((o) => `${o.text}: ${a.ratings?.[o.id]}`)
        .join(', ')
    case 'risk':
      return `${axes?.likelihood[(a.likelihood ?? 0) - 1] ?? a.likelihood} × ${axes?.impact[(a.impact ?? 0) - 1] ?? a.impact}`
    case 'text':
      return a.text ?? ''
  }
}
