import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { ErrorText, Select } from '../components/ui'
import type { WheelEvent } from '../lib/api'
import { categoriesOf, type EventState, eventState, monthGrid, monthNames, polar, ringSegment, wheelQuery, yearFraction } from '../lib/recurrences'
import { spacesQuery } from '../lib/spaces'

export type WheelView = 'wheel' | 'calendar' | 'list'

const stateStyle: Record<EventState, { fill: string; label: string; dot: string }> = {
  done: { fill: '#10b981', label: 'Done', dot: 'bg-emerald-500' },
  overdue: { fill: '#dc2626', label: 'Overdue', dot: 'bg-red-600' },
  open: { fill: '#2563eb', label: 'Open', dot: 'bg-blue-600' },
  planned: { fill: '#94a3b8', label: 'Planned', dot: 'bg-slate-400' },
}

const ringColors = ['#eef2ff', '#f0fdfa', '#fefce8', '#fdf2f8', '#f0f9ff', '#f7fee7', '#fff7ed', '#faf5ff']

const isoToday = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Annual wheel: recurring work, control tests and reviews across the year (G-08). */
export function Wheel({ year, space, view }: { year: number; space: string; view: WheelView }) {
  const navigate = useNavigate()
  const spaces = useQuery(spacesQuery)
  const wheel = useQuery(wheelQuery(year, space))
  const today = isoToday()
  const events = wheel.data?.events ?? []
  const go = (p: { year?: number; space?: string; view?: WheelView }) => {
    const next = { year, space, view, ...p }
    navigate({ to: '/wheel', search: { year: next.year, space: next.space || undefined, view: next.view === 'wheel' ? undefined : next.view } })
  }

  return (
    <div className="mx-auto max-w-6xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Annual wheel</h1>
        <div className="flex items-center gap-1">
          <button type="button" aria-label="Previous year" className="rounded p-1 hover:bg-slate-100" onClick={() => go({ year: year - 1 })}>
            <ChevronLeft className="size-4" />
          </button>
          <span className="w-12 text-center font-semibold tabular-nums">{year}</span>
          <button type="button" aria-label="Next year" className="rounded p-1 hover:bg-slate-100" onClick={() => go({ year: year + 1 })}>
            <ChevronRight className="size-4" />
          </button>
        </div>
        <Select aria-label="Space" value={space} onChange={(e) => go({ space: e.target.value })} className="ml-auto w-56">
          <option value="">All spaces</option>
          {(spaces.data?.spaces ?? []).map((s) => (
            <option key={s.key} value={s.key}>
              {s.name}
            </option>
          ))}
        </Select>
      </div>
      <div role="tablist" className="mt-4 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {(['wheel', 'calendar', 'list'] as const).map((v) => (
          <button
            key={v}
            type="button"
            role="tab"
            aria-selected={view === v}
            className={clsx('-mb-px border-b-2 pb-2 capitalize', view === v ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => go({ view: v })}
          >
            {v}
          </button>
        ))}
      </div>
      <ErrorText error={wheel.error} />
      {wheel.data && events.length === 0 && (
        <p className="mt-6 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">
          Nothing planned for {year}. Add recurring work in a space, schedule control tests, or set review dates on pages and risks.
        </p>
      )}
      {events.length > 0 && (
        <>
          <Legend />
          {view === 'wheel' && <WheelChart year={year} events={events} today={today} />}
          {view === 'calendar' && <Calendar year={year} events={events} today={today} />}
          {view === 'list' && <EventList events={events} today={today} />}
        </>
      )}
    </div>
  )
}

function Legend() {
  return (
    <div className="mt-3 flex flex-wrap gap-4 text-xs text-slate-600">
      {Object.values(stateStyle).map((s) => (
        <span key={s.label} className="flex items-center gap-1.5">
          <span className={clsx('size-2.5 rounded-full', s.dot)} /> {s.label}
        </span>
      ))}
    </div>
  )
}

function EventLink({ e, className }: { e: WheelEvent; className?: string }) {
  if (e.itemKey)
    return (
      <Link to="/spaces/$key/items/$itemKey" params={{ key: e.spaceKey, itemKey: e.itemKey }} className={clsx('hover:underline', className)}>
        {e.title}
      </Link>
    )
  if (e.pageId)
    return (
      <Link to="/spaces/$key/pages/$pageId" params={{ key: e.spaceKey, pageId: e.pageId }} className={clsx('hover:underline', className)}>
        {e.title}
      </Link>
    )
  if (e.controlId)
    return (
      <Link to="/spaces/$key/controls" params={{ key: e.spaceKey }} search={{ control: e.controlId }} className={clsx('hover:underline', className)}>
        {e.title}
      </Link>
    )
  if (e.recurrenceId)
    return (
      <Link to="/spaces/$key/recurring" params={{ key: e.spaceKey }} className={clsx('hover:underline', className)}>
        {e.title}
      </Link>
    )
  return <span className={className}>{e.title}</span>
}

function WheelChart({ year, events, today }: { year: number; events: WheelEvent[]; today: string }) {
  const [selected, setSelected] = useState<number | null>(null)
  const categories = categoriesOf(events)
  const size = 640
  const c = size / 2
  const outer = 300
  const inner = 90
  const labelBand = 26
  const ringWidth = (outer - labelBand - inner) / categories.length
  const ringOf = (cat: string) => categories.indexOf(cat || 'Other')
  const todayFrac = today.startsWith(String(year)) ? yearFraction(today) : null
  const sel = selected === null ? null : events[selected]

  return (
    <div className="mt-4 grid gap-6 lg:grid-cols-[minmax(0,640px)_minmax(0,1fr)]">
      <svg viewBox={`0 0 ${size} ${size}`} role="img" aria-label={`Annual wheel ${year}`} className="w-full max-w-[640px]">
        {categories.map((cat, i) => (
          <circle key={cat} cx={c} cy={c} r={inner + ringWidth * (i + 0.5)} fill="none" stroke={ringColors[i % ringColors.length]} strokeWidth={ringWidth} />
        ))}
        {monthNames.map((m, i) => {
          const f0 = i / 12
          const f1 = (i + 1) / 12
          const [lx, ly] = polar(c, c, outer - labelBand / 2, (f0 + f1) / 2)
          return (
            <g key={m}>
              <path d={ringSegment(c, c, outer - labelBand, outer, f0 + 0.002, f1 - 0.002)} fill={i % 2 ? '#e2e8f0' : '#f1f5f9'} />
              <line x1={polar(c, c, inner, f0)[0]} y1={polar(c, c, inner, f0)[1]} x2={polar(c, c, outer, f0)[0]} y2={polar(c, c, outer, f0)[1]} stroke="#cbd5e1" strokeWidth={1} />
              <text x={lx} y={ly} textAnchor="middle" dominantBaseline="central" fontSize={12} fill="#334155" fontWeight={600}>
                {m.slice(0, 3)}
              </text>
            </g>
          )
        })}
        {todayFrac !== null && (
          <line
            x1={polar(c, c, inner - 6, todayFrac)[0]}
            y1={polar(c, c, inner - 6, todayFrac)[1]}
            x2={polar(c, c, outer - labelBand, todayFrac)[0]}
            y2={polar(c, c, outer - labelBand, todayFrac)[1]}
            stroke="#f59e0b"
            strokeWidth={2}
            strokeDasharray="4 3"
          >
            <title>Today</title>
          </line>
        )}
        {events.map((e, i) => {
          const r = inner + ringWidth * (ringOf(e.category) + 0.5)
          const [x, y] = polar(c, c, r, yearFraction(e.date) + 0.5 / 365)
          const st = eventState(e, today)
          return (
            <circle
              key={i}
              cx={x}
              cy={y}
              r={selected === i ? 7 : 5}
              fill={stateStyle[st].fill}
              stroke="white"
              strokeWidth={1.5}
              className="cursor-pointer"
              tabIndex={0}
              role="button"
              aria-label={`${e.title}, ${e.date}, ${stateStyle[st].label}`}
              onClick={() => setSelected(i)}
              onKeyDown={(ev) => (ev.key === 'Enter' || ev.key === ' ') && setSelected(i)}
            >
              <title>{`${e.date} ${e.title}`}</title>
            </circle>
          )
        })}
        <text x={c} y={c - 8} textAnchor="middle" fontSize={28} fontWeight={700} fill="#0f172a">
          {year}
        </text>
        <text x={c} y={c + 18} textAnchor="middle" fontSize={12} fill="#64748b">
          {events.length} events
        </text>
      </svg>
      <div className="min-w-0 space-y-4">
        <div className="rounded-lg border border-slate-200 bg-white p-3">
          <h2 className="mb-2 text-xs font-semibold uppercase tracking-wide text-slate-500">Rings, inside out</h2>
          <ul className="space-y-1 text-sm">
            {categories.map((cat, i) => (
              <li key={cat} className="flex items-center gap-2">
                <span className="size-3 rounded-sm border border-slate-300" style={{ background: ringColors[i % ringColors.length] }} />
                {cat}
                <span className="ml-auto text-xs text-slate-500">{events.filter((e) => (e.category || 'Other') === cat).length}</span>
              </li>
            ))}
          </ul>
        </div>
        {sel && (
          <div className="rounded-lg border border-slate-200 bg-white p-3 text-sm" aria-live="polite">
            <div className="flex items-center gap-2">
              <span className={clsx('size-2.5 rounded-full', stateStyle[eventState(sel, today)].dot)} />
              <EventLink e={sel} className="font-medium" />
            </div>
            <p className="mt-1 text-slate-600">
              {sel.date} · {sel.category || 'Other'} · {sel.spaceKey}
              {sel.itemKey && ` · ${sel.itemKey}`}
              {sel.status && ` · ${sel.status}`}
            </p>
          </div>
        )}
        <UpcomingList events={events} today={today} />
      </div>
    </div>
  )
}

function UpcomingList({ events, today }: { events: WheelEvent[]; today: string }) {
  const overdue = events.filter((e) => eventState(e, today) === 'overdue')
  const next = events.filter((e) => e.date >= today && !e.done).slice(0, 8)
  return (
    <div className="rounded-lg border border-slate-200 bg-white p-3">
      {overdue.length > 0 && (
        <>
          <h2 className="mb-1 text-xs font-semibold uppercase tracking-wide text-red-700">Overdue</h2>
          <ul className="mb-3 space-y-1 text-sm">
            {overdue.map((e, i) => (
              <li key={i} className="flex gap-2">
                <span className="w-24 shrink-0 tabular-nums text-slate-500">{e.date}</span>
                <EventLink e={e} className="min-w-0 truncate" />
              </li>
            ))}
          </ul>
        </>
      )}
      <h2 className="mb-1 text-xs font-semibold uppercase tracking-wide text-slate-500">Coming up</h2>
      {next.length === 0 ? (
        <p className="text-sm text-slate-500">Nothing else this year.</p>
      ) : (
        <ul className="space-y-1 text-sm">
          {next.map((e, i) => (
            <li key={i} className="flex gap-2">
              <span className="w-24 shrink-0 tabular-nums text-slate-500">{e.date}</span>
              <EventLink e={e} className="min-w-0 truncate" />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Calendar({ year, events, today }: { year: number; events: WheelEvent[]; today: string }) {
  const byDate = new Map<string, WheelEvent[]>()
  for (const e of events) byDate.set(e.date, [...(byDate.get(e.date) ?? []), e])
  return (
    <div className="mt-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
      {monthNames.map((m, mi) => {
        const monthEvents = events.filter((e) => Number(e.date.slice(5, 7)) === mi + 1)
        return (
          <section key={m} className="rounded-lg border border-slate-200 bg-white p-3">
            <h2 className="mb-2 flex items-baseline justify-between text-sm font-semibold">
              {m}
              <span className="text-xs font-normal text-slate-500">{monthEvents.length || ''}</span>
            </h2>
            <table className="w-full table-fixed text-center text-xs">
              <thead className="text-slate-400">
                <tr>
                  {['M', 'T', 'W', 'T', 'F', 'S', 'S'].map((d, i) => (
                    <th key={i} className="font-normal">
                      {d}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {monthGrid(year, mi + 1).map((week, wi) => (
                  <tr key={wi}>
                    {week.map((d, di) => {
                      const date = d ? `${year}-${String(mi + 1).padStart(2, '0')}-${String(d).padStart(2, '0')}` : ''
                      const evs = d ? (byDate.get(date) ?? []) : []
                      return (
                        <td key={di} className="h-7 p-0" title={evs.map((e) => e.title).join('\n') || undefined}>
                          {d && (
                            <span className={clsx('relative inline-flex size-6 items-center justify-center rounded-full', date === today && 'ring-2 ring-amber-400', evs.length > 0 && 'font-semibold')}>
                              {d}
                              {evs.length > 0 && (
                                <span className={clsx('absolute -bottom-0.5 size-1.5 rounded-full', stateStyle[worst(evs, today)].dot)} />
                              )}
                            </span>
                          )}
                        </td>
                      )
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
            {monthEvents.length > 0 && (
              <ul className="mt-2 space-y-0.5 border-t border-slate-100 pt-2 text-xs">
                {monthEvents.slice(0, 6).map((e, i) => (
                  <li key={i} className="flex items-center gap-1.5">
                    <span className={clsx('size-1.5 shrink-0 rounded-full', stateStyle[eventState(e, today)].dot)} />
                    <span className="w-5 shrink-0 tabular-nums text-slate-500">{Number(e.date.slice(8))}</span>
                    <EventLink e={e} className="min-w-0 truncate" />
                  </li>
                ))}
                {monthEvents.length > 6 && <li className="text-slate-500">and {monthEvents.length - 6} more</li>}
              </ul>
            )}
          </section>
        )
      })}
    </div>
  )
}

const severity: EventState[] = ['overdue', 'open', 'planned', 'done']
function worst(evs: WheelEvent[], today: string): EventState {
  const states = evs.map((e) => eventState(e, today))
  return severity.find((s) => states.includes(s)) ?? 'planned'
}

function EventList({ events, today }: { events: WheelEvent[]; today: string }) {
  return (
    <div className="mt-4 overflow-x-auto"><table className="w-full rounded-lg border border-slate-200 bg-white text-sm">
      <thead className="border-b border-slate-200 text-left text-xs text-slate-500">
        <tr>
          <th className="px-3 py-2 font-medium">Date</th>
          <th className="px-3 py-2 font-medium">Title</th>
          <th className="px-3 py-2 font-medium">Category</th>
          <th className="px-3 py-2 font-medium">Space</th>
          <th className="px-3 py-2 font-medium">State</th>
        </tr>
      </thead>
      <tbody className="divide-y divide-slate-100">
        {events.map((e, i) => {
          const st = eventState(e, today)
          return (
            <tr key={i}>
              <td className="px-3 py-1.5 tabular-nums text-slate-600">{e.date}</td>
              <td className="px-3 py-1.5">
                <EventLink e={e} />
                {e.itemKey && <span className="ml-2 font-mono text-xs text-slate-500">{e.itemKey}</span>}
              </td>
              <td className="px-3 py-1.5 text-slate-600">{e.category || 'Other'}</td>
              <td className="px-3 py-1.5 font-mono text-xs text-slate-600">{e.spaceKey}</td>
              <td className="px-3 py-1.5">
                <span className="inline-flex items-center gap-1.5 text-xs">
                  <span className={clsx('size-2 rounded-full', stateStyle[st].dot)} />
                  {e.status || stateStyle[st].label}
                </span>
              </td>
            </tr>
          )
        })}
      </tbody>
    </table></div>
  )
}
