import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, HelpCircle, Plus, Search } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Avatar, CreateItem, PriorityIcon, StatusPill, TypeIcon } from '../components/ItemBits'
import { Button, ErrorText, Input } from '../components/ui'
import { currentOrder, itemsQuery, withOrder } from '../lib/items'
import { ExportLinks } from '../components/ExportLinks'

const columns: { label: string; field?: string; className?: string }[] = [
  { label: 'Type', field: 'type', className: 'w-12' },
  { label: 'Key', field: 'key', className: 'w-24' },
  { label: 'Title', field: 'title', className: 'min-w-80' },
  { label: 'Status', field: 'status', className: 'w-36' },
  { label: 'Assignee', field: 'assignee', className: 'w-44' },
  { label: 'Priority', field: 'priority', className: 'w-20' },
  { label: 'Due', field: 'due', className: 'w-28' },
  { label: 'Updated', field: 'updated', className: 'w-28' },
]

const queryExamples = [
  'assignee = me() AND category != done',
  'type = story AND status = "In progress"',
  'due < +7d AND category != done ORDER BY due',
  'label IN (gdpr, nis2) OR text ~ "breach"',
  'priority >= high ORDER BY priority DESC',
]

export function Items({ spaceKey, q, canCreate }: { spaceKey: string; q: string; canCreate: boolean }) {
  const navigate = useNavigate()
  const [draft, setDraft] = useState(q)
  const [creating, setCreating] = useState(false)
  const [help, setHelp] = useState(false)
  const items = useQuery(itemsQuery(spaceKey, q))
  const order = currentOrder(q)

  const setQuery = (next: string) => {
    setDraft(next)
    navigate({ to: '/spaces/$key/items', params: { key: spaceKey }, search: { q: next || undefined } })
  }
  function submit(e: FormEvent) {
    e.preventDefault()
    setQuery(draft.trim())
  }
  function sortBy(field: string) {
    const desc = order?.field === field ? !order.desc : field === 'updated' || field === 'priority'
    setQuery(withOrder(q, field, desc))
  }

  return (
    <div>
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-2xl font-semibold tracking-tight">Items</h1>
        <div className="flex items-center gap-2">
          <ExportLinks path="/exports/items" params={{ space: spaceKey, q }} />
          {canCreate && (
            <Button onClick={() => setCreating(true)}>
              <Plus className="size-4" aria-hidden /> Create item
            </Button>
          )}
        </div>
      </div>
      {creating && (
        <div className="mt-4">
          <CreateItem spaceKey={spaceKey} onDone={() => setCreating(false)} />
        </div>
      )}
      <form onSubmit={submit} className="mt-4 flex gap-2">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-slate-400" aria-hidden />
          <Input
            aria-label="Query"
            className="w-full pl-8 font-mono"
            placeholder='e.g. type = story AND status != done ORDER BY priority DESC'
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
          />
        </div>
        <Button type="submit" variant="secondary">
          Search
        </Button>
        <Button type="button" variant="secondary" aria-label="Query help" aria-expanded={help} onClick={() => setHelp(!help)}>
          <HelpCircle className="size-4" aria-hidden />
        </Button>
      </form>
      {help && <QueryHelp onPick={setQuery} />}
      <div className="mt-2">
        <ErrorText error={items.error} />
      </div>

      <div className="mt-3 overflow-x-auto rounded-lg border border-slate-200 bg-white">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-slate-200 bg-slate-50 text-xs font-semibold text-slate-500 uppercase">
            <tr>
              {columns.map((c) => (
                <th key={c.label} className={clsx('px-3 py-2', c.className)}>
                  {c.field ? (
                    <button type="button" className="inline-flex items-center gap-1 uppercase hover:text-slate-800" onClick={() => sortBy(c.field!)}>
                      {c.label}
                      {order?.field === c.field &&
                        (order.desc ? <ArrowDown className="size-3" aria-label="descending" /> : <ArrowUp className="size-3" aria-label="ascending" />)}
                    </button>
                  ) : (
                    c.label
                  )}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {items.data?.items.map((it) => (
              <tr key={it.id} className="border-t border-slate-100 hover:bg-slate-50">
                <td className="px-3 py-2">
                  <TypeIcon color={it.typeColor} name={it.typeName} />
                </td>
                <td className="px-3 py-2 font-mono text-xs whitespace-nowrap text-slate-500">
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: it.key }} className="hover:text-brand-700 hover:underline">
                    {it.key}
                  </Link>
                </td>
                <td className="px-3 py-2">
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: it.key }} className="font-medium hover:text-brand-700">
                    {it.title}
                  </Link>
                  {it.labels.length > 0 && (
                    <span className="ml-2 inline-flex gap-1">
                      {it.labels.map((l) => (
                        <span key={l} className="rounded bg-slate-100 px-1.5 text-xs text-slate-600">
                          {l}
                        </span>
                      ))}
                    </span>
                  )}
                </td>
                <td className="px-3 py-2">
                  <StatusPill name={it.statusName} category={it.statusCategory} />
                </td>
                <td className="px-3 py-2">
                  {it.assignee ? (
                    <span className="flex items-center gap-2">
                      <Avatar user={it.assignee} />
                      <span className="max-w-36 truncate whitespace-nowrap">{it.assignee.displayName}</span>
                    </span>
                  ) : (
                    <span className="text-slate-400">Unassigned</span>
                  )}
                </td>
                <td className="px-3 py-2">
                  <PriorityIcon priority={it.priority} />
                </td>
                <td className="px-3 py-2 whitespace-nowrap">{it.dueDate ?? ''}</td>
                <td className="px-3 py-2 whitespace-nowrap text-slate-500">{new Date(it.updatedAt).toLocaleDateString()}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {items.data && items.data.items.length === 0 && <p className="p-6 text-center text-sm text-slate-500">No items match.</p>}
      </div>
      {items.data?.truncated && <p className="mt-2 text-sm text-slate-500">Showing the first {items.data.items.length} items. Narrow the query to see the rest.</p>}
    </div>
  )
}

function QueryHelp({ onPick }: { onPick: (q: string) => void }) {
  return (
    <div className="mt-2 rounded-lg border border-slate-200 bg-white p-4 text-sm text-slate-700">
      <p>
        Combine conditions with <code>AND</code>, <code>OR</code>, <code>NOT</code> and parentheses. Operators: <code>=</code> <code>!=</code>{' '}
        <code>&lt;</code> <code>&gt;</code> <code>~</code> (contains) <code>IN (…)</code> <code>IS EMPTY</code>. Fields: key, type, status, category,
        assignee, reporter, priority, label, title, text, due, start, created, updated, resolved, estimate, parent and custom field keys. Dates take
        2026-12-31, today() or offsets like -7d and +2w.
      </p>
      <ul className="mt-2 space-y-1">
        {queryExamples.map((ex) => (
          <li key={ex}>
            <button type="button" className="font-mono text-brand-700 hover:underline" onClick={() => onPick(ex)}>
              {ex}
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}
