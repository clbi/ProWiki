import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { Folder as FolderIcon, FolderOpen, Plus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { CreateItem, PriorityIcon, StatusPill, TypeIcon } from '../components/ItemBits'
import { TestProgress, TestStatusBadge } from '../components/TestBits'
import { Button, Input } from '../components/ui'
import type { Priority } from '../lib/api'
import { folderTree, inFolder, progress, testCasesQuery, testCyclesQuery, traceability, type Folder, type TestCycle, type TestStatus } from '../lib/tests'

export type TestsView = 'cases' | 'cycles' | 'traceability'

const tabs: [TestsView, string][] = [
  ['cases', 'Test cases'],
  ['cycles', 'Test cycles'],
  ['traceability', 'Traceability'],
]

/** Test management: the test case library in folders, test cycles with their progress, and traceability to what the tests cover. */
export function Tests({ spaceKey, view }: { spaceKey: string; view: TestsView }) {
  return (
    <div>
      <h1 className="text-2xl font-semibold tracking-tight">Tests</h1>
      <nav aria-label="Test views" className="mt-3 flex gap-1 border-b border-slate-200 text-sm">
        {tabs.map(([v, label]) => (
          <Link
            key={v}
            to="/spaces/$key/tests"
            params={{ key: spaceKey }}
            search={{ view: v === 'cases' ? undefined : v }}
            className={clsx('-mb-px border-b-2 px-3 py-2', view === v ? 'border-brand-600 font-medium text-brand-700' : 'border-transparent text-slate-600 hover:text-slate-900')}
          >
            {label}
          </Link>
        ))}
      </nav>
      <div className="mt-4">
        {view === 'cases' && <CaseLibrary spaceKey={spaceKey} />}
        {view === 'cycles' && <Cycles spaceKey={spaceKey} />}
        {view === 'traceability' && <Traceability spaceKey={spaceKey} />}
      </div>
    </div>
  )
}

function FolderTree({ folders, active, onPick, depth = 0 }: { folders: Folder[]; active: string; onPick: (p: string) => void; depth?: number }) {
  return (
    <ul>
      {folders.map((f) => {
        const open = active === f.path || active.startsWith(f.path + '/')
        const Icon = open ? FolderOpen : FolderIcon
        return (
          <li key={f.path}>
            <button
              type="button"
              onClick={() => onPick(f.path)}
              style={{ paddingLeft: `${0.5 + depth * 0.9}rem` }}
              className={clsx('flex w-full items-center gap-1.5 rounded-md py-1 pr-2 text-left text-sm', active === f.path ? 'bg-brand-50 font-medium text-brand-700' : 'text-slate-700 hover:bg-slate-50')}
            >
              <Icon className="size-4 shrink-0 text-slate-400" aria-hidden />
              <span className="min-w-0 flex-1 truncate">{f.name}</span>
              <span className="text-xs text-slate-400">{f.count}</span>
            </button>
            {open && f.children.length > 0 && <FolderTree folders={f.children} active={active} onPick={onPick} depth={depth + 1} />}
          </li>
        )
      })}
    </ul>
  )
}

function CaseLibrary({ spaceKey }: { spaceKey: string }) {
  const cases = useQuery(testCasesQuery(spaceKey))
  const [folder, setFolder] = useState('')
  const [q, setQ] = useState('')
  const [adding, setAdding] = useState(false)
  const all = useMemo(() => cases.data ?? [], [cases.data])
  const tree = useMemo(() => folderTree(all), [all])
  const shown = all.filter((c) => inFolder(c.folder, folder) && (q === '' || `${c.key} ${c.title} ${c.labels.join(' ')}`.toLowerCase().includes(q.toLowerCase())))
  const approved = all.filter((c) => c.statusName === 'Approved').length
  const covering = all.filter((c) => c.covers.length > 0).length

  return (
    <div className="flex flex-col gap-4 lg:flex-row">
      <aside className="shrink-0 lg:w-56">
        <h2 className="mb-1 px-2 text-xs font-semibold text-slate-500 uppercase">Folders</h2>
        <button
          type="button"
          onClick={() => setFolder('')}
          className={clsx('flex w-full items-center gap-1.5 rounded-md px-2 py-1 text-left text-sm', folder === '' ? 'bg-brand-50 font-medium text-brand-700' : 'text-slate-700 hover:bg-slate-50')}
        >
          <FolderOpen className="size-4 text-slate-400" aria-hidden />
          <span className="flex-1">All test cases</span>
          <span className="text-xs text-slate-400">{all.length}</span>
        </button>
        <FolderTree folders={tree} active={folder} onPick={setFolder} />
      </aside>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-3">
          <p className="text-sm text-slate-600">
            {all.length} test cases · {approved} approved · {covering} linked to what they test
          </p>
          <Input aria-label="Filter test cases" placeholder="Filter" value={q} onChange={(e) => setQ(e.target.value)} className="ml-auto w-48" />
          <Button onClick={() => setAdding(true)}>
            <Plus className="size-4" aria-hidden /> New test case
          </Button>
        </div>
        {adding && (
          <div className="mt-3">
            <CreateItem spaceKey={spaceKey} defaultType="test-case" onDone={() => setAdding(false)} />
          </div>
        )}
        <div className="mt-3 overflow-x-auto">
          <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
            <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
              <tr>
                <th className="min-w-72 px-3 py-2 font-semibold">Test case</th>
                <th className="px-3 py-2 font-semibold">Folder</th>
                <th className="px-3 py-2 font-semibold">Steps</th>
                <th className="px-3 py-2 font-semibold">Tests</th>
                <th className="px-3 py-2 font-semibold">Status</th>
                <th className="px-3 py-2 font-semibold">Last result</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100">
              {shown.map((c) => (
                <tr key={c.key}>
                  <td className="px-3 py-2">
                    <div className="flex items-center gap-2">
                      <PriorityIcon priority={c.priority as Priority} />
                      <span className="font-mono text-xs whitespace-nowrap text-slate-500">{c.key}</span>
                      <Link
                        to="/spaces/$key/items/$itemKey"
                        params={{ key: spaceKey, itemKey: c.key }}
                        className={clsx('font-medium hover:text-brand-600 hover:underline', c.statusName === 'Deprecated' ? 'text-slate-400 line-through' : 'text-slate-800')}
                      >
                        {c.title}
                      </Link>
                    </div>
                  </td>
                  <td className="px-3 py-2 text-xs whitespace-nowrap text-slate-500">{c.folder}</td>
                  <td className="px-3 py-2 text-slate-600">{c.steps}</td>
                  <td className="px-3 py-2">
                    <div className="flex flex-wrap gap-1">
                      {c.covers.map((r) => (
                        <Link
                          key={r.key}
                          to="/spaces/$key/items/$itemKey"
                          params={{ key: r.key.split('-')[0], itemKey: r.key }}
                          title={r.title}
                          className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs whitespace-nowrap text-slate-600 hover:bg-slate-200"
                        >
                          {r.key}
                        </Link>
                      ))}
                    </div>
                  </td>
                  <td className="px-3 py-2">
                    <StatusPill name={c.statusName} category={c.statusCategory} />
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    <TestStatusBadge status={c.lastRun?.status ?? 'not_executed'} />
                    {c.lastRun && <span className="ml-1.5 font-mono text-xs text-slate-400">{c.lastRun.cycleKey}</span>}
                  </td>
                </tr>
              ))}
              {shown.length === 0 && (
                <tr>
                  <td colSpan={6} className="px-3 py-6 text-center text-slate-500">
                    {cases.isPending ? 'Loading…' : all.length === 0 ? 'No test cases yet. Create one, then add its steps.' : 'No test cases match.'}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  )
}

function CycleCard({ c, spaceKey }: { c: TestCycle; spaceKey: string }) {
  const p = progress(c.counts, c.total)
  return (
    <li className="rounded-lg border border-slate-200 bg-white p-3">
      <div className="flex flex-wrap items-center gap-2">
        <TypeIcon color={c.typeColor} name={c.typeName} />
        <span className="font-mono text-xs text-slate-500">{c.key}</span>
        <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: c.key }} className="font-medium text-slate-800 hover:text-brand-600 hover:underline">
          {c.title}
        </Link>
        <StatusPill name={c.statusName} category={c.statusCategory} />
        <span className="ml-auto text-xs text-slate-500">
          {[c.environment, c.version && `v${c.version}`, c.startDate && c.dueDate ? `${c.startDate} – ${c.dueDate}` : c.dueDate, c.assignee?.displayName].filter(Boolean).join(' · ')}
        </span>
      </div>
      <TestProgress counts={c.counts} total={c.total} className="mt-2" />
      <p className="mt-1 text-xs text-slate-600">
        {c.total} test cases · {p.executed}% executed · {p.passed}% passed
        {(['fail', 'blocked'] as TestStatus[]).map((s) =>
          c.counts[s] ? (
            <span key={s} className={clsx('ml-2 font-medium', s === 'fail' ? 'text-red-700' : 'text-amber-700')}>
              {c.counts[s]} {s === 'fail' ? 'failed' : 'blocked'}
            </span>
          ) : null,
        )}
      </p>
    </li>
  )
}

function Cycles({ spaceKey }: { spaceKey: string }) {
  const cycles = useQuery(testCyclesQuery(spaceKey))
  const [adding, setAdding] = useState<'' | 'test-cycle' | 'test-plan'>('')
  const list = cycles.data ?? []
  const plans = new Map<string, { title: string; cycles: TestCycle[] }>()
  for (const c of list) {
    const k = c.plan?.key ?? ''
    const g = plans.get(k) ?? { title: c.plan?.title ?? 'Not in a plan', cycles: [] }
    g.cycles.push(c)
    plans.set(k, g)
  }
  const groups = [...plans.entries()].sort(([a], [b]) => (a === '' ? 1 : b === '' ? -1 : b.localeCompare(a, undefined, { numeric: true })))
  return (
    <div>
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-sm text-slate-600">{list.filter((c) => c.statusCategory !== 'done').length} open test cycles. Open a cycle to add test cases and run them.</p>
        <span className="ml-auto flex gap-2">
          <Button variant="secondary" onClick={() => setAdding('test-plan')}>
            <Plus className="size-4" aria-hidden /> New test plan
          </Button>
          <Button onClick={() => setAdding('test-cycle')}>
            <Plus className="size-4" aria-hidden /> New test cycle
          </Button>
        </span>
      </div>
      {adding && (
        <div className="mt-3">
          <CreateItem key={adding} spaceKey={spaceKey} defaultType={adding} onDone={() => setAdding('')} />
        </div>
      )}
      {groups.map(([key, g]) => {
        const counts: Record<string, number> = {}
        let total = 0
        for (const c of g.cycles) {
          total += c.total
          for (const [s, n] of Object.entries(c.counts)) counts[s] = (counts[s] ?? 0) + n
        }
        const p = progress(counts, total)
        return (
          <section key={key || 'none'} className="mt-5">
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <h2 className="text-sm font-semibold text-slate-700">
                {key && (
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: key }} className="mr-1.5 font-mono text-xs text-slate-500 hover:underline">
                    {key}
                  </Link>
                )}
                {g.title}
              </h2>
              {key && (
                <span className="text-xs text-slate-500">
                  {g.cycles.length} cycles · {p.executed}% executed · {p.passed}% passed
                </span>
              )}
            </div>
            <ul className="space-y-2">
              {g.cycles.map((c) => (
                <CycleCard key={c.key} c={c} spaceKey={spaceKey} />
              ))}
            </ul>
          </section>
        )
      })}
      {list.length === 0 && <p className="mt-4 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">{cycles.isPending ? 'Loading…' : 'No test cycles yet.'}</p>}
    </div>
  )
}

function Traceability({ spaceKey }: { spaceKey: string }) {
  const cases = useQuery(testCasesQuery(spaceKey))
  const all = useMemo(() => cases.data ?? [], [cases.data])
  const rows = useMemo(() => traceability(all), [all])
  const uncovered = all.filter((c) => c.covers.length === 0 && c.statusName !== 'Deprecated')
  return (
    <div>
      <p className="text-sm text-slate-600">
        {rows.length} items tested · {rows.filter((r) => r.status === 'fail').length} with failing tests · {rows.filter((r) => r.status === 'untested').length} not run yet. Link a test case to what it tests with
        &ldquo;tests&rdquo;.
      </p>
      <div className="mt-3 overflow-x-auto">
        <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
          <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
            <tr>
              <th className="min-w-56 px-3 py-2 font-semibold">Tested item</th>
              <th className="px-3 py-2 font-semibold">Result</th>
              <th className="px-3 py-2 font-semibold">Test cases</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 align-top">
            {rows.map((r) => (
              <tr key={r.item.key}>
                <td className="px-3 py-2">
                  <div className="flex items-center gap-2">
                    <TypeIcon color={r.item.typeColor} name={r.item.typeName} />
                    <Link to="/spaces/$key/items/$itemKey" params={{ key: r.item.key.split('-')[0], itemKey: r.item.key }} className="font-mono text-xs text-slate-500 hover:underline">
                      {r.item.key}
                    </Link>
                    <span>{r.item.title}</span>
                  </div>
                </td>
                <td className="px-3 py-2">{r.status === 'untested' ? <span className="text-xs text-slate-500">Not run</span> : <TestStatusBadge status={r.status} />}</td>
                <td className="px-3 py-2">
                  <ul className="space-y-1">
                    {r.cases.map((c) => (
                      <li key={c.key} className="flex items-center gap-2">
                        <TestStatusBadge status={c.lastRun?.status ?? 'not_executed'} className="w-24 text-center" />
                        <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: c.key }} className="font-mono text-xs text-slate-500 hover:underline">
                          {c.key}
                        </Link>
                        <span className="truncate">{c.title}</span>
                      </li>
                    ))}
                  </ul>
                </td>
              </tr>
            ))}
            {rows.length === 0 && (
              <tr>
                <td colSpan={3} className="px-3 py-6 text-center text-slate-500">
                  {cases.isPending ? 'Loading…' : 'No test case is linked to what it tests yet.'}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
      {uncovered.length > 0 && (
        <p className="mt-3 text-sm text-amber-800">
          {uncovered.length} test {uncovered.length === 1 ? 'case is' : 'cases are'} not linked to anything they test:{' '}
          {uncovered.slice(0, 10).map((c, i) => (
            <span key={c.key}>
              {i > 0 && ', '}
              <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: c.key }} className="font-mono hover:underline">
                {c.key}
              </Link>
            </span>
          ))}
          {uncovered.length > 10 && ' …'}
        </p>
      )}
    </div>
  )
}
