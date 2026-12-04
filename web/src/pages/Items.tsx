import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, HelpCircle, Plus, Search } from 'lucide-react'
import { type FormEvent, useMemo, useState } from 'react'
import { Avatar, CreateItem, PriorityIcon, StatusPill, TypeIcon, UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Item, type Priority, type UserRef } from '../lib/api'
import { currentOrder, itemsQuery, itemTypesQuery, priorities, withOrder, workflowsQuery } from '../lib/items'
import { ExportLinks } from '../components/ExportLinks'
import { SavedViews } from '../components/SavedViews'

const columns: { label: string; field?: string; className?: string }[] = [
  { label: 'Type', field: 'type', className: 'w-12' },
  { label: 'Key', field: 'key', className: 'w-24' },
  { label: 'Title', field: 'title', className: 'min-w-80' },
  { label: 'Status', field: 'status', className: 'w-36' },
  { label: 'Assignee', field: 'assignee', className: 'w-44' },
  { label: 'Priority', field: 'priority', className: 'w-28' },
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

export function Items({ spaceKey, q, canCreate, isAdmin = false }: { spaceKey: string; q: string; canCreate: boolean; isAdmin?: boolean }) {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const [draft, setDraft] = useState(q)
  const [creating, setCreating] = useState(false)
  const [help, setHelp] = useState(false)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const items = useQuery(itemsQuery(spaceKey, q))
  const types = useQuery({ ...itemTypesQuery(spaceKey), enabled: canCreate })
  const workflows = useQuery({ ...workflowsQuery(spaceKey), enabled: canCreate })
  const order = currentOrder(q)
  const statusesByType = useMemo(() => {
    const wf = new Map(workflows.data?.map((w) => [w.id, w.statuses.map((s) => s.name)]))
    return new Map(types.data?.map((t) => [t.id, wf.get(t.workflowId) ?? []]))
  }, [types.data, workflows.data])
  const allStatuses = useMemo(() => [...new Set(workflows.data?.flatMap((w) => w.statuses.map((s) => s.name)))], [workflows.data])
  const list = items.data?.items ?? []
  const allSelected = list.length > 0 && list.every((it) => selected.has(it.key))
  const toggle = (key: string) => {
    const next = new Set(selected)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    setSelected(next)
  }
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'items'] })
  }
  const inline = useMutation({
    mutationFn: ({ item, change }: { item: Item; change: { priority?: Priority; status?: string } }) =>
      change.status
        ? api(`/items/${item.key}/transition`, { method: 'POST', body: JSON.stringify({ status: change.status }) })
        : api(`/items/${item.key}`, { method: 'PATCH', body: JSON.stringify({ priority: change.priority, baseVersion: item.version }) }),
    onSettled: refresh,
  })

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
      <div className="mt-3">
        <SavedViews
          spaceKey={spaceKey}
          kind="list"
          current={{ query: q, config: {} }}
          canShare={canCreate}
          isAdmin={isAdmin}
          onApply={(v) => setQuery(v.query)}
        />
      </div>
      <div className="mt-2">
        <ErrorText error={items.error ?? inline.error} />
      </div>
      {canCreate && selected.size > 0 && (
        <BulkBar
          spaceKey={spaceKey}
          keys={[...selected]}
          statuses={allStatuses}
          onDone={() => {
            setSelected(new Set())
            refresh()
          }}
          onClear={() => setSelected(new Set())}
        />
      )}

      <div className="mt-3 overflow-x-auto rounded-lg border border-slate-200 bg-white">
        <table className="w-full text-left text-sm">
          <thead className="border-b border-slate-200 bg-slate-50 text-xs font-semibold text-slate-500 uppercase">
            <tr>
              {canCreate && (
                <th className="w-8 px-3 py-2">
                  <input
                    type="checkbox"
                    aria-label="Select all items"
                    checked={allSelected}
                    onChange={() => setSelected(allSelected ? new Set() : new Set(list.map((it) => it.key)))}
                  />
                </th>
              )}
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
              <tr key={it.id} className={clsx('border-t border-slate-100 hover:bg-slate-50', selected.has(it.key) && 'bg-brand-50/60')}>
                {canCreate && (
                  <td className="px-3 py-2">
                    <input type="checkbox" aria-label={`Select ${it.key}`} checked={selected.has(it.key)} onChange={() => toggle(it.key)} />
                  </td>
                )}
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
                  {canCreate && statusesByType.get(it.typeId)?.length ? (
                    <Select
                      aria-label={`Status of ${it.key}`}
                      value={it.statusName}
                      onChange={(e) => inline.mutate({ item: it, change: { status: e.target.value } })}
                      className="py-0.5 text-xs"
                    >
                      {statusesByType.get(it.typeId)!.map((name) => (
                        <option key={name}>{name}</option>
                      ))}
                    </Select>
                  ) : (
                    <StatusPill name={it.statusName} category={it.statusCategory} />
                  )}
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
                  {canCreate ? (
                    <span className="flex items-center gap-1">
                      <Select
                        aria-label={`Priority of ${it.key}`}
                        value={it.priority}
                        onChange={(e) => inline.mutate({ item: it, change: { priority: e.target.value as Priority } })}
                        className="py-0.5 text-xs"
                      >
                        {priorities.map((p) => (
                          <option key={p}>{p}</option>
                        ))}
                      </Select>
                    </span>
                  ) : (
                    <PriorityIcon priority={it.priority} />
                  )}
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

/** Changes all selected items at once. */
function BulkBar({ spaceKey, keys, statuses, onDone, onClear }: { spaceKey: string; keys: string[]; statuses: string[]; onDone: () => void; onClear: () => void }) {
  const [assignee, setAssignee] = useState<UserRef | null | undefined>(undefined)
  const [priority, setPriority] = useState('')
  const [status, setStatus] = useState('')
  const [labelsAdd, setLabelsAdd] = useState('')
  const [labelsRemove, setLabelsRemove] = useState('')
  const split = (s: string) =>
    s
      .split(',')
      .map((x) => x.trim())
      .filter(Boolean)
  const apply = useMutation({
    mutationFn: () => {
      const patch: Record<string, unknown> = {}
      if (assignee !== undefined) patch.assigneeId = assignee?.id ?? null
      if (priority) patch.priority = priority
      return api<{ updated: number }>(`/spaces/${spaceKey}/items/bulk`, {
        method: 'POST',
        body: JSON.stringify({ keys, patch, status, labelsAdd: split(labelsAdd), labelsRemove: split(labelsRemove) }),
      })
    },
    onSuccess: onDone,
  })
  const nothing = assignee === undefined && !priority && !status && !labelsAdd.trim() && !labelsRemove.trim()
  return (
    <div role="region" aria-label="Bulk edit" className="mt-3 flex flex-wrap items-end gap-3 rounded-lg border border-brand-100 bg-brand-50 p-3 text-sm">
      <p className="self-center font-medium">{keys.length} selected</p>
      <div className="w-48">
        <span className="block text-xs font-medium text-slate-600">Assignee</span>
        {assignee === undefined ? (
          <span className="flex gap-2">
            <UserPicker value={null} onChange={(u) => setAssignee(u)} label="bulk assignee" emptyText="Keep" />
            <button type="button" className="text-xs text-slate-500 hover:underline" onClick={() => setAssignee(null)}>
              Unassign
            </button>
          </span>
        ) : (
          <span className="flex items-center gap-2">
            {assignee ? assignee.displayName : 'Unassigned'}
            <button type="button" className="text-xs text-slate-500 hover:underline" onClick={() => setAssignee(undefined)}>
              Keep
            </button>
          </span>
        )}
      </div>
      <label>
        <span className="block text-xs font-medium text-slate-600">Priority</span>
        <Select value={priority} onChange={(e) => setPriority(e.target.value)} aria-label="Bulk priority">
          <option value="">Keep</option>
          {priorities.map((p) => (
            <option key={p}>{p}</option>
          ))}
        </Select>
      </label>
      <label>
        <span className="block text-xs font-medium text-slate-600">Status</span>
        <Select value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Bulk status">
          <option value="">Keep</option>
          {statuses.map((s) => (
            <option key={s}>{s}</option>
          ))}
        </Select>
      </label>
      <label>
        <span className="block text-xs font-medium text-slate-600">Add labels</span>
        <Input value={labelsAdd} onChange={(e) => setLabelsAdd(e.target.value)} placeholder="gdpr, nis2" className="w-32" aria-label="Add labels" />
      </label>
      <label>
        <span className="block text-xs font-medium text-slate-600">Remove labels</span>
        <Input value={labelsRemove} onChange={(e) => setLabelsRemove(e.target.value)} className="w-32" aria-label="Remove labels" />
      </label>
      <Button type="button" disabled={nothing || apply.isPending} onClick={() => apply.mutate()}>
        Apply to {keys.length}
      </Button>
      <Button type="button" variant="secondary" onClick={onClear}>
        Clear selection
      </Button>
      <div className="w-full">
        <ErrorText error={apply.error} />
      </div>
    </div>
  )
}
