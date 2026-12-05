import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { type ReactNode, useMemo, useState } from 'react'
import type { ItemStats } from '../lib/api'
import {
  type ChartAttrs,
  dimensionLabel,
  drillQuery,
  fmt,
  groupClause,
  type Interval,
  lastPeriods,
  palette,
  periodLabel,
  pivot,
  series,
  type Slice,
  slices,
  statsQuery,
} from '../lib/charts'

/**
 * Charts of items in pages. The numbers come from GET /items/stats, which
 * counts in the database with the reader's permissions, so restricted items
 * and fields never show up in a chart.
 */

export function ItemChart({ attrs, problem }: { attrs: ChartAttrs; problem: (error: unknown) => ReactNode }) {
  const chart = attrs.chart ?? 'bar'
  if (chart === 'trend') return <Trend attrs={attrs} problem={problem} />
  return <Grouped attrs={attrs} problem={problem} />
}

const unit = (attrs: ChartAttrs) => (attrs.measure === 'estimate' ? 'estimate' : attrs.measure?.startsWith('field:') ? attrs.measure.slice(6).replace(/_/g, ' ') : 'items')

function Grouped({ attrs, problem }: { attrs: ChartAttrs; problem: (error: unknown) => ReactNode }) {
  const chart = attrs.chart ?? 'bar'
  const by = chart === 'number' ? '' : (attrs.by ?? 'status')
  const split = chart === 'bar' || chart === 'table' ? (attrs.split ?? '') : ''
  const q = useQuery(statsQuery(attrs.space ?? '', attrs.query ?? '', by, split, attrs.measure ?? 'count'))
  if (q.error) return problem(q.error)
  if (!q.data) return <p className="px-3 py-2 text-sm text-slate-400">Loading…</p>
  const data = q.data
  if (chart === 'number') return <BigNumber data={data} attrs={attrs} />
  if (data.rows.length === 0) return <p className="px-3 py-2 text-sm text-slate-500">No items match.</p>
  const drill = (key: string) => {
    const clause = attrs.space ? groupClause(by, key) : null
    return clause ? drillQuery(attrs.query ?? '', clause) : null
  }
  return (
    <div className="p-3">
      {split ? (
        chart === 'table' ? (
          <PivotTable data={data} by={by} split={split} />
        ) : (
          <StackedBars data={data} by={by} split={split} />
        )
      ) : chart === 'pie' ? (
        <Donut slices={slices(data.rows.filter((r) => r.value > 0), by, 7)} total={data.total.value} attrs={attrs} drill={drill} />
      ) : chart === 'table' ? (
        <GroupTable slices={slices(data.rows, by, 50)} total={data.total.value} attrs={attrs} by={by} drill={drill} />
      ) : (
        <Bars slices={slices(data.rows, by, 15)} attrs={attrs} drill={drill} />
      )}
      {data.truncated && <p className="mt-2 text-xs text-slate-500">Only the first 500 groups are shown.</p>}
    </div>
  )
}

/** A label that links to the matching items when the group can be expressed as a query. */
function GroupLink({ space, q, children }: { space?: string; q: string | null; children: ReactNode }) {
  if (!space || !q) return <>{children}</>
  return (
    <Link to="/spaces/$key/items" params={{ key: space }} search={{ q }} className="hover:text-brand-700 hover:underline">
      {children}
    </Link>
  )
}

function BigNumber({ data, attrs }: { data: ItemStats; attrs: ChartAttrs }) {
  const body = (
    <div className="px-4 py-5">
      <div className="text-4xl font-semibold text-slate-900 tabular-nums">{fmt(data.total.value)}</div>
      <div className="mt-1 text-sm text-slate-500">{attrs.measure && attrs.measure !== 'count' ? `${unit(attrs)} in ${fmt(data.total.count)} items` : 'items'}</div>
    </div>
  )
  if (!attrs.space) return body
  return (
    <Link to="/spaces/$key/items" params={{ key: attrs.space }} search={attrs.query ? { q: attrs.query } : {}} className="block hover:bg-slate-50">
      {body}
    </Link>
  )
}

/** Horizontal bars, one hue, value at the end of each bar. */
function Bars({ slices, attrs, drill }: { slices: Slice[]; attrs: ChartAttrs; drill: (key: string) => string | null }) {
  const max = Math.max(...slices.map((s) => s.value), 1)
  return (
    <div className="space-y-1" role="list" aria-label={`${unit(attrs)} by ${dimensionLabel(attrs.by ?? 'status').toLowerCase()}`}>
      {slices.map((s) => (
        <div key={s.key} role="listitem" className="group grid grid-cols-[minmax(6rem,12rem)_1fr_3.5rem] items-center gap-3 text-sm" title={`${s.label}: ${fmt(s.value)}`}>
          <span className="truncate text-slate-700">
            <GroupLink space={attrs.space} q={drill(s.key)}>
              {s.label}
            </GroupLink>
          </span>
          <span className="h-4 rounded-r bg-slate-50">
            <span
              className="block h-4 rounded-r transition-opacity group-hover:opacity-80"
              style={{ width: `${(s.value / max) * 100}%`, minWidth: s.value > 0 ? 2 : 0, background: s.key === '\u0000other' ? s.color : palette[0] }}
            />
          </span>
          <span className="text-right text-slate-600 tabular-nums">{fmt(s.value)}</span>
        </div>
      ))}
    </div>
  )
}

function Legend({ items }: { items: { key: string; label: string; color: string }[] }) {
  return (
    <ul className="mb-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-600">
      {items.map((c) => (
        <li key={c.key} className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm" style={{ background: c.color }} aria-hidden />
          {c.label}
        </li>
      ))}
    </ul>
  )
}

/** One stacked bar per group, segments per split value, with a legend. */
function StackedBars({ data, by, split }: { data: ItemStats; by: string; split: string }) {
  const p = pivot(data.rows, by, split)
  const rows = p.rows.slice(0, 20)
  const max = Math.max(...rows.map((r) => p.rowTotals[r.key]), 1)
  return (
    <div>
      <Legend items={p.cols} />
      <div className="space-y-1">
        {rows.map((r) => (
          <div key={r.key} className="grid grid-cols-[minmax(6rem,12rem)_1fr_3.5rem] items-center gap-3 text-sm">
            <span className="truncate text-slate-700">{r.label}</span>
            <span className="flex h-4 gap-[2px]" style={{ width: `${(p.rowTotals[r.key] / max) * 100}%` }}>
              {p.cols.map((c) => {
                const v = p.cells[r.key][c.key] ?? 0
                if (!v) return null
                return (
                  <span
                    key={c.key}
                    className="h-4 first:rounded-l-none last:rounded-r hover:opacity-80"
                    style={{ flexGrow: v, flexBasis: 0, minWidth: 2, background: c.color }}
                    title={`${r.label} · ${c.label}: ${fmt(v)}`}
                  />
                )
              })}
            </span>
            <span className="text-right text-slate-600 tabular-nums">{fmt(p.rowTotals[r.key])}</span>
          </div>
        ))}
      </div>
      {p.rows.length > rows.length && <p className="mt-2 text-xs text-slate-500">+{p.rows.length - rows.length} more groups</p>}
    </div>
  )
}

/** A donut with the groups listed beside it; hovering either highlights the group. */
function Donut({ slices, total, attrs, drill }: { slices: Slice[]; total: number; attrs: ChartAttrs; drill: (key: string) => string | null }) {
  const [hover, setHover] = useState<string | null>(null)
  const r = 54
  const c = 2 * Math.PI * r
  const sum = slices.reduce((a, s) => a + s.value, 0) || 1
  const offsets = slices.map((_, i) => slices.slice(0, i).reduce((a, s) => a + (s.value / sum) * c, 0))
  const active = slices.find((s) => s.key === hover)
  return (
    <div className="flex flex-wrap items-center gap-6">
      <svg viewBox="0 0 140 140" className="size-40 shrink-0" role="img" aria-label={`${unit(attrs)} by ${dimensionLabel(attrs.by ?? 'status').toLowerCase()}`}>
        <g transform="rotate(-90 70 70)">
          {slices.map((s, i) => {
            const len = (s.value / sum) * c
            return (
              <circle
                key={s.key}
                cx="70"
                cy="70"
                r={r}
                fill="none"
                stroke={s.color}
                strokeWidth={hover === s.key ? 22 : 18}
                strokeDasharray={`${Math.max(len - (slices.length > 1 ? 2 : 0), 0.5)} ${c}`}
                strokeDashoffset={-offsets[i]}
                onMouseEnter={() => setHover(s.key)}
                onMouseLeave={() => setHover(null)}
              >
                <title>{`${s.label}: ${fmt(s.value)}`}</title>
              </circle>
            )
          })}
        </g>
        <text x="70" y="68" textAnchor="middle" className="fill-slate-900 text-[22px] font-semibold">
          {fmt(active ? active.value : total)}
        </text>
        <text x="70" y="86" textAnchor="middle" className="fill-slate-500 text-[10px]">
          {active ? `${Math.round((active.value / sum) * 100)}%` : unit(attrs)}
        </text>
      </svg>
      <ul className="min-w-48 flex-1 space-y-1 text-sm">
        {slices.map((s) => (
          <li
            key={s.key}
            className={clsx('flex items-center gap-2 rounded px-1', hover === s.key && 'bg-slate-50')}
            onMouseEnter={() => setHover(s.key)}
            onMouseLeave={() => setHover(null)}
          >
            <span className="size-2.5 shrink-0 rounded-sm" style={{ background: s.color }} aria-hidden />
            <span className="min-w-0 flex-1 truncate text-slate-700">
              <GroupLink space={attrs.space} q={drill(s.key)}>
                {s.label}
              </GroupLink>
            </span>
            <span className="text-slate-600 tabular-nums">{fmt(s.value)}</span>
            <span className="w-10 text-right text-xs text-slate-400 tabular-nums">{Math.round((s.value / sum) * 100)}%</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function GroupTable({ slices, total, attrs, by, drill }: { slices: Slice[]; total: number; attrs: ChartAttrs; by: string; drill: (key: string) => string | null }) {
  const sum = total || 1
  return (
    <table className="w-full text-left text-sm">
      <thead>
        <tr className="text-xs text-slate-500">
          <th className="py-1 font-medium">{dimensionLabel(by)}</th>
          <th className="w-20 py-1 text-right font-medium">{attrs.measure && attrs.measure !== 'count' ? unit(attrs)[0].toUpperCase() + unit(attrs).slice(1) : 'Items'}</th>
          <th className="w-40 py-1 pl-3 font-medium">Share</th>
        </tr>
      </thead>
      <tbody>
        {slices.map((s) => (
          <tr key={s.key} className="border-t border-slate-100">
            <td className="py-1.5 text-slate-700">
              <GroupLink space={attrs.space} q={drill(s.key)}>
                {s.label}
              </GroupLink>
            </td>
            <td className="py-1.5 text-right tabular-nums">{fmt(s.value)}</td>
            <td className="py-1.5 pl-3">
              <span className="flex items-center gap-2">
                <span className="h-2 flex-1 rounded-r bg-slate-50">
                  <span className="block h-2 rounded-r" style={{ width: `${Math.min((s.value / sum) * 100, 100)}%`, background: palette[0] }} />
                </span>
                <span className="w-9 text-right text-xs text-slate-500 tabular-nums">{Math.round((s.value / sum) * 100)}%</span>
              </span>
            </td>
          </tr>
        ))}
        <tr className="border-t border-slate-200 font-medium">
          <td className="py-1.5">Total</td>
          <td className="py-1.5 text-right tabular-nums">{fmt(total)}</td>
          <td />
        </tr>
      </tbody>
    </table>
  )
}

/** A two-dimensional table: groups down, split values across, with totals. */
function PivotTable({ data, by, split }: { data: ItemStats; by: string; split: string }) {
  const p = pivot(data.rows, by, split, 12)
  const colTotal = (k: string) => p.rows.reduce((a, r) => a + (p.cells[r.key][k] ?? 0), 0)
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-left text-sm">
        <thead>
          <tr className="text-xs text-slate-500">
            <th className="py-1 pr-3 font-medium">
              {dimensionLabel(by)} / {dimensionLabel(split)}
            </th>
            {p.cols.map((c) => (
              <th key={c.key} className="px-2 py-1 text-right font-medium whitespace-nowrap">
                {c.label}
              </th>
            ))}
            <th className="py-1 pl-2 text-right font-medium">Total</th>
          </tr>
        </thead>
        <tbody>
          {p.rows.map((r) => (
            <tr key={r.key} className="border-t border-slate-100">
              <td className="py-1.5 pr-3 text-slate-700">{r.label}</td>
              {p.cols.map((c) => (
                <td key={c.key} className={clsx('px-2 py-1.5 text-right tabular-nums', !p.cells[r.key][c.key] && 'text-slate-300')}>
                  {fmt(p.cells[r.key][c.key] ?? 0)}
                </td>
              ))}
              <td className="py-1.5 pl-2 text-right font-medium tabular-nums">{fmt(p.rowTotals[r.key])}</td>
            </tr>
          ))}
          <tr className="border-t border-slate-200 font-medium">
            <td className="py-1.5 pr-3">Total</td>
            {p.cols.map((c) => (
              <td key={c.key} className="px-2 py-1.5 text-right tabular-nums">
                {fmt(colTotal(c.key))}
              </td>
            ))}
            <td className="py-1.5 pl-2 text-right tabular-nums">{fmt(data.total.value)}</td>
          </tr>
        </tbody>
      </table>
    </div>
  )
}

/** Created vs resolved per period: two lines on one axis, with a hover crosshair. */
function Trend({ attrs, problem }: { attrs: ChartAttrs; problem: (error: unknown) => ReactNode }) {
  const interval: Interval = attrs.interval ?? 'week'
  const n = Math.min(Math.max(attrs.periods ?? 12, 2), 60)
  const space = attrs.space ?? ''
  const query = attrs.query ?? ''
  const measure = attrs.measure ?? 'count'
  const created = useQuery(statsQuery(space, query, `created:${interval}`, '', measure))
  const resolved = useQuery(statsQuery(space, query, `resolved:${interval}`, '', measure))
  const [now] = useState(() => new Date())
  const periods = useMemo(() => lastPeriods(now, interval, n), [now, interval, n])
  const [hover, setHover] = useState<number | null>(null)
  const error = created.error ?? resolved.error
  if (error) return problem(error)
  if (!created.data || !resolved.data) return <p className="px-3 py-2 text-sm text-slate-400">Loading…</p>
  const lines = [
    { key: 'created', label: 'Created', color: palette[0], values: series(created.data.rows, periods) },
    { key: 'resolved', label: 'Resolved', color: palette[1], values: series(resolved.data.rows, periods) },
  ]
  const W = 600
  const H = 200
  const pad = { l: 32, r: 12, t: 10, b: 24 }
  const max = Math.max(1, ...lines.flatMap((l) => l.values))
  const step = niceStep(max)
  const top = Math.ceil(max / step) * step
  const x = (i: number) => pad.l + (i * (W - pad.l - pad.r)) / (periods.length - 1)
  const y = (v: number) => pad.t + (1 - v / top) * (H - pad.t - pad.b)
  const ticks = Array.from({ length: Math.round(top / step) + 1 }, (_, i) => i * step)
  const labelEvery = Math.ceil(periods.length / 8)
  return (
    <div className="relative p-3">
      <Legend items={lines} />
      <svg
        viewBox={`0 0 ${W} ${H}`}
        className="w-full"
        role="img"
        aria-label={`${unit(attrs)} created and resolved per ${interval}`}
        onMouseLeave={() => setHover(null)}
        onMouseMove={(e) => {
          const box = e.currentTarget.getBoundingClientRect()
          const px = ((e.clientX - box.left) / box.width) * W
          const i = Math.round(((px - pad.l) / (W - pad.l - pad.r)) * (periods.length - 1))
          setHover(Math.min(Math.max(i, 0), periods.length - 1))
        }}
      >
        {ticks.map((t) => (
          <g key={t}>
            <line x1={pad.l} x2={W - pad.r} y1={y(t)} y2={y(t)} stroke="#f1f5f9" />
            <text x={pad.l - 6} y={y(t) + 3} textAnchor="end" className="fill-slate-400 text-[10px]">
              {fmt(t)}
            </text>
          </g>
        ))}
        {periods.map((p, i) =>
          i % labelEvery === 0 || i === periods.length - 1 ? (
            <text key={p} x={x(i)} y={H - 6} textAnchor={i === 0 ? 'start' : i === periods.length - 1 ? 'end' : 'middle'} className="fill-slate-400 text-[10px]">
              {periodLabel(p, interval)}
            </text>
          ) : null,
        )}
        {hover !== null && <line x1={x(hover)} x2={x(hover)} y1={pad.t} y2={H - pad.b} stroke="#cbd5e1" />}
        {lines.map((l) => (
          <g key={l.key}>
            <polyline fill="none" stroke={l.color} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" points={l.values.map((v, i) => `${x(i)},${y(v)}`).join(' ')} />
            {hover !== null && <circle cx={x(hover)} cy={y(l.values[hover])} r="4" fill={l.color} stroke="white" strokeWidth="2" />}
          </g>
        ))}
      </svg>
      {hover !== null && (
        <div
          className="pointer-events-none absolute top-10 rounded-md border border-slate-200 bg-white px-2.5 py-1.5 text-xs shadow-sm"
          style={{ left: `calc(${(x(hover) / W) * 100}% ${hover > periods.length / 2 ? '- 9rem' : '+ 1.5rem'})` }}
        >
          <div className="mb-0.5 font-medium text-slate-700">{periodLabel(periods[hover], interval)}</div>
          {lines.map((l) => (
            <div key={l.key} className="flex items-center gap-1.5 text-slate-600">
              <span className="size-2 rounded-sm" style={{ background: l.color }} aria-hidden />
              {l.label}
              <span className="ml-auto pl-3 tabular-nums">{fmt(l.values[hover])}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function niceStep(max: number): number {
  const raw = max / 4
  const mag = 10 ** Math.floor(Math.log10(raw || 1))
  const n = raw / mag
  return Math.max(1, (n <= 1 ? 1 : n <= 2 ? 2 : n <= 5 ? 5 : 10) * mag)
}
