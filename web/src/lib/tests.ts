import { queryOptions, type QueryClient } from '@tanstack/react-query'
import { api } from './api'
import type { TestCase, TestCycle, TestRef, TestRun, TestStatus, TestStep } from './api.gen'

export type { TestCase, TestCycle, TestRef, TestRun, TestStatus, TestStep }

export const testStatuses: TestStatus[] = ['not_executed', 'in_progress', 'pass', 'fail', 'blocked']

export const testStatusLabel: Record<TestStatus, string> = {
  not_executed: 'Not executed',
  in_progress: 'In progress',
  pass: 'Pass',
  fail: 'Fail',
  blocked: 'Blocked',
}

/** Static class names so Tailwind keeps them: badge and progress bar colors per result. */
export const testStatusClass: Record<TestStatus, string> = {
  not_executed: 'bg-slate-100 text-slate-600',
  in_progress: 'bg-sky-100 text-sky-800',
  pass: 'bg-green-100 text-green-800',
  fail: 'bg-red-100 text-red-800',
  blocked: 'bg-amber-100 text-amber-800',
}
export const testStatusBar: Record<TestStatus, string> = {
  not_executed: 'bg-slate-200',
  in_progress: 'bg-sky-400',
  pass: 'bg-green-500',
  fail: 'bg-red-500',
  blocked: 'bg-amber-400',
}

/** The result of a run from its step results; the same rule as the server's testmgmt.Derive. */
export function deriveStatus(steps: { status: TestStatus }[]): TestStatus {
  if (steps.length === 0) return 'not_executed'
  if (steps.some((s) => s.status === 'fail')) return 'fail'
  if (steps.some((s) => s.status === 'blocked')) return 'blocked'
  if (steps.every((s) => s.status === 'pass')) return 'pass'
  if (steps.some((s) => s.status !== 'not_executed')) return 'in_progress'
  return 'not_executed'
}

/** Share of executed runs (anything but not executed) and of passed runs, in percent. */
export function progress(counts: Partial<Record<string, number>>, total: number): { executed: number; passed: number } {
  if (total === 0) return { executed: 0, passed: 0 }
  const executed = total - (counts.not_executed ?? 0) - (counts.in_progress ?? 0)
  return { executed: Math.round((executed * 100) / total), passed: Math.round(((counts.pass ?? 0) * 100) / total) }
}

/** A folder in the test case library, with its subfolders and how many cases are in it and below. */
export type Folder = { name: string; path: string; count: number; children: Folder[] }

/** The folder tree of a list of test cases. Folder paths use "/" between levels; cases without one are left out. */
export function folderTree(cases: Pick<TestCase, 'folder'>[]): Folder[] {
  const root: Folder = { name: '', path: '', count: 0, children: [] }
  for (const c of cases) {
    const parts = c.folder
      .split('/')
      .map((p) => p.trim())
      .filter(Boolean)
    let node = root
    for (let i = 0; i < parts.length; i++) {
      const path = parts.slice(0, i + 1).join('/')
      let next = node.children.find((f) => f.path === path)
      if (!next) {
        next = { name: parts[i], path, count: 0, children: [] }
        node.children.push(next)
      }
      next.count++
      node = next
    }
  }
  const sort = (fs: Folder[]) => {
    fs.sort((a, b) => a.name.localeCompare(b.name))
    fs.forEach((f) => sort(f.children))
  }
  sort(root.children)
  return root.children
}

/** Whether a case is in the folder or one below it ("" is every case). */
export function inFolder(folder: string, path: string): boolean {
  if (!path) return true
  const f = folder
    .split('/')
    .map((p) => p.trim())
    .filter(Boolean)
    .join('/')
  return f === path || f.startsWith(path + '/')
}

/** A requirement in the traceability matrix with the test cases that test it. */
export type Traced = { item: TestRef; cases: TestCase[]; status: TestStatus | 'untested' }

/**
 * Traceability from test cases to what they test: each covered item with its cases, and
 * an overall result (failed if any latest result failed, blocked, passed when all passed,
 * otherwise not run yet).
 */
export function traceability(cases: TestCase[]): Traced[] {
  const by = new Map<string, Traced>()
  for (const c of cases) {
    for (const r of c.covers) {
      const t = by.get(r.key) ?? { item: r, cases: [], status: 'untested' as const }
      t.cases.push(c)
      by.set(r.key, t)
    }
  }
  for (const t of by.values()) {
    const last = t.cases.map((c) => c.lastRun?.status ?? 'not_executed')
    t.status = last.every((s) => s === 'not_executed') ? 'untested' : deriveStatus(last.map((status) => ({ status })))
  }
  return [...by.values()].sort((a, b) => a.item.key.localeCompare(b.item.key, undefined, { numeric: true }))
}

export const testCasesQuery = (spaceKey: string) =>
  queryOptions({ queryKey: ['tests', spaceKey, 'cases'], queryFn: () => api<{ cases: TestCase[] }>(`/spaces/${spaceKey}/test-cases`).then((r) => r.cases) })

export const testCyclesQuery = (spaceKey: string) =>
  queryOptions({ queryKey: ['tests', spaceKey, 'cycles'], queryFn: () => api<{ cycles: TestCycle[] }>(`/spaces/${spaceKey}/test-cycles`).then((r) => r.cycles) })

export const testStepsQuery = (itemKey: string) =>
  queryOptions({ queryKey: ['tests', 'steps', itemKey], queryFn: () => api<{ steps: TestStep[] }>(`/items/${itemKey}/test-steps`).then((r) => r.steps) })

export const testRunsQuery = (itemKey: string) =>
  queryOptions({ queryKey: ['tests', 'runs', itemKey], queryFn: () => api<{ runs: TestRun[] }>(`/items/${itemKey}/test-runs`).then((r) => r.runs) })

export const testCoverageQuery = (itemKey: string) =>
  queryOptions({
    queryKey: ['tests', 'coverage', itemKey],
    queryFn: () => api<{ cases: (TestRef & { lastRun: TestCase['lastRun'] })[] }>(`/items/${itemKey}/test-coverage`).then((r) => r.cases),
  })

/** Call after a test script, run or defect changed: every test view goes stale. */
export function testsChanged(qc: QueryClient): Promise<void> {
  return qc.invalidateQueries({ predicate: ({ queryKey: k }) => k[0] === 'tests' || (k[0] === 'spaces' && k[2] === 'items') })
}
