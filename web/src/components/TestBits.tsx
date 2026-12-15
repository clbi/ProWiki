import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, Bug, ChevronDown, ChevronRight, ListPlus, Pencil, Play, Plus, Trash2, X } from 'lucide-react'
import { type FormEvent, type ReactNode, useState } from 'react'
import { api } from '../lib/api'
import {
  deriveStatus,
  folderTree,
  inFolder,
  testCasesQuery,
  testCoverageQuery,
  testRunsQuery,
  testsChanged,
  testStatusBar,
  testStatusClass,
  testStatusLabel,
  testStatuses,
  testStepsQuery,
  type Folder,
  type TestRef,
  type TestRun,
  type TestStatus,
  type TestStep,
} from '../lib/tests'
import { Avatar, PriorityIcon, StatusPill, TypeIcon } from './ItemBits'
import { Button, ErrorText, Input, Select } from './ui'

export function TestStatusBadge({ status, className }: { status: TestStatus; className?: string }) {
  return <span className={clsx('inline-block rounded px-1.5 py-0.5 text-xs font-semibold whitespace-nowrap', testStatusClass[status], className)}>{testStatusLabel[status]}</span>
}

/** A stacked bar of runs per result. */
export function TestProgress({ counts, total, className }: { counts: Partial<Record<string, number>>; total: number; className?: string }) {
  const order: TestStatus[] = ['pass', 'fail', 'blocked', 'in_progress', 'not_executed']
  return (
    <div
      className={clsx('flex h-2 overflow-hidden rounded-full bg-slate-100', className)}
      role="img"
      aria-label={order
        .filter((s) => counts[s])
        .map((s) => `${counts[s]} ${testStatusLabel[s].toLowerCase()}`)
        .join(', ')}
    >
      {total > 0 && order.map((s) => (counts[s] ? <div key={s} className={testStatusBar[s]} style={{ width: `${((counts[s] ?? 0) * 100) / total}%` }} /> : null))}
    </div>
  )
}

function ItemKeyLink({ r, className }: { r: Pick<TestRef, 'key' | 'statusCategory'>; className?: string }) {
  return (
    <Link
      to="/spaces/$key/items/$itemKey"
      params={{ key: r.key.split('-')[0], itemKey: r.key }}
      className={clsx('font-mono text-xs hover:underline', r.statusCategory === 'done' ? 'text-slate-400' : 'text-slate-500', className)}
    >
      {r.key}
    </Link>
  )
}

function Panel({ title, action, children }: { title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="mt-6">
      <div className="mb-2 flex items-center justify-between gap-2">
        <h2 className="text-sm font-semibold text-slate-700">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}

const area = 'w-full resize-y rounded-md border border-slate-300 bg-white px-2 py-1 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-100'

/** The step-by-step script of a test case: action, test data and expected result per step. */
export function TestScript({ itemKey, canEdit }: { itemKey: string; canEdit: boolean }) {
  const qc = useQueryClient()
  const steps = useQuery(testStepsQuery(itemKey))
  const [draft, setDraft] = useState<TestStep[] | null>(null)
  const save = useMutation({
    mutationFn: (s: TestStep[]) => api<{ steps: TestStep[] }>(`/items/${itemKey}/test-steps`, { method: 'PUT', body: JSON.stringify({ steps: s }) }),
    onSuccess: () => {
      setDraft(null)
      testsChanged(qc)
    },
  })
  const list = steps.data ?? []
  const blank: TestStep = { action: '', data: '', expected: '' }
  const set = (i: number, patch: Partial<TestStep>) => setDraft((d) => d && d.map((s, j) => (j === i ? { ...s, ...patch } : s)))
  const move = (i: number, by: number) =>
    setDraft((d) => {
      if (!d || i + by < 0 || i + by >= d.length) return d
      const next = [...d]
      ;[next[i], next[i + by]] = [next[i + by], next[i]]
      return next
    })

  return (
    <Panel
      title="Test script"
      action={
        canEdit &&
        !draft && (
          <Button variant="secondary" onClick={() => setDraft(list.length ? list.map((s) => ({ ...s })) : [blank])}>
            <Pencil className="size-4" aria-hidden /> Edit steps
          </Button>
        )
      }
    >
      {draft ? (
        <form
          onSubmit={(e: FormEvent) => {
            e.preventDefault()
            save.mutate(draft)
          }}
        >
          <ol className="space-y-2">
            {draft.map((s, i) => (
              <li key={i} className="rounded-lg border border-slate-200 bg-white p-2">
                <div className="mb-1 flex items-center gap-2 text-xs font-semibold text-slate-500">
                  Step {i + 1}
                  <span className="ml-auto flex gap-1">
                    <button type="button" aria-label={`Move step ${i + 1} up`} className="text-slate-400 hover:text-slate-700" onClick={() => move(i, -1)}>
                      <ArrowUp className="size-4" />
                    </button>
                    <button type="button" aria-label={`Move step ${i + 1} down`} className="text-slate-400 hover:text-slate-700" onClick={() => move(i, 1)}>
                      <ArrowDown className="size-4" />
                    </button>
                    <button type="button" aria-label={`Remove step ${i + 1}`} className="text-slate-400 hover:text-red-600" onClick={() => setDraft((d) => d && d.filter((_, j) => j !== i))}>
                      <Trash2 className="size-4" />
                    </button>
                  </span>
                </div>
                <div className="grid gap-2 sm:grid-cols-3">
                  <textarea aria-label={`Step ${i + 1} action`} placeholder="Action" rows={2} className={area} value={s.action} onChange={(e) => set(i, { action: e.target.value })} />
                  <textarea aria-label={`Step ${i + 1} test data`} placeholder="Test data" rows={2} className={area} value={s.data} onChange={(e) => set(i, { data: e.target.value })} />
                  <textarea aria-label={`Step ${i + 1} expected result`} placeholder="Expected result" rows={2} className={area} value={s.expected} onChange={(e) => set(i, { expected: e.target.value })} />
                </div>
              </li>
            ))}
          </ol>
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Button type="button" variant="secondary" onClick={() => setDraft((d) => [...(d ?? []), blank])}>
              <Plus className="size-4" aria-hidden /> Add step
            </Button>
            <Button type="submit" disabled={save.isPending}>
              Save steps
            </Button>
            <Button type="button" variant="secondary" onClick={() => setDraft(null)}>
              Cancel
            </Button>
            <ErrorText error={save.error} />
          </div>
        </form>
      ) : list.length === 0 ? (
        <p className="rounded-lg border border-dashed border-slate-300 p-4 text-sm text-slate-500">No steps yet.{canEdit && ' Add the steps a tester follows, with test data and the expected result of each.'}</p>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-slate-200 bg-white">
          <table className="w-full text-sm">
            <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
              <tr>
                <th className="w-10 px-3 py-2 font-semibold">#</th>
                <th className="px-3 py-2 font-semibold">Action</th>
                <th className="px-3 py-2 font-semibold">Test data</th>
                <th className="px-3 py-2 font-semibold">Expected result</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 align-top">
              {list.map((s, i) => (
                <tr key={i}>
                  <td className="px-3 py-2 text-slate-400">{i + 1}</td>
                  <td className="px-3 py-2 whitespace-pre-wrap">{s.action}</td>
                  <td className="px-3 py-2 font-mono text-xs whitespace-pre-wrap text-slate-600">{s.data}</td>
                  <td className="px-3 py-2 whitespace-pre-wrap">{s.expected}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  )
}

function when(iso: string | null | undefined): string {
  return iso ? new Date(iso).toLocaleString('sv-SE', { dateStyle: 'short', timeStyle: 'short' }) : ''
}

/** A test case's results in every cycle, latest first. */
export function TestHistory({ itemKey }: { itemKey: string }) {
  const runs = useQuery(testRunsQuery(itemKey))
  const list = runs.data ?? []
  return (
    <Panel title="Executions">
      {list.length === 0 ? (
        <p className="text-sm text-slate-500">Not in any test cycle yet. Add it to a cycle to run it.</p>
      ) : (
        <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
          {list.map((r) => (
            <li key={r.id} className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm">
              <TestStatusBadge status={r.status} className="w-24 text-center" />
              <ItemKeyLink r={r.cycle} />
              <span className="min-w-40 flex-1 truncate">{r.cycle.title}</span>
              {r.environment && <span className="text-xs text-slate-500">{r.environment}</span>}
              {r.defects.map((d) => (
                <ItemKeyLink key={d.key} r={d} className="text-red-600" />
              ))}
              <span className="text-xs text-slate-500">{r.executedBy ? `${r.executedBy.displayName} · ${when(r.executedAt)}` : 'not run'}</span>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

/** On a story, requirement or other item: the test cases that test it, with their latest results. */
export function TestCoverage({ itemKey }: { itemKey: string }) {
  const cov = useQuery(testCoverageQuery(itemKey))
  const list = cov.data ?? []
  if (list.length === 0) return null
  const counts: Partial<Record<TestStatus, number>> = {}
  for (const c of list) {
    const s = c.lastRun?.status ?? 'not_executed'
    counts[s] = (counts[s] ?? 0) + 1
  }
  return (
    <Panel title="Test coverage">
      <TestProgress counts={counts} total={list.length} className="mb-2" />
      <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
        {list.map((c) => (
          <li key={c.key} className="flex items-center gap-2 px-3 py-2 text-sm">
            <TypeIcon color={c.typeColor} name="" />
            <ItemKeyLink r={c} />
            <span className="min-w-0 flex-1 truncate">{c.title}</span>
            {c.lastRun && <span className="text-xs text-slate-500">{c.lastRun.cycleKey}</span>}
            <TestStatusBadge status={c.lastRun?.status ?? 'not_executed'} />
          </li>
        ))}
      </ul>
    </Panel>
  )
}

/** The test cases of a test cycle with their results, to add cases and execute them. */
export function CycleExecution({ itemKey, spaceKey, canEdit }: { itemKey: string; spaceKey: string; canEdit: boolean }) {
  const runs = useQuery(testRunsQuery(itemKey))
  const [open, setOpen] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const list = runs.data ?? []
  const counts: Partial<Record<TestStatus, number>> = {}
  for (const r of list) counts[r.status] = (counts[r.status] ?? 0) + 1
  return (
    <Panel
      title="Test executions"
      action={
        canEdit && (
          <Button variant="secondary" onClick={() => setAdding(true)}>
            <ListPlus className="size-4" aria-hidden /> Add test cases
          </Button>
        )
      }
    >
      {adding && <AddCases itemKey={itemKey} spaceKey={spaceKey} inCycle={list.map((r) => r.case.key)} onDone={() => setAdding(false)} />}
      <div className="mb-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-600">
        <TestProgress counts={counts} total={list.length} className="w-full" />
        {testStatuses.map((s) => (
          <span key={s} className="flex items-center gap-1">
            <span className={clsx('size-2 rounded-full', testStatusBar[s])} aria-hidden />
            {testStatusLabel[s]} {counts[s] ?? 0}
          </span>
        ))}
      </div>
      {list.length === 0 ? (
        <p className="rounded-lg border border-dashed border-slate-300 p-4 text-sm text-slate-500">No test cases in this cycle yet.</p>
      ) : (
        <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
          {list.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                aria-expanded={open === r.id}
                onClick={() => setOpen(open === r.id ? null : r.id)}
                className="flex w-full flex-wrap items-center gap-2 px-3 py-2 text-left text-sm hover:bg-slate-50"
              >
                {open === r.id ? <ChevronDown className="size-4 text-slate-400" aria-hidden /> : <ChevronRight className="size-4 text-slate-400" aria-hidden />}
                <span className="font-mono text-xs whitespace-nowrap text-slate-500">{r.case.key}</span>
                <span className="min-w-0 flex-1 truncate">{r.case.title}</span>
                {r.folder && <span className="hidden text-xs text-slate-400 sm:inline">{r.folder}</span>}
                {r.defects.length > 0 && (
                  <span className="flex items-center gap-0.5 text-xs text-red-600">
                    <Bug className="size-3.5" aria-hidden /> {r.defects.length}
                  </span>
                )}
                {r.assignee && <Avatar user={r.assignee} />}
                <TestStatusBadge status={r.status} className="w-24 text-center" />
              </button>
              {open === r.id && <TestPlayer key={r.updatedAt} run={r} canEdit={canEdit} />}
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

/** Pick test cases from the library, by folder and text, to add to a cycle. */
function AddCases({ itemKey, spaceKey, inCycle, onDone }: { itemKey: string; spaceKey: string; inCycle: string[]; onDone: () => void }) {
  const qc = useQueryClient()
  const cases = useQuery(testCasesQuery(spaceKey))
  const [folder, setFolder] = useState('')
  const [q, setQ] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const all = (cases.data ?? []).filter((c) => !inCycle.includes(c.key) && c.statusName !== 'Deprecated')
  const shown = all.filter((c) => inFolder(c.folder, folder) && (q === '' || `${c.key} ${c.title}`.toLowerCase().includes(q.toLowerCase())))
  const folders = flatten(folderTree(all))
  const add = useMutation({
    mutationFn: () => api(`/items/${itemKey}/test-runs`, { method: 'POST', body: JSON.stringify({ cases: picked }) }),
    onSuccess: () => {
      testsChanged(qc)
      onDone()
    },
  })
  const allPicked = shown.length > 0 && shown.every((c) => picked.includes(c.key))
  return (
    <div className="mb-3 rounded-lg border border-brand-200 bg-brand-50/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <Select aria-label="Folder" value={folder} onChange={(e) => setFolder(e.target.value)} className="w-48">
          <option value="">All folders</option>
          {folders.map((f) => (
            <option key={f.path} value={f.path}>
              {'  '.repeat(f.path.split('/').length - 1)}
              {f.name} ({f.count})
            </option>
          ))}
        </Select>
        <Input aria-label="Filter test cases" placeholder="Filter" value={q} onChange={(e) => setQ(e.target.value)} className="w-48" />
        <label className="flex items-center gap-1.5 text-sm">
          <input
            type="checkbox"
            checked={allPicked}
            onChange={() => setPicked(allPicked ? picked.filter((k) => !shown.some((c) => c.key === k)) : [...new Set([...picked, ...shown.map((c) => c.key)])])}
          />
          Select all shown
        </label>
        <span className="ml-auto flex gap-2">
          <Button disabled={picked.length === 0 || add.isPending} onClick={() => add.mutate()}>
            Add {picked.length || ''}
          </Button>
          <Button variant="secondary" onClick={onDone}>
            Cancel
          </Button>
        </span>
      </div>
      <ErrorText error={add.error} />
      <ul className="mt-2 max-h-64 divide-y divide-slate-100 overflow-y-auto rounded-md border border-slate-200 bg-white">
        {shown.map((c) => (
          <li key={c.key}>
            <label className="flex items-center gap-2 px-3 py-1.5 text-sm">
              <input type="checkbox" checked={picked.includes(c.key)} onChange={(e) => setPicked(e.target.checked ? [...picked, c.key] : picked.filter((k) => k !== c.key))} />
              <span className="font-mono text-xs text-slate-500">{c.key}</span>
              <span className="min-w-0 flex-1 truncate">{c.title}</span>
              <span className="text-xs text-slate-400">{c.folder}</span>
              <StatusPill name={c.statusName} category={c.statusCategory} />
            </label>
          </li>
        ))}
        {shown.length === 0 && <li className="px-3 py-2 text-sm text-slate-400">{cases.isPending ? 'Loading…' : 'No test cases to add.'}</li>}
      </ul>
    </div>
  )
}

function flatten(fs: Folder[]): Folder[] {
  return fs.flatMap((f) => [f, ...flatten(f.children)])
}

const stepButtons: { status: TestStatus; label: string; className: string }[] = [
  { status: 'pass', label: 'Pass', className: 'border-green-300 text-green-700 data-[on=true]:bg-green-600 data-[on=true]:text-white' },
  { status: 'fail', label: 'Fail', className: 'border-red-300 text-red-700 data-[on=true]:bg-red-600 data-[on=true]:text-white' },
  { status: 'blocked', label: 'Blocked', className: 'border-amber-300 text-amber-700 data-[on=true]:bg-amber-500 data-[on=true]:text-white' },
]

/** Executes one test case in a cycle: a result and actual result per step, the overall result, environment, comment and defects. */
export function TestPlayer({ run, canEdit }: { run: TestRun; canEdit: boolean }) {
  const qc = useQueryClient()
  const [steps, setSteps] = useState(run.steps.map((s) => ({ status: s.status, actual: s.actual })))
  const [status, setStatus] = useState<TestStatus | ''>('')
  const [comment, setComment] = useState(run.comment)
  const [environment, setEnvironment] = useState(run.environment)
  const [defectKey, setDefectKey] = useState('')
  const derived = steps.length > 0 ? deriveStatus(steps) : run.status
  const result = status || derived
  const dirty =
    status !== '' || comment !== run.comment || environment !== run.environment || steps.some((s, i) => s.status !== run.steps[i].status || s.actual !== run.steps[i].actual)
  const save = useMutation({
    mutationFn: () => api<TestRun>(`/test-runs/${run.id}`, { method: 'PATCH', body: JSON.stringify({ steps, status: result, comment, environment }) }),
    onSuccess: () => testsChanged(qc),
  })
  const defect = useMutation({
    mutationFn: (body: { key?: string; title?: string }) => api<TestRun>(`/test-runs/${run.id}/defects`, { method: 'POST', body: JSON.stringify(body) }),
    onSuccess: () => {
      setDefectKey('')
      testsChanged(qc)
    },
  })
  const unlink = useMutation({
    mutationFn: (key: string) => api<TestRun>(`/test-runs/${run.id}/defects/${key}`, { method: 'DELETE' }),
    onSuccess: () => testsChanged(qc),
  })
  const remove = useMutation({
    mutationFn: () => api(`/test-runs/${run.id}`, { method: 'DELETE' }),
    onSuccess: () => testsChanged(qc),
  })
  const setStep = (i: number, patch: Partial<{ status: TestStatus; actual: string }>) => setSteps((ss) => ss.map((s, j) => (j === i ? { ...s, ...patch } : s)))

  return (
    <div className="border-t border-slate-100 bg-slate-50/60 px-3 py-3 sm:px-8">
      <div className="mb-3 flex flex-wrap items-center gap-2 text-sm">
        <Link to="/spaces/$key/items/$itemKey" params={{ key: run.case.key.split('-')[0], itemKey: run.case.key }} className="font-medium text-brand-700 hover:underline">
          Open {run.case.key}
        </Link>
        <PriorityIcon priority={run.casePriority as 'medium'} />
        <span className="text-xs text-slate-500">{run.executedBy ? `Last run by ${run.executedBy.displayName} · ${when(run.executedAt)}` : 'Not run yet'}</span>
        {canEdit && steps.length > 0 && (
          <Button variant="secondary" className="ml-auto" onClick={() => setSteps((ss) => ss.map((s) => ({ ...s, status: 'pass' })))}>
            <Play className="size-4" aria-hidden /> Pass all steps
          </Button>
        )}
      </div>
      {run.steps.length === 0 ? (
        <p className="text-sm text-slate-500">This test case has no steps. Record the result below.</p>
      ) : (
        <ol className="space-y-2">
          {run.steps.map((s, i) => (
            <li key={i} className={clsx('rounded-lg border bg-white p-2 text-sm', steps[i].status === 'fail' ? 'border-red-200' : steps[i].status === 'pass' ? 'border-green-200' : 'border-slate-200')}>
              <div className="grid gap-2 sm:grid-cols-[1.5rem_1.2fr_0.8fr_1.2fr]">
                <span className="font-semibold text-slate-400">{i + 1}</span>
                <div className="whitespace-pre-wrap">{s.action}</div>
                <div className="font-mono text-xs whitespace-pre-wrap text-slate-600">{s.data}</div>
                <div className="whitespace-pre-wrap text-slate-700">
                  <span className="text-xs text-slate-400">Expected: </span>
                  {s.expected}
                </div>
              </div>
              <div className="mt-2 flex flex-wrap items-center gap-2 sm:pl-10">
                {stepButtons.map((b) => (
                  <button
                    key={b.status}
                    type="button"
                    disabled={!canEdit}
                    data-on={steps[i].status === b.status}
                    aria-pressed={steps[i].status === b.status}
                    onClick={() => setStep(i, { status: steps[i].status === b.status ? 'not_executed' : b.status })}
                    className={clsx('rounded border px-2 py-0.5 text-xs font-semibold disabled:opacity-60', b.className)}
                  >
                    {b.label}
                  </button>
                ))}
                <Input
                  aria-label={`Step ${i + 1} actual result`}
                  placeholder="Actual result"
                  disabled={!canEdit}
                  value={steps[i].actual}
                  onChange={(e) => setStep(i, { actual: e.target.value })}
                  className="min-w-40 flex-1 py-0.5"
                />
              </div>
            </li>
          ))}
        </ol>
      )}
      <div className="mt-3 grid gap-2 sm:grid-cols-[12rem_1fr]">
        <Select aria-label="Result" disabled={!canEdit} value={status} onChange={(e) => setStatus(e.target.value as TestStatus | '')}>
          <option value="">{steps.length ? `From steps: ${testStatusLabel[derived]}` : testStatusLabel[run.status]}</option>
          {testStatuses.map((s) => (
            <option key={s} value={s}>
              {testStatusLabel[s]}
            </option>
          ))}
        </Select>
        <Input aria-label="Environment" placeholder="Environment, such as Staging or Chrome 131" disabled={!canEdit} value={environment} onChange={(e) => setEnvironment(e.target.value)} />
        <textarea aria-label="Comment" placeholder="Comment" disabled={!canEdit} rows={2} className={clsx(area, 'sm:col-span-2')} value={comment} onChange={(e) => setComment(e.target.value)} />
      </div>
      {canEdit && (
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Button disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
            Save result: {testStatusLabel[result]}
          </Button>
          <Button variant="danger" className="ml-auto" onClick={() => remove.mutate()}>
            <Trash2 className="size-4" aria-hidden /> Remove from cycle
          </Button>
        </div>
      )}
      <ErrorText error={save.error ?? defect.error ?? unlink.error ?? remove.error} />
      <div className="mt-3">
        <h3 className="mb-1 text-xs font-semibold text-slate-500 uppercase">Defects</h3>
        <ul className="space-y-1">
          {run.defects.map((d) => (
            <li key={d.key} className="flex items-center gap-2 text-sm">
              <TypeIcon color={d.typeColor} name={d.typeName} />
              <ItemKeyLink r={d} />
              <span className="min-w-0 flex-1 truncate">{d.title}</span>
              <StatusPill name={d.statusName} category={d.statusCategory} />
              {canEdit && (
                <button type="button" aria-label={`Remove defect ${d.key}`} className="text-slate-400 hover:text-red-600" onClick={() => unlink.mutate(d.key)}>
                  <X className="size-4" />
                </button>
              )}
            </li>
          ))}
          {run.defects.length === 0 && <li className="text-sm text-slate-400">None.</li>}
        </ul>
        {canEdit && (
          <form
            className="mt-2 flex flex-wrap gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              if (defectKey.trim()) defect.mutate({ key: defectKey.trim().toUpperCase() })
            }}
          >
            <Button type="button" variant="secondary" disabled={defect.isPending || dirty} title={dirty ? 'Save the result first' : undefined} onClick={() => defect.mutate({})}>
              <Bug className="size-4" aria-hidden /> Raise bug
            </Button>
            <Input aria-label="Existing defect key" placeholder="or link e.g. APP-42" value={defectKey} onChange={(e) => setDefectKey(e.target.value)} className="w-44" />
            <Button type="submit" variant="secondary" disabled={!defectKey.trim()}>
              Link
            </Button>
          </form>
        )}
      </div>
    </div>
  )
}
