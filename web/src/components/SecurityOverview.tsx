import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, BellRing, ShieldOff } from 'lucide-react'
import clsx from 'clsx'
import { useState } from 'react'
import { api } from '../lib/api'
import type { SecurityCategory, SecurityOverview as Overview } from '../lib/api.gen'
import { categoryColor, niceMax, securityCategories } from '../lib/security'
import { Button, ErrorText, Input } from './ui'

const ranges = [
  { value: '24h', label: '24 hours' },
  { value: '7d', label: '7 days' },
  { value: '30d', label: '30 days' },
] as const

type Range = (typeof ranges)[number]['value']

/** The top of the security view: events over time, the noisiest
 * addresses, blocks and alert settings. onPick narrows the log below. */
export function SecurityOverview({ onTime, onIp }: { onTime: (from: string, to: string) => void; onIp: (ip: string) => void }) {
  const [range, setRange] = useState<Range>('24h')
  const overview = useQuery({ queryKey: ['security-overview', range], queryFn: () => api<Overview>(`/security/overview?range=${range}`), refetchInterval: 60_000 })
  const o = overview.data
  return (
    <div className="mt-4 space-y-4">
      <section className="rounded-xl border border-slate-200 bg-white p-4" aria-label="Security events over time">
        <div className="flex flex-wrap items-center gap-3">
          <h2 className="text-sm font-semibold">Events over time</h2>
          <div className="ml-auto flex rounded-md border border-slate-300 text-xs" role="group" aria-label="Time range">
            {ranges.map((r) => (
              <button
                key={r.value}
                type="button"
                onClick={() => setRange(r.value)}
                aria-pressed={range === r.value}
                className={clsx('px-2.5 py-1 first:rounded-l-md last:rounded-r-md', range === r.value ? 'bg-slate-800 text-white' : 'text-slate-600 hover:bg-slate-50')}
              >
                {r.label}
              </button>
            ))}
          </div>
        </div>
        <Legend />
        {o ? <Timeline o={o} onPick={onTime} /> : <div className="h-48" />}
        <ErrorText error={overview.error} />
      </section>
      <div className="grid gap-4 lg:grid-cols-2">
        <TopAddresses o={o} onIp={onIp} />
        <Blocks o={o} />
      </div>
      {o && <AlertSettings o={o} />}
    </div>
  )
}

function Legend() {
  return (
    <ul className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-slate-600">
      {securityCategories.map((c) => (
        <li key={c.value} className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm" style={{ background: categoryColor[c.value] }} aria-hidden />
          {c.label}
        </li>
      ))}
    </ul>
  )
}

const W = 720
const H = 180
const PAD = { left: 32, right: 4, top: 8, bottom: 22 }

function bucketLabel(iso: string, minutes: number) {
  const d = new Date(iso)
  return minutes < 24 * 60 ? d.toLocaleString([], { weekday: minutes > 60 ? 'short' : undefined, hour: '2-digit', minute: '2-digit' }) : d.toLocaleDateString([], { month: 'short', day: 'numeric' })
}

/** Stacked bars of events per period by category; hover shows the counts,
 * a click narrows the log to that period. */
function Timeline({ o, onPick }: { o: Overview; onPick: (from: string, to: string) => void }) {
  const [hover, setHover] = useState<number | null>(null)
  const totals = o.buckets.map((b) => securityCategories.reduce((n, c) => n + (b.counts[c.value] ?? 0), 0))
  const max = niceMax(Math.max(0, ...totals))
  const plotW = W - PAD.left - PAD.right
  const plotH = H - PAD.top - PAD.bottom
  const slot = plotW / o.buckets.length
  const barW = Math.max(2, Math.min(24, slot - 2))
  const y = (v: number) => (v / max) * plotH
  const every = Math.ceil(o.buckets.length / 6)
  const end = (i: number) => new Date(new Date(o.buckets[i].start).getTime() + o.bucketMinutes * 60_000).toISOString()
  const h = hover !== null ? o.buckets[hover] : null
  return (
    <div className="relative mt-2">
      <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full" role="img" aria-label="Security events per period, stacked by category">
        {[0, max / 2, max].map((v) => (
          <g key={v}>
            <line x1={PAD.left} x2={W - PAD.right} y1={PAD.top + plotH - y(v)} y2={PAD.top + plotH - y(v)} stroke="#e2e8f0" strokeWidth={1} />
            <text x={PAD.left - 6} y={PAD.top + plotH - y(v) + 3} textAnchor="end" className="fill-slate-500 text-[10px]">
              {v}
            </text>
          </g>
        ))}
        {o.buckets.map((b, i) => {
          const x = PAD.left + i * slot + (slot - barW) / 2
          let top = PAD.top + plotH
          const segs = securityCategories
            .map((c) => ({ c: c.value as SecurityCategory, v: b.counts[c.value] ?? 0 }))
            .filter((s) => s.v > 0)
          return (
            <g key={b.start} opacity={hover === null || hover === i ? 1 : 0.55}>
              {segs.map((s, k) => {
                const hgt = y(s.v)
                top -= hgt
                const gap = k < segs.length - 1 ? 2 : 0 // surface gap between stacked fills
                return <rect key={s.c} x={x} y={top + gap} width={barW} height={Math.max(1, hgt - gap)} rx={k === segs.length - 1 ? Math.min(4, barW / 2) : 0} fill={categoryColor[s.c]} />
              })}
              <rect
                x={PAD.left + i * slot}
                y={PAD.top}
                width={slot}
                height={plotH}
                fill="transparent"
                className="cursor-pointer"
                onMouseEnter={() => setHover(i)}
                onMouseLeave={() => setHover(null)}
                onClick={() => onPick(b.start, end(i))}
              >
                <title>{`${bucketLabel(b.start, o.bucketMinutes)}: ${totals[i]} events`}</title>
              </rect>
              {i % every === 0 && (
                <text x={PAD.left + i * slot + slot / 2} y={H - 6} textAnchor="middle" className="fill-slate-500 text-[10px]">
                  {bucketLabel(b.start, o.bucketMinutes)}
                </text>
              )}
            </g>
          )
        })}
        <line x1={PAD.left} x2={W - PAD.right} y1={PAD.top + plotH} y2={PAD.top + plotH} stroke="#94a3b8" strokeWidth={1} />
      </svg>
      {h && hover !== null && (
        <div
          className="pointer-events-none absolute top-0 z-10 rounded-md border border-slate-200 bg-white px-3 py-2 text-xs shadow-md"
          style={{ left: `${Math.min(75, ((PAD.left + hover * slot) / W) * 100)}%` }}
        >
          <p className="font-medium">{bucketLabel(h.start, o.bucketMinutes)}</p>
          {securityCategories.map((c) => (
            <p key={c.value} className="flex items-center gap-1.5 text-slate-600">
              <span className="size-2 rounded-sm" style={{ background: categoryColor[c.value] }} aria-hidden />
              {c.label}: <span className="tabular-nums text-slate-900">{h.counts[c.value] ?? 0}</span>
            </p>
          ))}
          <p className="mt-1 text-slate-400">Click to show these events</p>
        </div>
      )}
    </div>
  )
}

function useBlock() {
  const qc = useQueryClient()
  const done = () => {
    qc.invalidateQueries({ queryKey: ['security-overview'] })
    qc.invalidateQueries({ queryKey: ['security-events'] })
  }
  const block = useMutation({
    mutationFn: (b: { ip: string; minutes: number; reason?: string }) => api('/security/blocks', { method: 'POST', body: JSON.stringify(b) }),
    onSuccess: done,
  })
  const unblock = useMutation({ mutationFn: (ip: string) => api<void>(`/security/blocks/${encodeURIComponent(ip)}`, { method: 'DELETE' }), onSuccess: done })
  return { block, unblock }
}

function TopAddresses({ o, onIp }: { o?: Overview; onIp: (ip: string) => void }) {
  const { block } = useBlock()
  return (
    <section className="rounded-xl border border-slate-200 bg-white p-4" aria-label="Addresses with most suspicious events">
      <h2 className="text-sm font-semibold">Most suspicious addresses</h2>
      <p className="text-xs text-slate-500">Attacks, odd uploads and failed sign-ins in the chosen range.</p>
      <ul className="mt-2 divide-y divide-slate-100 text-sm">
        {o?.topAddresses.map((a) => (
          <li key={a.ip} className="flex items-center gap-3 py-2">
            <div className="min-w-0 flex-1">
              <button type="button" className="font-mono text-xs text-brand-700 hover:underline" onClick={() => onIp(a.ip)} title="Show events from this address">
                {a.ip}
              </button>
              <p className="truncate text-xs text-slate-500" title={a.events.join(', ')}>
                {a.events.join(', ')}
              </p>
            </div>
            <span className="tabular-nums">{a.count}</span>
            {a.blocked ? (
              <span className="rounded bg-red-50 px-1.5 py-0.5 text-xs font-medium text-red-700">Blocked</span>
            ) : (
              <Button variant="secondary" className="px-2 py-1 text-xs" disabled={block.isPending} onClick={() => block.mutate({ ip: a.ip, minutes: 60, reason: `${a.count} suspicious events` })}>
                <Ban className="size-3.5" aria-hidden /> Block 1 h
              </Button>
            )}
          </li>
        ))}
        {o && o.topAddresses.length === 0 && <li className="py-3 text-slate-500">No suspicious addresses.</li>}
      </ul>
      <ErrorText error={block.error} />
    </section>
  )
}

function Blocks({ o }: { o?: Overview }) {
  const { block, unblock } = useBlock()
  const [ip, setIp] = useState('')
  const [hours, setHours] = useState('24')
  return (
    <section className="rounded-xl border border-slate-200 bg-white p-4" aria-label="Blocked addresses">
      <h2 className="text-sm font-semibold">Blocked addresses</h2>
      <p className="text-xs text-slate-500">Requests from these addresses are refused until the block ends. Signed-in superadmins always get through.</p>
      <ul className="mt-2 divide-y divide-slate-100 text-sm">
        {o?.blocks.map((b) => (
          <li key={b.ip} className="flex items-center gap-3 py-2">
            <div className="min-w-0 flex-1">
              <span className="font-mono text-xs">{b.ip}</span>
              <span className="ml-2 text-xs text-slate-500">{b.automatic ? 'automatic' : 'manual'}, until {new Date(b.blockedUntil).toLocaleString()}</span>
              {b.reason && <p className="truncate text-xs text-slate-500" title={b.reason}>{b.reason}</p>}
            </div>
            <Button variant="secondary" className="px-2 py-1 text-xs" disabled={unblock.isPending} onClick={() => unblock.mutate(b.ip)}>
              <ShieldOff className="size-3.5" aria-hidden /> Unblock
            </Button>
          </li>
        ))}
        {o && o.blocks.length === 0 && <li className="py-3 text-slate-500">No address is blocked.</li>}
      </ul>
      <form
        className="mt-3 flex flex-wrap gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          block.mutate({ ip: ip.trim(), minutes: Math.round(Number(hours) * 60) }, { onSuccess: () => setIp('') })
        }}
      >
        <Input value={ip} onChange={(e) => setIp(e.target.value)} placeholder="IP address" className="min-w-40 flex-1 font-mono" aria-label="IP address to block" />
        <Input type="number" min={1} max={8760} value={hours} onChange={(e) => setHours(e.target.value)} className="w-20" aria-label="Hours to block" />
        <span className="self-center text-xs text-slate-500">hours</span>
        <Button type="submit" variant="secondary" disabled={!ip.trim() || block.isPending}>
          <Ban className="size-4" aria-hidden /> Block
        </Button>
      </form>
      <ErrorText error={block.error ?? unblock.error} />
    </section>
  )
}

function AlertSettings({ o }: { o: Overview }) {
  const qc = useQueryClient()
  const a = o.alerts
  const [threshold, setThreshold] = useState(String(a.threshold))
  const [windowMin, setWindowMin] = useState(String(a.windowMinutes))
  const [autoBlock, setAutoBlock] = useState(a.autoBlock)
  const [blockMin, setBlockMin] = useState(String(a.blockMinutes))
  const locked = (name: string) => name in a.locked
  const save = useMutation({
    mutationFn: () => {
      const patch: Record<string, unknown> = {}
      if (!locked('securityAlertThreshold')) patch.securityAlertThreshold = Number(threshold)
      if (!locked('securityAlertWindowMinutes')) patch.securityAlertWindowMinutes = Number(windowMin)
      if (!locked('securityAutoBlock')) patch.securityAutoBlock = autoBlock
      if (!locked('securityBlockMinutes')) patch.securityBlockMinutes = Number(blockMin)
      return api('/admin/system-settings', { method: 'PUT', body: JSON.stringify(patch) })
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['security-overview'] }),
  })
  const lockNote = Object.values(a.locked)
  return (
    <section className="rounded-xl border border-slate-200 bg-white p-4" aria-label="Alert settings">
      <h2 className="flex items-center gap-2 text-sm font-semibold">
        <BellRing className="size-4 text-brand-600" aria-hidden /> Alerts
      </h2>
      <p className="text-xs text-slate-500">
        Superadmins get a notification, and an email by their notification settings, when one address causes many attacks, odd uploads or failed sign-ins in a short time.
      </p>
      <form
        className="mt-3 flex flex-wrap items-end gap-x-4 gap-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate()
        }}
      >
        <label className="block">
          <span className="block text-xs text-slate-600">Events from one address (0 = off)</span>
          <Input type="number" min={0} max={10000} value={threshold} disabled={locked('securityAlertThreshold')} onChange={(e) => setThreshold(e.target.value)} className="w-28" />
        </label>
        <label className="block">
          <span className="block text-xs text-slate-600">Within minutes</span>
          <Input type="number" min={1} max={1440} value={windowMin} disabled={locked('securityAlertWindowMinutes')} onChange={(e) => setWindowMin(e.target.value)} className="w-28" />
        </label>
        <label className="flex items-center gap-2 pb-2">
          <input type="checkbox" checked={autoBlock} disabled={locked('securityAutoBlock')} onChange={(e) => setAutoBlock(e.target.checked)} />
          Block the address automatically
        </label>
        <label className="block">
          <span className="block text-xs text-slate-600">Block for minutes</span>
          <Input type="number" min={1} max={43200} value={blockMin} disabled={!autoBlock || locked('securityBlockMinutes')} onChange={(e) => setBlockMin(e.target.value)} className="w-28" />
        </label>
        <Button type="submit" disabled={save.isPending}>
          Save
        </Button>
        {save.isSuccess && <span className="pb-2 text-xs text-slate-500">Saved.</span>}
      </form>
      {lockNote.length > 0 && <p className="mt-2 text-xs text-slate-500">Set by the environment: {lockNote.join(', ')}.</p>}
      <ErrorText error={save.error} />
    </section>
  )
}
