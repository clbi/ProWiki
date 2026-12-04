import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { CalendarPlus, ChevronDown, ChevronRight } from 'lucide-react'
import { type KeyboardEvent, type PointerEvent as ReactPointerEvent, useLayoutEffect, useRef, useState } from 'react'
import { TypeIcon } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Item } from '../lib/api'
import { typeColorClass } from '../lib/items'
import { spacesQuery } from '../lib/spaces'
import {
  addDays,
  byStart,
  daysBetween,
  dependencyPath,
  type DragMode,
  dragSpan,
  type GroupBy,
  groupItems,
  pxPerDay,
  rangeOf,
  type Span,
  spanOf,
  spanPatch,
  ticks,
  timelineQuery,
  withOpenOnly,
  type Zoom,
} from '../lib/timeline'

const ROW = 34
const LABEL = 300
const HEADER = 48

const isoToday = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

export type TimelineSearch = { space: string; q: string; group: GroupBy; zoom: Zoom; all: boolean }

type Props = TimelineSearch & { /** Shown inside a space, which fixes the space filter. */ inSpace?: boolean }

type Row = { kind: 'group'; key: string; label: string; header: Item | null; count: number; span: Span | null } | { kind: 'item'; item: Item }

type Drag = { id: string; mode: DragMode; x0: number; span: Span; days: number }

/** Timeline: items as bars by start and due date, with dependencies and milestones (G-10). */
export function Timeline({ space, q, group, zoom, all, inSpace }: Props) {
  const navigate = useNavigate()
  const qc = useQueryClient()
  const spaces = useQuery({ ...spacesQuery, enabled: !inSpace })
  const query = withOpenOnly(q, !all)
  const tl = useQuery(timelineQuery(space, query))
  const [draft, setDraft] = useState(q)
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set())
  const [drag, setDrag] = useState<Drag | null>(null)
  const [overrides, setOverrides] = useState<Record<string, Span>>({})
  const scroller = useRef<HTMLDivElement>(null)
  const today = isoToday()
  const go = (p: Partial<TimelineSearch>) => {
    const n = { space, q, group, zoom, all, ...p }
    const search = { q: n.q || undefined, group: n.group === 'parent' ? undefined : n.group, zoom: n.zoom === 'months' ? undefined : n.zoom, all: n.all || undefined }
    if (inSpace) navigate({ to: '/spaces/$key/timeline', params: { key: space }, search })
    else navigate({ to: '/timeline', search: { ...search, space: n.space || undefined } })
  }

  const save = useMutation({
    mutationFn: ({ item, span }: { item: Item; span: Span }) =>
      api(`/items/${item.key}`, { method: 'PATCH', body: JSON.stringify(spanPatch(item, span, milestones.has(item.typeId))) }),
    onSettled: async (_d, _e, { item }) => {
      await qc.invalidateQueries({ queryKey: ['timeline'] })
      setOverrides((o) => Object.fromEntries(Object.entries(o).filter(([id]) => id !== item.id)))
    },
  })

  const data = tl.data
  const milestones = new Set(data?.milestoneTypes ?? [])
  const editable = new Set(data?.editableSpaces ?? [])
  const items = data?.items ?? []
  const spanFor = (it: Item): Span | null => {
    if (drag?.id === it.id) return dragSpan(drag.span, drag.mode, drag.days)
    return overrides[it.id] ?? spanOf(it)
  }
  const scheduled = items.filter((i) => spanOf(i))
  const unscheduled = items.filter((i) => !spanOf(i))
  const range = rangeOf(scheduled.map((i) => spanOf(i)!), today)
  const ppd = pxPerDay[zoom]
  const totalDays = daysBetween(range.start, range.end) + 1
  const width = Math.round(totalDays * ppd)
  const x = (d: string) => daysBetween(range.start, d) * ppd
  const head = ticks(range, zoom)

  // Rows: group headers, then their items by start date.
  const groups = groupItems(scheduled, group)
  const rows: Row[] = []
  for (const g of groups) {
    if (group !== 'none') {
      const spans = [g.header, ...g.items].filter((i): i is Item => !!i).map((i) => spanFor(i)).filter((s): s is Span => !!s)
      const span = spans.length ? { start: spans.map((s) => s.start).sort()[0], end: spans.map((s) => s.end).sort().at(-1)! } : null
      rows.push({ kind: 'group', key: g.key, label: g.label, header: g.header, count: g.items.length, span })
    }
    if (!collapsed.has(g.key)) for (const it of [...g.items].sort(byStart)) rows.push({ kind: 'item', item: it })
  }
  const rowOf = new Map<string, number>()
  rows.forEach((r, i) => {
    if (r.kind === 'item') rowOf.set(r.item.id, i)
    else if (r.header) rowOf.set(r.header.id, i)
  })

  // Start scrolled to just before today.
  const scrolledFor = useRef('')
  useLayoutEffect(() => {
    if (!scroller.current || scrolledFor.current === zoom || !data) return
    scroller.current.scrollLeft = Math.max(0, x(today) - 160)
    scrolledFor.current = zoom
  })

  function onPointerDown(e: ReactPointerEvent, it: Item, mode: DragMode) {
    if (!editable.has(it.spaceId) || e.button !== 0) return
    const span = spanFor(it)
    if (!span) return
    e.preventDefault()
    e.stopPropagation()
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
    setDrag({ id: it.id, mode, x0: e.clientX, span, days: 0 })
  }
  function onPointerMove(e: ReactPointerEvent) {
    if (!drag) return
    const days = Math.round((e.clientX - drag.x0) / ppd)
    if (days !== drag.days) setDrag({ ...drag, days })
  }
  function onPointerUp(it: Item) {
    if (!drag) return
    const span = dragSpan(drag.span, drag.mode, drag.days)
    setDrag(null)
    if (drag.days === 0) return
    setOverrides((o) => ({ ...o, [it.id]: span }))
    save.mutate({ item: it, span })
  }
  function nudge(it: Item, days: number) {
    const span = spanFor(it)
    if (!span || !editable.has(it.spaceId)) return
    const next = dragSpan(span, 'move', days)
    setOverrides((o) => ({ ...o, [it.id]: next }))
    save.mutate({ item: it, span: next })
  }

  function bar(it: Item, summary = false) {
    const span = spanFor(it)
    if (!span) return null
    const left = x(span.start)
    const w = Math.max(ppd, (daysBetween(span.start, span.end) + 1) * ppd)
    const canDrag = editable.has(it.spaceId)
    const done = it.statusCategory === 'done'
    const tip = `${it.key} ${it.title}\n${span.start === span.end ? span.end : `${span.start} to ${span.end}`}${canDrag ? '\nDrag to reschedule, arrow keys move a day' : ''}`
    const keys = (e: KeyboardEvent) => {
      if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
        e.preventDefault()
        nudge(it, (e.key === 'ArrowLeft' ? -1 : 1) * (e.shiftKey ? 7 : 1))
      }
    }
    const handlers = {
      onPointerMove,
      onPointerUp: () => onPointerUp(it),
      onPointerCancel: () => setDrag(null),
    }
    if (milestones.has(it.typeId)) {
      const cx = x(span.end) + ppd / 2
      return (
        <div className="absolute inset-y-0 flex items-center" style={{ left: cx - 8 }}>
          <div
            role="button"
            tabIndex={canDrag ? 0 : -1}
            aria-label={`${it.key} ${it.title}, ${span.end}`}
            title={tip}
            onPointerDown={(e) => onPointerDown(e, it, 'move')}
            onKeyDown={keys}
            {...handlers}
            className={clsx('size-4 rotate-45 rounded-[3px] border-2 border-white shadow ring-1 ring-slate-300', typeColorClass[it.typeColor] ?? 'bg-slate-600', canDrag && 'cursor-grab', done && 'opacity-50')}
          />
          <span className="ml-2 whitespace-nowrap text-xs font-medium text-slate-700">
            {it.title} <span className="font-normal text-slate-500">{span.end}</span>
          </span>
        </div>
      )
    }
    const inside = w >= 140 && !summary
    return (
      <div className="absolute inset-y-0 flex items-center" style={{ left }}>
        <div
          role="button"
          tabIndex={canDrag ? 0 : -1}
          aria-label={`${it.key} ${it.title}, ${span.start} to ${span.end}`}
          title={tip}
          onPointerDown={(e) => onPointerDown(e, it, 'move')}
          onKeyDown={keys}
          {...handlers}
          style={{ width: w }}
          className={clsx(
            'group relative flex items-center overflow-hidden rounded text-xs text-white shadow-sm',
            summary ? 'h-3 bg-slate-700' : clsx('h-6', typeColorClass[it.typeColor] ?? 'bg-slate-500'),
            done && 'opacity-50',
            canDrag && (drag?.id === it.id ? 'cursor-grabbing ring-2 ring-brand-300' : 'cursor-grab'),
          )}
        >
          {canDrag && !summary && (
            <>
              <span
                aria-hidden
                className="absolute inset-y-0 left-0 w-2 cursor-ew-resize opacity-0 group-hover:bg-black/20 group-hover:opacity-100"
                onPointerDown={(e) => onPointerDown(e, it, 'start')}
                {...handlers}
              />
              <span
                aria-hidden
                className="absolute inset-y-0 right-0 w-2 cursor-ew-resize opacity-0 group-hover:bg-black/20 group-hover:opacity-100"
                onPointerDown={(e) => onPointerDown(e, it, 'end')}
                {...handlers}
              />
            </>
          )}
          {inside && <span className="pointer-events-none truncate px-2 font-medium">{it.title}</span>}
        </div>
        {!inside && !summary && <span className="ml-2 whitespace-nowrap text-xs text-slate-600">{it.title}</span>}
      </div>
    )
  }

  const deps = (data?.links ?? []).flatMap((l) => {
    const a = items.find((i) => i.id === l.from)
    const b = items.find((i) => i.id === l.to)
    const ra = rowOf.get(l.from)
    const rb = rowOf.get(l.to)
    const sa = a && spanFor(a)
    const sb = b && spanFor(b)
    if (!a || !b || ra === undefined || rb === undefined || !sa || !sb) return []
    const x1 = x(sa.end) + ppd
    const x2 = x(sb.start)
    return [{ id: l.id, d: dependencyPath(x1, ra * ROW + ROW / 2, x2, rb * ROW + ROW / 2), late: sa.end >= sb.start, label: `${a.key} blocks ${b.key}` }]
  })

  return (
    <div className="mx-auto max-w-[1600px]">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Timeline</h1>
        <form
          className="flex min-w-72 flex-1 gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            go({ q: draft.trim() })
          }}
        >
          <Input aria-label="Filter" value={draft} onChange={(e) => setDraft(e.target.value)} placeholder="Filter, such as type = epic OR label = gdpr" className="min-w-0 flex-1 font-mono text-xs" />
          <Button type="submit" variant="secondary">
            Apply
          </Button>
        </form>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-3 text-sm">
        {!inSpace && (
          <Select aria-label="Space" value={space} onChange={(e) => go({ space: e.target.value })} className="w-48 py-1">
            <option value="">All spaces</option>
            {(spaces.data?.spaces ?? []).map((s) => (
              <option key={s.key} value={s.key}>
                {s.name}
              </option>
            ))}
          </Select>
        )}
        <label className="flex items-center gap-2">
          <span className="text-slate-500">Group by</span>
          <Select aria-label="Group by" value={group} onChange={(e) => go({ group: e.target.value as GroupBy })} className="py-1">
            <option value="parent">Parent</option>
            <option value="space">Space</option>
            <option value="assignee">Assignee</option>
            <option value="type">Type</option>
            <option value="none">Nothing</option>
          </Select>
        </label>
        <div role="radiogroup" aria-label="Zoom" className="flex overflow-hidden rounded-md border border-slate-300">
          {(['weeks', 'months', 'quarters'] as const).map((z) => (
            <button
              key={z}
              type="button"
              role="radio"
              aria-checked={zoom === z}
              onClick={() => go({ zoom: z })}
              className={clsx('px-3 py-1 capitalize', zoom === z ? 'bg-brand-600 text-white' : 'bg-white text-slate-700 hover:bg-slate-50')}
            >
              {z}
            </button>
          ))}
        </div>
        <label className="flex items-center gap-2">
          <input type="checkbox" checked={all} onChange={(e) => go({ all: e.target.checked })} />
          Show done
        </label>
        <span className="ml-auto flex items-center gap-4 text-xs text-slate-500">
          <span className="flex items-center gap-1.5">
            <span className="size-2.5 rotate-45 rounded-[2px] bg-slate-600" /> Milestone
          </span>
          <span className="flex items-center gap-1.5">
            <span className="h-0.5 w-4 bg-slate-400" /> Blocks
          </span>
          <span className="flex items-center gap-1.5">
            <span className="h-0.5 w-4 bg-red-500" /> Blocks, but overlaps
          </span>
        </span>
      </div>
      <ErrorText error={tl.error ?? save.error} />
      {data?.truncated && <p className="mt-2 text-xs text-amber-700">Showing the first {items.length} items. Narrow the filter to see the rest.</p>}
      {data && scheduled.length === 0 && (
        <p className="mt-6 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">
          No items with dates match. Give items a start or due date, or schedule them from the list below.
        </p>
      )}
      {scheduled.length > 0 && (
        <div ref={scroller} className="relative mt-4 max-h-[calc(100vh-15rem)] overflow-auto rounded-lg border border-slate-200 bg-white">
          <div style={{ width: LABEL + width }} className="relative">
            {/* Header */}
            <div className="sticky top-0 z-20 flex border-b border-slate-200 bg-white" style={{ height: HEADER }}>
              <div className="sticky left-0 z-30 flex shrink-0 items-end border-r border-slate-200 bg-white px-3 pb-1.5 text-xs font-medium text-slate-500" style={{ width: LABEL }}>
                {items.length} items
              </div>
              <div className="relative" style={{ width }}>
                <div className="flex h-1/2 border-b border-slate-100">
                  {head.top.map((t) => (
                    <div key={t.start} style={{ width: t.days * ppd }} className="shrink-0 truncate border-l border-slate-200 px-1.5 text-xs font-semibold leading-6 text-slate-700">
                      {t.label}
                    </div>
                  ))}
                </div>
                <div className="flex h-1/2">
                  {head.bottom.map((t) => (
                    <div key={t.start} style={{ width: t.days * ppd }} className="shrink-0 truncate border-l border-slate-100 px-1 text-[11px] leading-6 text-slate-500">
                      {t.days * ppd > 14 ? t.label : ''}
                    </div>
                  ))}
                </div>
              </div>
            </div>
            {/* Grid lines and today */}
            <div className="pointer-events-none absolute bottom-0 z-0" style={{ left: LABEL, top: HEADER, width }}>
              {(head.bottom.length ? head.bottom : head.top).map((t) => (
                <div key={t.start} className="absolute inset-y-0 border-l border-slate-100" style={{ left: x(t.start) }} />
              ))}
              {today >= range.start && today <= range.end && (
                <div className="absolute inset-y-0 border-l-2 border-amber-400" style={{ left: x(today) + ppd / 2 }} title="Today" />
              )}
            </div>
            {/* Rows */}
            <div className="relative">
              {rows.map((r, i) =>
                r.kind === 'group' ? (
                  <div key={'g' + r.key + i} className="flex bg-slate-50/80" style={{ height: ROW }}>
                    <div className="sticky left-0 z-10 flex shrink-0 items-center gap-1 border-r border-slate-200 bg-slate-50 px-2 text-sm font-semibold" style={{ width: LABEL }}>
                      <button
                        type="button"
                        aria-label={collapsed.has(r.key) ? `Expand ${r.label}` : `Collapse ${r.label}`}
                        aria-expanded={!collapsed.has(r.key)}
                        className="rounded p-0.5 text-slate-500 hover:bg-slate-200"
                        onClick={() => setCollapsed((c) => (c.has(r.key) ? new Set([...c].filter((k) => k !== r.key)) : new Set([...c, r.key])))}
                      >
                        {collapsed.has(r.key) ? <ChevronRight className="size-4" /> : <ChevronDown className="size-4" />}
                      </button>
                      {r.header ? (
                        <Link to="/spaces/$key/items/$itemKey" params={{ key: r.header.spaceKey, itemKey: r.header.key }} className="flex min-w-0 items-center gap-1.5 hover:underline">
                          <TypeIcon color={r.header.typeColor} name={r.header.typeName} />
                          <span className="font-mono text-xs text-slate-500">{r.header.key}</span>
                          <span className="truncate">{r.header.title}</span>
                        </Link>
                      ) : (
                        <span className="truncate">{r.label}</span>
                      )}
                      <span className="ml-auto pl-2 text-xs font-normal text-slate-400">{r.count}</span>
                    </div>
                    <div className="relative" style={{ width }}>
                      {r.header && spanOf(r.header)
                        ? bar(r.header, true)
                        : r.span && (
                            <div className="absolute inset-y-0 flex items-center" style={{ left: x(r.span.start) }}>
                              <div className="h-1.5 rounded-full bg-slate-300" style={{ width: (daysBetween(r.span.start, r.span.end) + 1) * ppd }} />
                            </div>
                          )}
                    </div>
                  </div>
                ) : (
                  <div key={r.item.id} className="flex hover:bg-brand-50/40" style={{ height: ROW }}>
                    <div className="sticky left-0 z-10 flex shrink-0 items-center gap-1.5 border-r border-slate-200 bg-white px-3 text-sm" style={{ width: LABEL }}>
                      <span className={clsx(group !== 'none' && 'pl-4')} />
                      <TypeIcon color={r.item.typeColor} name={r.item.typeName} />
                      <Link
                        to="/spaces/$key/items/$itemKey"
                        params={{ key: r.item.spaceKey, itemKey: r.item.key }}
                        className={clsx('flex min-w-0 items-center gap-1.5 hover:underline', r.item.statusCategory === 'done' && 'text-slate-400 line-through')}
                      >
                        <span className="font-mono text-xs text-slate-500">{r.item.key}</span>
                        <span className="truncate">{r.item.title}</span>
                      </Link>
                    </div>
                    <div className="relative" style={{ width }}>
                      {bar(r.item)}
                    </div>
                  </div>
                ),
              )}
              <svg className="pointer-events-none absolute top-0 z-[5] overflow-visible" style={{ left: LABEL, width, height: rows.length * ROW }} aria-hidden>
                <defs>
                  <marker id="dep-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
                    <path d="M0 0 L8 4 L0 8z" fill="#94a3b8" />
                  </marker>
                  <marker id="dep-arrow-late" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
                    <path d="M0 0 L8 4 L0 8z" fill="#ef4444" />
                  </marker>
                </defs>
                {deps.map((d) => (
                  <path key={d.id} d={d.d} fill="none" stroke={d.late ? '#ef4444' : '#94a3b8'} strokeWidth={1.5} markerEnd={`url(#${d.late ? 'dep-arrow-late' : 'dep-arrow'})`}>
                    <title>{d.label}</title>
                  </path>
                ))}
              </svg>
            </div>
          </div>
        </div>
      )}
      {unscheduled.length > 0 && <Unscheduled items={unscheduled} editable={editable} milestones={milestones} today={today} />}
    </div>
  )
}

function Unscheduled({ items, editable, milestones, today }: { items: Item[]; editable: Set<string>; milestones: Set<string>; today: string }) {
  const qc = useQueryClient()
  const schedule = useMutation({
    mutationFn: (it: Item) =>
      api(`/items/${it.key}`, {
        method: 'PATCH',
        body: JSON.stringify(milestones.has(it.typeId) ? { dueDate: today, baseVersion: it.version } : { startDate: today, dueDate: addDays(today, 6), baseVersion: it.version }),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['timeline'] }),
  })
  return (
    <section className="mt-6">
      <h2 className="mb-2 text-sm font-semibold uppercase tracking-wide text-slate-500">Without dates ({items.length})</h2>
      <ErrorText error={schedule.error} />
      <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white text-sm">
        {items.slice(0, 50).map((it) => (
          <li key={it.id} className="flex items-center gap-2 px-3 py-1.5">
            <TypeIcon color={it.typeColor} name={it.typeName} />
            <Link to="/spaces/$key/items/$itemKey" params={{ key: it.spaceKey, itemKey: it.key }} className="flex min-w-0 items-center gap-1.5 hover:underline">
              <span className="font-mono text-xs text-slate-500">{it.key}</span>
              <span className="truncate">{it.title}</span>
            </Link>
            <span className="text-xs text-slate-400">{it.statusName}</span>
            {editable.has(it.spaceId) && (
              <Button variant="secondary" className="ml-auto py-0.5 text-xs" onClick={() => schedule.mutate(it)} disabled={schedule.isPending}>
                <CalendarPlus className="size-3.5" aria-hidden /> Schedule from today
              </Button>
            )}
          </li>
        ))}
      </ul>
      {items.length > 50 && <p className="mt-1 text-xs text-slate-500">and {items.length - 50} more</p>}
    </section>
  )
}
