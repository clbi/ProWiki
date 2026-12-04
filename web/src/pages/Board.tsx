import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { Plus } from 'lucide-react'
import { type DragEvent, Fragment, useMemo, useState } from 'react'
import { Avatar, CreateItem, PriorityIcon, TypeIcon } from '../components/ItemBits'
import { ErrorText, Select } from '../components/ui'
import { api, type Item, type ItemView } from '../lib/api'
import { type BoardColumn, boardColumns, categoryLabel, groupByColumn, itemsQuery, itemTypesQuery, workflowsQuery } from '../lib/items'
import { useMe } from '../lib/session'
import { SavedViews } from '../components/SavedViews'
import { type BoardConfig, boardConfig } from '../lib/views'

type Lanes = BoardConfig['lanes']

/** What changes when a card is dropped into another swimlane. */
type Reassign = { assigneeId?: string | null; parent?: string | null; label: string }

type Drop = { col: number; lane: string; index: number }

export function Board({ spaceKey, canEdit, isAdmin = false }: { spaceKey: string; canEdit: boolean; isAdmin?: boolean }) {
  const me = useMe()
  const qc = useQueryClient()
  const types = useQuery(itemTypesQuery(spaceKey))
  const workflows = useQuery(workflowsQuery(spaceKey))
  const [typeFilter, setTypeFilter] = useState('')
  const [mine, setMine] = useState(false)
  const [recentDone, setRecentDone] = useState(true)
  const [lanes, setLanes] = useState<Lanes>('none')
  const [dragging, setDragging] = useState<Item | null>(null)
  const [drop, setDrop] = useState<Drop | null>(null)
  const [adding, setAdding] = useState<number | null>(null)
  const [error, setError] = useState<unknown>(null)

  const q = [
    typeFilter && `type = ${typeFilter}`,
    mine && 'assignee = me()',
    recentDone && '(category != done OR resolved >= -14d)',
  ]
    .filter(Boolean)
    .join(' AND ')
  const listQuery = itemsQuery(spaceKey, q, 1000)
  const items = useQuery(listQuery)

  const typeWorkflow = useMemo(() => new Map(types.data?.map((t) => [t.id, t.workflowId])), [types.data])
  const columns = useMemo(() => {
    const used = new Set(types.data?.filter((t) => !typeFilter || t.key === typeFilter).map((t) => t.workflowId))
    return boardColumns(workflows.data?.filter((w) => used.has(w.id)) ?? [])
  }, [types.data, workflows.data, typeFilter])

  const laneList = useMemo(() => {
    const all = items.data?.items ?? []
    if (lanes === 'none') return [{ key: '', label: '', items: all }]
    const map = new Map<string, { key: string; label: string; items: Item[] }>()
    for (const it of all) {
      const key = lanes === 'assignee' ? (it.assignee?.id ?? '') : (it.parentKey ?? '')
      const label = lanes === 'assignee' ? (it.assignee?.displayName ?? 'Unassigned') : it.parentKey ? `${it.parentKey} ${it.parentTitle}` : 'No parent'
      if (!map.has(key)) map.set(key, { key, label, items: [] })
      map.get(key)!.items.push(it)
    }
    return [...map.values()].sort((a, b) => (a.key === '' ? 1 : b.key === '' ? -1 : a.label.localeCompare(b.label)))
  }, [items.data, lanes])

  const totals = useMemo(() => groupByColumn(columns, items.data?.items ?? []).map((l) => l.length), [columns, items.data])

  const move = useMutation({
    mutationFn: async (v: { item: Item; status: string; after?: string; before?: string; reassign?: Reassign }) => {
      if (v.reassign) {
        const { label: _, ...patch } = v.reassign
        await api(`/items/${v.item.key}`, { method: 'PATCH', body: JSON.stringify(patch) })
      }
      return api<ItemView>(`/items/${v.item.key}/transition`, {
        method: 'POST',
        body: JSON.stringify({ status: v.status === v.item.statusId ? '' : v.status, after: v.after ?? '', before: v.before ?? '' }),
      })
    },
    onMutate: async (v) => {
      setError(null)
      await qc.cancelQueries({ queryKey: listQuery.queryKey })
      const prev = qc.getQueryData(listQuery.queryKey)
      qc.setQueryData(listQuery.queryKey, (old) => {
        if (!old) return old
        const rankOf = (id?: string) => old.items.find((i) => i.id === id)?.rank
        const lo = rankOf(v.after)
        const hi = rankOf(v.before)
        const rank = lo !== undefined && hi !== undefined ? (lo + hi) / 2 : lo !== undefined ? lo + 1 : hi !== undefined ? hi - 1 : v.item.rank
        const moved = (i: Item): Item => {
          const next = { ...i, statusId: v.status, rank }
          const r = v.reassign
          if (r && 'assigneeId' in r) next.assignee = r.assigneeId ? { id: r.assigneeId, displayName: r.label, email: '' } : null
          if (r && 'parent' in r) next.parentKey = r.parent ?? null
          return next
        }
        return { ...old, items: old.items.map((i) => (i.id === v.item.id ? moved(i) : i)) }
      })
      return { prev }
    },
    onError: (err, _v, ctx) => {
      setError(err)
      if (ctx?.prev) qc.setQueryData(listQuery.queryKey, ctx.prev)
    },
    onSettled: (data) => {
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'items'] })
      if (data) qc.setQueryData(['items', data.item.key], data)
    },
  })

  function onDragOver(e: DragEvent, col: number, lane: string, index: number) {
    if (!dragging) return
    e.preventDefault()
    e.stopPropagation()
    if (drop?.col !== col || drop.lane !== lane || drop.index !== index) setDrop({ col, lane, index })
  }

  function onDrop(e: DragEvent, column: BoardColumn, cards: Item[]) {
    e.preventDefault()
    const item = dragging
    const target = drop
    setDragging(null)
    setDrop(null)
    if (!item || !target) return
    const wf = typeWorkflow.get(item.typeId)
    const status = wf ? column.statusByWorkflow[wf] : undefined
    if (!status) {
      setError(new Error(`${item.typeName} items have no "${column.name}" status.`))
      return
    }
    const others = cards.filter((c) => c.id !== item.id)
    const idx = Math.min(target.index - cards.slice(0, target.index).filter((c) => c.id === item.id).length, others.length)
    const after = others[idx - 1]?.id
    const before = others[idx]?.id
    const reassign = laneChange(item, target.lane)
    if (!reassign && status === item.statusId && cards[target.index]?.id === item.id) return
    move.mutate({ item, status, after, before, reassign })
  }

  function laneChange(item: Item, lane: string): Reassign | undefined {
    const label = laneList.find((l) => l.key === lane)?.label ?? ''
    if (lanes === 'assignee' && (item.assignee?.id ?? '') !== lane) return { assigneeId: lane || null, label }
    if (lanes === 'parent' && (item.parentKey ?? '') !== lane) return { parent: lane || null, label }
    return undefined
  }

  function applyConfig(c: BoardConfig) {
    setTypeFilter(c.typeFilter)
    setLanes(c.lanes)
    setMine(c.mine)
    setRecentDone(c.recentDone)
  }

  if (!types.data || !workflows.data) return null

  return (
    <div className="flex h-full flex-col">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="mr-auto text-2xl font-semibold tracking-tight">Board</h1>
        <Select aria-label="Filter by type" value={typeFilter} onChange={(e) => setTypeFilter(e.target.value)} className="w-40">
          <option value="">All types</option>
          {types.data.map((t) => (
            <option key={t.key} value={t.key}>
              {t.name}
            </option>
          ))}
        </Select>
        <Select aria-label="Swimlanes" title="Drag a card to another lane to reassign it" value={lanes} onChange={(e) => setLanes(e.target.value as Lanes)} className="w-44">
          <option value="none">No swimlanes</option>
          <option value="assignee">Lanes by assignee</option>
          <option value="parent">Lanes by parent</option>
        </Select>
        <label className="flex items-center gap-1.5 text-sm">
          <input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} /> Only mine
        </label>
        <label className="flex items-center gap-1.5 text-sm">
          <input type="checkbox" checked={recentDone} onChange={(e) => setRecentDone(e.target.checked)} /> Hide done after 14 days
        </label>
      </div>
      <div className="mt-3">
        <SavedViews
          spaceKey={spaceKey}
          kind="board"
          current={{ query: q, config: { typeFilter, lanes, mine, recentDone } }}
          canShare={canEdit}
          isAdmin={isAdmin}
          onApply={(v) => applyConfig(boardConfig(v.config))}
        />
      </div>
      <div className="mt-2">
        <ErrorText error={error ?? items.error} />
      </div>

      <div className="mt-3 overflow-x-auto pb-4">
        <div className="grid min-w-max gap-3" style={{ gridTemplateColumns: `repeat(${columns.length}, minmax(15rem, 1fr))` }}>
          {columns.map((c, i) => {
            const over = c.wipLimit !== null && totals[i] > c.wipLimit
            return (
              <div key={c.name} className={clsx('flex items-center justify-between rounded-t-lg px-3 py-2 text-xs font-semibold uppercase', over ? 'bg-red-100 text-red-800' : 'bg-slate-200/70 text-slate-600')}>
                <span title={categoryLabel[c.category]}>
                  {c.name} <span className="font-normal">{totals[i]}{c.wipLimit !== null && ` / ${c.wipLimit}`}</span>
                </span>
                {canEdit && (
                  <button type="button" aria-label={`Add item to ${c.name}`} className="rounded p-0.5 hover:bg-white/60" onClick={() => setAdding(i)}>
                    <Plus className="size-4" />
                  </button>
                )}
              </div>
            )
          })}
          {laneList.map((lane) => {
            const grouped = groupByColumn(columns, lane.items)
            return (
              <Fragment key={lane.key}>
                {lanes !== 'none' && (
                  <div className="col-span-full mt-2 flex items-center gap-2 text-sm font-semibold text-slate-700">
                    {lane.label} <span className="font-normal text-slate-500">{lane.items.length}</span>
                  </div>
                )}
                {columns.map((c, ci) => {
                  const cards = grouped[ci]
                  const active = drop?.col === ci && drop.lane === lane.key
                  return (
                    <div
                      key={c.name}
                      data-testid={`column-${c.name}`}
                      className={clsx('min-h-24 space-y-2 rounded-b-lg p-2', active ? 'bg-brand-50 ring-2 ring-brand-200' : 'bg-slate-100')}
                      onDragOver={(e) => onDragOver(e, ci, lane.key, cards.length)}
                      onDrop={(e) => onDrop(e, c, cards)}
                    >
                      {adding === ci && lane === laneList[0] && (
                        <CreateItem
                          spaceKey={spaceKey}
                          status={c.name}
                          onDone={() => setAdding(null)}
                          onCreated={() => setAdding(null)}
                        />
                      )}
                      {cards.map((it, idx) => (
                        <div key={it.id} onDragOver={(e) => onDragOver(e, ci, lane.key, idx + (isLowerHalf(e) ? 1 : 0))}>
                          {active && drop.index === idx && <DropMarker />}
                          <Card item={it} spaceKey={spaceKey} draggable={canEdit} mine={it.assignee?.id === me.user.id} onDragStart={() => setDragging(it)} onDragEnd={() => { setDragging(null); setDrop(null) }} />
                        </div>
                      ))}
                      {active && drop.index === cards.length && <DropMarker />}
                    </div>
                  )
                })}
              </Fragment>
            )
          })}
        </div>
      </div>
    </div>
  )
}

function isLowerHalf(e: DragEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  return e.clientY > r.top + r.height / 2
}

function DropMarker() {
  return <div className="h-1 rounded bg-brand-500" />
}

function Card({
  item,
  spaceKey,
  draggable,
  mine,
  onDragStart,
  onDragEnd,
}: {
  item: Item
  spaceKey: string
  draggable: boolean
  mine: boolean
  onDragStart: () => void
  onDragEnd: () => void
}) {
  return (
    <div
      draggable={draggable}
      onDragStart={(e) => {
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', item.key)
        onDragStart()
      }}
      onDragEnd={onDragEnd}
      data-testid={`card-${item.key}`}
      className={clsx('rounded-md border bg-white p-2.5 text-sm shadow-sm', draggable && 'cursor-grab active:cursor-grabbing', mine ? 'border-brand-200' : 'border-slate-200')}
    >
      <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: item.key }} className="font-medium text-slate-900 hover:text-brand-700" draggable={false}>
        {item.title}
      </Link>
      {item.parentKey && <div className="mt-1 truncate text-xs text-slate-500">{item.parentTitle}</div>}
      {item.labels.length > 0 && (
        <div className="mt-1.5 flex flex-wrap gap-1">
          {item.labels.map((l) => (
            <span key={l} className="rounded bg-slate-100 px-1.5 text-xs text-slate-600">
              {l}
            </span>
          ))}
        </div>
      )}
      <div className="mt-2 flex items-center gap-1.5">
        <TypeIcon color={item.typeColor} name={item.typeName} />
        <span className="font-mono text-xs text-slate-500">{item.key}</span>
        <PriorityIcon priority={item.priority} />
        {item.dueDate && <span className="text-xs text-slate-500">due {item.dueDate}</span>}
        <span className="ml-auto">
          <Avatar user={item.assignee} />
        </span>
      </div>
    </div>
  )
}
