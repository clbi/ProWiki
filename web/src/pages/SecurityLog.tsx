import { useInfiniteQuery } from '@tanstack/react-query'
import { ShieldAlert } from 'lucide-react'
import { useState } from 'react'
import clsx from 'clsx'
import { ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { SecurityEvent, SecuritySeverity } from '../lib/api.gen'
import { securityCategories, securityQuery, severities } from '../lib/security'
import { useMe } from '../lib/session'
import { SecurityOverview } from '../components/SecurityOverview'

type Page = { events: SecurityEvent[]; nextBefore: number | null; last24h: Record<string, Record<string, number>> }

const severityStyle: Record<SecuritySeverity, string> = {
  info: 'bg-slate-100 text-slate-600',
  low: 'bg-sky-50 text-sky-700',
  medium: 'bg-amber-50 text-amber-800',
  high: 'bg-red-50 text-red-700',
}

/** Superadmins browse suspicious requests, uploads, sign-in failures and
 * security-relevant admin changes. */
export function SecurityLog({ initialIp = '' }: { initialIp?: string }) {
  const me = useMe()
  const [category, setCategory] = useState('')
  const [severity, setSeverity] = useState('')
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const [ip, setIp] = useState(initialIp)
  const [time, setTime] = useState<{ from: string; to: string } | null>(null)
  const [open, setOpen] = useState<number | null>(null)
  const filters = { category, severity, q, ip, from: time?.from, to: time?.to }
  const log = useInfiniteQuery({
    queryKey: ['security-events', filters],
    queryFn: ({ pageParam }) => api<Page>(`/security/events?${securityQuery(filters, pageParam || undefined)}`),
    initialPageParam: 0,
    getNextPageParam: (last) => last.nextBefore ?? undefined,
    enabled: me.user.globalRole === 'superadmin',
  })
  if (me.user.globalRole !== 'superadmin') return <p className="text-slate-600">Only superadmins see the security log.</p>
  const events = log.data?.pages.flatMap((p) => p.events) ?? []
  const last24h = log.data?.pages[0]?.last24h ?? {}
  const count = (c: string, minRank = 0) =>
    Object.entries(last24h[c] ?? {}).reduce((n, [sev, k]) => n + (severities.indexOf(sev as SecuritySeverity) >= minRank ? k : 0), 0)

  return (
    <div className="max-w-6xl">
      <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
        <ShieldAlert className="size-6 text-brand-600" aria-hidden /> Security
      </h1>
      <p className="mt-1 max-w-3xl text-sm text-slate-600">
        Suspicious requests and uploads, failed sign-ins, denied access and changes to users, roles and permissions. Suspicious input is
        logged, not blocked; addresses with many suspicious events raise alerts and can be blocked. Passwords, tokens and other secrets
        are never logged. Entries are kept for a year.
      </p>

      <div className="mt-4 grid grid-cols-2 gap-2 sm:grid-cols-5" aria-label="Last 24 hours">
        {securityCategories.map((c) => (
          <button
            key={c.value}
            type="button"
            title={c.hint}
            onClick={() => setCategory(category === c.value ? '' : c.value)}
            className={clsx(
              'rounded-lg border bg-white px-3 py-2 text-left',
              category === c.value ? 'border-brand-600 ring-1 ring-brand-600' : 'border-slate-200 hover:border-slate-300',
            )}
          >
            <span className="block text-xs text-slate-500">{c.label}, 24 h</span>
            <span className="text-xl font-semibold">{count(c.value)}</span>
            {count(c.value, 3) > 0 && <span className="ml-2 text-xs font-medium text-red-700">{count(c.value, 3)} high</span>}
          </button>
        ))}
      </div>

      <SecurityOverview
        onTime={(from, to) => setTime({ from, to })}
        onIp={(v) => {
          setIp(v)
          document.getElementById('security-log')?.scrollIntoView({ behavior: 'smooth' })
        }}
      />

      <h2 id="security-log" className="mt-6 text-lg font-semibold tracking-tight">
        Security log
      </h2>
      <form
        className="mt-2 flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setQ(text)
        }}
      >
        <Select value={category} onChange={(e) => setCategory(e.target.value)} aria-label="Category">
          <option value="">All categories</option>
          {securityCategories.map((c) => (
            <option key={c.value} value={c.value}>
              {c.label}
            </option>
          ))}
        </Select>
        <Select value={severity} onChange={(e) => setSeverity(e.target.value)} aria-label="Minimum severity">
          <option value="">Any severity</option>
          <option value="low">Low and above</option>
          <option value="medium">Medium and above</option>
          <option value="high">High only</option>
        </Select>
        <Input value={text} onChange={(e) => setText(e.target.value)} onBlur={() => setQ(text)} placeholder="Search event, user, path, address…" className="min-w-64 flex-1" aria-label="Search the security log" />
        {ip && (
          <button type="button" onClick={() => setIp('')} className="rounded-full bg-slate-100 px-3 py-1 text-xs text-slate-700 hover:bg-slate-200">
            Address {ip} ✕
          </button>
        )}
        {time && (
          <button type="button" onClick={() => setTime(null)} className="rounded-full bg-slate-100 px-3 py-1 text-xs text-slate-700 hover:bg-slate-200">
            {new Date(time.from).toLocaleString()} – {new Date(time.to).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} ✕
          </button>
        )}
      </form>

      <div className="mt-3 overflow-x-auto rounded-xl border border-slate-200 bg-white">
        <table className="w-full text-sm">
          <thead className="border-b border-slate-200 text-left text-xs text-slate-500">
            <tr>
              <th className="px-3 py-2 font-medium">Time</th>
              <th className="px-3 py-2 font-medium">Severity</th>
              <th className="px-3 py-2 font-medium">Event</th>
              <th className="px-3 py-2 font-medium">Who</th>
              <th className="px-3 py-2 font-medium">Address</th>
              <th className="px-3 py-2 font-medium">Request</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100">
            {events.map((e) => (
              <EventRow key={e.id} e={e} open={open === e.id} onToggle={() => setOpen(open === e.id ? null : e.id)} onIp={setIp} />
            ))}
            {log.isSuccess && events.length === 0 && (
              <tr>
                <td colSpan={6} className="px-3 py-6 text-center text-slate-500">
                  Nothing logged that matches.
                </td>
              </tr>
            )}
          </tbody>
        </table>
        {log.hasNextPage && (
          <button
            type="button"
            onClick={() => log.fetchNextPage()}
            disabled={log.isFetchingNextPage}
            className="block w-full border-t border-slate-200 px-4 py-2 text-left text-sm text-brand-700 hover:underline disabled:opacity-50"
          >
            {log.isFetchingNextPage ? 'Loading…' : 'Show older'}
          </button>
        )}
      </div>
      <ErrorText error={log.error} />
    </div>
  )
}

function EventRow({ e, open, onToggle, onIp }: { e: SecurityEvent; open: boolean; onToggle: () => void; onIp: (ip: string) => void }) {
  const who = e.actor ? e.actor.displayName || e.actor.email : e.actorType === 'system' ? 'ProWiki' : 'Anonymous'
  return (
    <>
      <tr className="cursor-pointer align-top hover:bg-slate-50" onClick={onToggle} aria-expanded={open}>
        <td className="whitespace-nowrap px-3 py-2 text-slate-600" title={e.occurredAt}>
          {new Date(e.occurredAt).toLocaleString()}
        </td>
        <td className="px-3 py-2">
          <span className={clsx('rounded px-1.5 py-0.5 text-xs font-medium', severityStyle[e.severity])}>{e.severity}</span>
        </td>
        <td className="px-3 py-2">
          <span className="block">{e.message || e.event}</span>
          <span className="font-mono text-xs text-slate-500">{e.event}</span>
        </td>
        <td className="px-3 py-2">
          {who}
          {e.actor && e.actor.email !== who && <span className="block text-xs text-slate-500">{e.actor.email}</span>}
        </td>
        <td className="px-3 py-2">
          {e.ip && (
            <button
              type="button"
              className="font-mono text-xs text-brand-700 hover:underline"
              title="Show only this address"
              onClick={(ev) => {
                ev.stopPropagation()
                onIp(e.ip)
              }}
            >
              {e.ip}
            </button>
          )}
        </td>
        <td className="max-w-xs truncate px-3 py-2 font-mono text-xs text-slate-600" title={`${e.method} ${e.path}`}>
          {e.method} {e.path}
        </td>
      </tr>
      {open && (
        <tr className="bg-slate-50">
          <td colSpan={6} className="px-3 py-3">
            <dl className="grid gap-x-4 gap-y-1 text-xs sm:grid-cols-[8rem_1fr]">
              <dt className="text-slate-500">Category</dt>
              <dd>{e.category}</dd>
              {e.userAgent && (
                <>
                  <dt className="text-slate-500">User agent</dt>
                  <dd className="break-all">{e.userAgent}</dd>
                </>
              )}
              {e.requestId && (
                <>
                  <dt className="text-slate-500">Request id</dt>
                  <dd className="font-mono">{e.requestId}</dd>
                </>
              )}
            </dl>
            <pre className="mt-2 max-h-80 overflow-auto rounded bg-white p-2 text-xs text-slate-700 ring-1 ring-slate-200">{JSON.stringify(e.details, null, 2)}</pre>
          </td>
        </tr>
      )}
    </>
  )
}
