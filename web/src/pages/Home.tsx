import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { CalendarClock, CircleCheck, FolderKanban } from 'lucide-react'
import { ActivityFeed } from '../components/ActivityFeed'
import { PriorityIcon, StatusPill, TypeIcon } from '../components/ItemBits'
import { api, type Item, type Meta, type PendingApproval, type WheelEvent } from '../lib/api'
import { meQuery } from '../lib/session'
import { spacesQuery } from '../lib/spaces'
import { SpaceTypeName } from '../components/SpaceTypeName'
import { useBranding } from '../lib/branding'

const myWorkQuery = 'assignee = me() AND category != done ORDER BY due ASC, priority DESC'

function isoDate(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Start page: what needs the user's attention, then their spaces. */
export function Home() {
  const [now] = useState(() => new Date())
  const meta = useQuery({ queryKey: ['meta'], queryFn: () => api<Meta>('/meta') })
  const me = useQuery(meQuery)
  const approvals = useQuery({ queryKey: ['approvals'], queryFn: () => api<{ approvals?: PendingApproval[] }>('/approvals') })
  const work = useQuery({
    queryKey: ['items', 'home', myWorkQuery],
    queryFn: () => api<{ items: Item[] }>(`/items?limit=8&q=${encodeURIComponent(myWorkQuery)}`),
  })
  const year = now.getFullYear()
  const wheel = useQuery({
    queryKey: ['wheel', 'home', year],
    queryFn: async () => {
      const [a, b] = await Promise.all([year, year + 1].map((y) => api<{ events: WheelEvent[] }>(`/wheel?year=${y}`)))
      return [...a.events, ...b.events]
    },
  })
  const spaces = useQuery(spacesQuery)
  const pending = approvals.data?.approvals ?? []
  const from = isoDate(now)
  const upcoming = (wheel.data ?? []).filter((e) => !e.done && e.date >= from).sort((a, b) => a.date.localeCompare(b.date)).slice(0, 6)
  const name = me.data?.user.displayName
  const { name: appName } = useBranding()
  const attention = (work.data?.items.length ?? 0) + pending.length

  return (
    <div className="mx-auto max-w-5xl">
      <section className="hero relative overflow-hidden rounded-2xl bg-brand-600 p-6 text-white shadow-lg sm:p-8" aria-label="Today">
        <p className="text-sm text-white/70">{now.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' })}</p>
        <h1 className="mt-3 text-3xl leading-tight font-bold tracking-tight sm:text-5xl">
          {name ? `Hi ${name.split(/[\s@]/)[0]},` : `Welcome to ${appName}.`}
          <br />
          {attention > 0 ? (
            <>
              <span className="text-[var(--pop)]">
                {attention} {attention === 1 ? 'thing' : 'things'}
              </span>{' '}
              {attention === 1 ? 'needs' : 'need'} you.
            </>
          ) : (
            <span className="text-[var(--pop)]">you are all caught up.</span>
          )}
        </h1>
        <p className="mt-3 max-w-xl text-sm text-white/75">Your work, upcoming compliance activities, recent changes and spaces in one place.</p>
      </section>

      {pending.length > 0 && (
        <section className="mt-6 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm" aria-label="Waiting for your approval">
          <h2 className="font-medium">Waiting for your approval</h2>
          <ul className="mt-2 space-y-1">
            {pending.map((a) => (
              <li key={a.pageId} className="flex flex-wrap gap-x-2">
                <a href={`/spaces/${a.spaceKey}/pages/${a.pageId}`} className="font-medium text-brand-700 hover:underline">
                  {a.title}
                </a>
                <span className="text-slate-600">
                  {a.spaceKey} · changes by {a.authorName || 'someone'} · {new Date(a.submittedAt).toLocaleDateString()}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}

      <div className="mt-6 grid grid-cols-1 gap-6 lg:grid-cols-5">
        <section className="rounded-lg border border-slate-200 bg-white lg:col-span-3" aria-label="My open work">
          <h2 className="flex items-center gap-2 border-b border-slate-200 px-4 py-3 font-medium">
            <CircleCheck className="size-4 text-brand-600" aria-hidden /> My open work
          </h2>
          {work.data?.items.length === 0 && <p className="px-4 py-6 text-sm text-slate-500">Nothing assigned to you. Nice.</p>}
          <ul className="divide-y divide-slate-100">
            {work.data?.items.map((it) => (
              <li key={it.id}>
                <Link
                  to="/spaces/$key/items/$itemKey"
                  params={{ key: it.spaceKey, itemKey: it.key }}
                  className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-sm hover:bg-slate-50 sm:flex-nowrap"
                >
                  <TypeIcon color={it.typeColor} name={it.typeName} />
                  <span className="w-16 shrink-0 font-mono text-xs text-slate-500">{it.key}</span>
                  <span className="order-last min-w-0 basis-full truncate sm:order-none sm:basis-auto sm:flex-1">{it.title}</span>
                  <PriorityIcon priority={it.priority} />
                  <StatusPill name={it.statusName} category={it.statusCategory} />
                  {it.dueDate && <span className={it.dueDate < from ? 'text-xs text-red-600' : 'text-xs text-slate-500'}>{it.dueDate}</span>}
                </Link>
              </li>
            ))}
          </ul>
        </section>

        <section className="rounded-lg border border-slate-200 bg-white lg:col-span-2" aria-label="Coming up">
          <h2 className="flex items-center gap-2 border-b border-slate-200 px-4 py-3 font-medium">
            <CalendarClock className="size-4 text-brand-600" aria-hidden /> Coming up
          </h2>
          {wheel.data && upcoming.length === 0 && <p className="px-4 py-6 text-sm text-slate-500">No planned activities or reviews.</p>}
          <ul className="divide-y divide-slate-100">
            {upcoming.map((e, i) => (
              <li key={i} className="flex items-baseline gap-3 px-4 py-2.5 text-sm">
                <span className="w-20 shrink-0 text-xs text-slate-500">{e.date}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate">{e.title}</span>
                  <span className="text-xs text-slate-500">
                    {e.spaceKey} · {e.kind === 'recurrence' ? e.category || 'Recurring' : e.kind === 'page_review' ? 'Page review' : e.kind === 'risk_review' ? 'Risk review' : e.kind === 'control_evidence' ? 'Control evidence' : 'Contract'}
                  </span>
                </span>
              </li>
            ))}
          </ul>
          <Link to="/wheel" className="block border-t border-slate-200 px-4 py-2 text-sm text-brand-700 hover:underline">
            Open the annual wheel
          </Link>
        </section>
      </div>

      <div className="mt-6">
        <ActivityFeed />
      </div>

      <section className="mt-6" aria-label="Spaces">
        <h2 className="flex items-center gap-2 font-medium">
          <FolderKanban className="size-4 text-brand-600" aria-hidden /> Spaces
        </h2>
        <ul className="mt-3 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {spaces.data?.spaces.map((s) => (
            <li key={s.id}>
              <Link to="/spaces/$key" params={{ key: s.key }} className="block h-full rounded-lg border border-slate-200 bg-white p-4 transition hover:-translate-y-0.5 hover:border-brand-500">
                <div className="flex items-center gap-2">
                  <span className="rounded-md bg-brand-50 px-1.5 py-0.5 font-mono text-xs font-semibold text-brand-700">{s.key}</span>
                  <span className="font-medium">{s.name}</span>
                </div>
                <div className="mt-1 text-xs text-slate-500"><SpaceTypeName type={s.type} /></div>
                {s.description && <p className="mt-2 line-clamp-2 text-sm text-slate-600">{s.description}</p>}
              </Link>
            </li>
          ))}
        </ul>
      </section>

      <p className="mt-8 text-xs text-slate-400" data-testid="server-status">
        {meta.isPending && 'Connecting…'}
        {meta.isError && 'Server unreachable'}
        {meta.data && <ServerVersion meta={meta.data} />}
      </p>
    </div>
  )
}

const sourceRepo = 'https://github.com/clbi/ProWiki'

function when(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/** Which build is running: version (linked to its commit), build time and process start. */
function ServerVersion({ meta }: { meta: Meta }) {
  return (
    <>
      {meta.name}{' '}
      {meta.commit ? (
        <a href={`${sourceRepo}/commit/${meta.commit}`} target="_blank" rel="noreferrer" className="font-mono hover:underline" title={meta.commit}>
          {meta.version}
        </a>
      ) : (
        meta.version
      )}
      {meta.builtAt && ` · built ${when(meta.builtAt)}`}
      {meta.startedAt && ` · running since ${when(meta.startedAt)}`}
    </>
  )
}
