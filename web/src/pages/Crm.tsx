import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, Building2, CalendarClock, CircleAlert, Plus, Search, ThumbsDown, Trophy, Trash2, User } from 'lucide-react'
import { useState, type DragEvent } from 'react'
import {
  ActivityPanel,
  ActivityRow,
  Avatar,
  ContactForm,
  CrmShell,
  DealForm,
  Due,
  Meta,
  OrgForm,
} from '../components/CrmBits'
import { EraseContactDialog } from '../components/CrmErasure'
import { crmKeys, kindIcon, stagesQuery, useCrm, useCrmMutation, useCrmRole } from '../lib/crmData'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { CrmActivity, CrmContact, CrmDeal, CrmDealInput, CrmOrganization, CrmStage } from '../lib/api.gen'
import { columns, crmAllows, daysSince, money, positionAt, totals } from '../lib/crm'

function useDeals(params: string) {
  const { key, base } = useCrm()
  return useQuery({ queryKey: crmKeys(key).deals(params), queryFn: () => api<{ deals: CrmDeal[] }>(`${base}/deals?${params}`).then((r) => r.deals) })
}

function useMoveDeal() {
  const { base } = useCrm()
  return useCrmMutation(({ id, ...body }: CrmDealInput & { id: string }) => api<CrmDeal>(`${base}/deals/${id}`, { method: 'PATCH', body: JSON.stringify(body) }))
}

/** The pipeline: open deals as cards in stage columns. Drag a card to
 * move it, or onto Won or Lost to close it. */
export function CrmPipeline() {
  const { key } = useCrm()
  const role = useCrmRole()
  const canEdit = crmAllows(role, 'editor')
  const [mine, setMine] = useState(false)
  const [q, setQ] = useState('')
  const [adding, setAdding] = useState<string | null>(null)
  const stages = useQuery(stagesQuery(key))
  const deals = useDeals(`status=open${mine ? '&owner=me' : ''}${q ? '&q=' + encodeURIComponent(q) : ''}`)
  const move = useMoveDeal()
  const [dragging, setDragging] = useState<CrmDeal | null>(null)
  const [drop, setDrop] = useState<{ stage: string; index: number } | 'won' | 'lost' | null>(null)
  const cols = columns(stages.data ?? [], deals.data ?? [])
  const open = deals.data ?? []

  function dropOn(e: DragEvent, stage: CrmStage, cards: CrmDeal[]) {
    e.preventDefault()
    const d = dragging
    const target = drop
    setDragging(null)
    setDrop(null)
    if (!d || !target || typeof target === 'string') return
    const others = cards.filter((c) => c.id !== d.id)
    const before = cards.slice(0, target.index).filter((c) => c.id === d.id).length
    const position = positionAt(others, Math.min(target.index - before, others.length))
    if (d.stage.id === stage.id && Math.abs(position - d.position) < 1e-9) return
    move.mutate({ id: d.id, stageId: stage.id, position })
  }
  function close(e: DragEvent, status: 'won' | 'lost') {
    e.preventDefault()
    const d = dragging
    setDragging(null)
    setDrop(null)
    if (d) move.mutate({ id: d.id, status })
  }

  return (
    <CrmShell
      tab="pipeline"
      actions={
        canEdit && (
          <Button onClick={() => setAdding('')} className="bg-teal-700 hover:bg-teal-800">
            <Plus className="size-4" aria-hidden /> New deal
          </Button>
        )
      }
    >
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2">
        <Stat label="Open deals" value={String(open.length)} />
        <Stat label="Pipeline value" value={totals(open)} />
        <Stat label="Weighted forecast" value={totals(open, true)} hint="Value × stage probability" />
        <div className="ml-auto flex items-center gap-2">
          <div className="relative">
            <Search className="pointer-events-none absolute top-2 left-2.5 size-4 text-slate-400" aria-hidden />
            <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter deals" className="w-48 pl-8" aria-label="Filter deals" />
          </div>
          <Select value={mine ? 'mine' : 'all'} onChange={(e) => setMine(e.target.value === 'mine')} aria-label="Whose deals">
            <option value="all">Everyone's deals</option>
            <option value="mine">My deals</option>
          </Select>
        </div>
      </div>
      {adding !== null && (
        <div className="mt-4 max-w-3xl">
          <DealForm stageId={adding || undefined} onDone={() => setAdding(null)} />
        </div>
      )}
      <ErrorText error={move.error ?? deals.error ?? stages.error} />
      <div className="mt-4 flex gap-3 overflow-x-auto pb-4">
        {cols.map(({ stage, deals: cards }) => {
          const sum = totals(cards)
          return (
            <section
              key={stage.id}
              aria-label={stage.name}
              className={clsx(
                'flex w-72 shrink-0 flex-col rounded-xl bg-slate-100/80 ring-1 ring-slate-200',
                dragging && typeof drop === 'object' && drop?.stage === stage.id && 'ring-2 ring-teal-500',
              )}
              onDragOver={(e) => {
                if (!dragging) return
                e.preventDefault()
                if (typeof drop !== 'object' || drop?.stage !== stage.id) setDrop({ stage: stage.id, index: cards.length })
              }}
              onDrop={(e) => dropOn(e, stage, cards)}
            >
              <header className="px-3 pt-3 pb-2">
                <div className="flex items-baseline gap-2">
                  <h2 className="truncate text-sm font-semibold text-slate-800">{stage.name}</h2>
                  <span className="text-xs text-slate-500">{cards.length}</span>
                  {canEdit && (
                    <button onClick={() => setAdding(stage.id)} className="ml-auto rounded p-0.5 text-slate-400 hover:bg-white hover:text-teal-700" title={`New deal in ${stage.name}`}>
                      <Plus className="size-4" aria-hidden />
                      <span className="sr-only">New deal in {stage.name}</span>
                    </button>
                  )}
                </div>
                <p className="text-xs text-slate-500">{cards.length ? sum : '—'}</p>
                <div className="mt-1.5 h-1 rounded-full bg-slate-200" title={`${stage.probability}% win probability`}>
                  <div className="h-1 rounded-full bg-teal-600" style={{ width: `${stage.probability}%` }} />
                </div>
              </header>
              <ol className="flex min-h-24 flex-1 flex-col gap-2 px-2 pb-2">
                {cards.map((d, i) => (
                  <li
                    key={d.id}
                    onDragOver={(e) => {
                      if (!dragging) return
                      e.preventDefault()
                      e.stopPropagation()
                      const r = e.currentTarget.getBoundingClientRect()
                      const index = e.clientY < r.top + r.height / 2 ? i : i + 1
                      if (typeof drop !== 'object' || drop?.stage !== stage.id || drop.index !== index) setDrop({ stage: stage.id, index })
                    }}
                    className={clsx(
                      typeof drop === 'object' && drop?.stage === stage.id && drop.index === i && dragging && 'border-t-2 border-teal-600 pt-1',
                      typeof drop === 'object' && drop?.stage === stage.id && drop.index === i + 1 && i === cards.length - 1 && dragging && 'border-b-2 border-teal-600 pb-1',
                    )}
                  >
                    <DealCard deal={d} draggable={canEdit} onDragStart={() => setDragging(d)} onDragEnd={() => { setDragging(null); setDrop(null) }} />
                  </li>
                ))}
              </ol>
            </section>
          )
        })}
      </div>
      {dragging && (
        <div className="fixed inset-x-0 bottom-0 z-20 flex justify-center gap-3 bg-gradient-to-t from-white via-white/90 to-transparent p-4">
          {(['won', 'lost'] as const).map((s) => (
            <div
              key={s}
              onDragOver={(e) => {
                e.preventDefault()
                if (drop !== s) setDrop(s)
              }}
              onDragLeave={() => setDrop(null)}
              onDrop={(e) => close(e, s)}
              className={clsx(
                'flex w-48 items-center justify-center gap-2 rounded-xl border-2 border-dashed py-4 text-sm font-semibold',
                s === 'won' ? 'border-emerald-400 text-emerald-700' : 'border-rose-300 text-rose-700',
                drop === s && (s === 'won' ? 'bg-emerald-50' : 'bg-rose-50'),
              )}
            >
              {s === 'won' ? <Trophy className="size-4" aria-hidden /> : <ThumbsDown className="size-4" aria-hidden />}
              {s === 'won' ? 'Won' : 'Lost'}
            </div>
          ))}
        </div>
      )}
    </CrmShell>
  )
}

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div title={hint}>
      <p className="text-xs text-slate-500">{label}</p>
      <p className="text-base font-semibold text-slate-900 tabular-nums">{value}</p>
    </div>
  )
}

function DealCard({ deal: d, draggable, onDragStart, onDragEnd }: { deal: CrmDeal; draggable: boolean; onDragStart: () => void; onDragEnd: () => void }) {
  const { key } = useCrm()
  const next = d.nextActivity
  const NextIcon = next ? kindIcon[next.kind] : CircleAlert
  const idle = daysSince(d.updatedAt)
  return (
    <article
      draggable={draggable}
      onDragStart={(e) => {
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('text/plain', d.id)
        onDragStart()
      }}
      onDragEnd={onDragEnd}
      className={clsx('rounded-lg border border-slate-200 bg-white p-2.5 shadow-xs', draggable && 'cursor-grab active:cursor-grabbing')}
    >
      <div className="flex items-start gap-2">
        <Link to="/spaces/$key/crm/deals/$id" params={{ key, id: d.id }} draggable={false} className="min-w-0 flex-1 text-sm font-medium text-slate-900 hover:text-teal-800">
          {d.title}
        </Link>
        <Avatar user={d.owner} />
      </div>
      <p className="mt-0.5 text-sm font-semibold text-teal-900 tabular-nums">{money(d.value, d.currency)}</p>
      <div className="mt-1 flex flex-col gap-0.5">
        {d.organization && <Meta icon={Building2}>{d.organization.name}</Meta>}
        {d.contact && <Meta icon={User}>{d.contact.name}</Meta>}
      </div>
      <div className={clsx('mt-2 flex items-center gap-1 border-t border-slate-100 pt-1.5 text-xs', next ? 'text-slate-600' : 'text-amber-700')}>
        <NextIcon className="size-3 shrink-0" aria-hidden />
        <span className="min-w-0 flex-1 truncate">{next ? next.subject : 'No next step'}</span>
        {next && <Due a={{ dueAt: next.dueAt, done: false }} />}
        {!next && idle >= 14 && <span title="Days since the deal last changed">{idle} d idle</span>}
      </div>
    </article>
  )
}

/** All deals as a table, by status. */
export function CrmDeals() {
  const { key } = useCrm()
  const [status, setStatus] = useState<'open' | 'won' | 'lost' | ''>('open')
  const [q, setQ] = useState('')
  const deals = useDeals(`status=${status}${q ? '&q=' + encodeURIComponent(q) : ''}`)
  const list = deals.data ?? []
  return (
    <CrmShell tab="deals">
      <div className="flex flex-wrap items-center gap-2">
        <Select value={status} onChange={(e) => setStatus(e.target.value as typeof status)} aria-label="Status">
          <option value="open">Open</option>
          <option value="won">Won</option>
          <option value="lost">Lost</option>
          <option value="">All</option>
        </Select>
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search title, organization or contact" className="w-72" aria-label="Search deals" />
        <p className="ml-auto text-sm text-slate-600">
          {list.length} deals · {totals(list)}
        </p>
      </div>
      <Table head={['Deal', 'Value', 'Stage', 'Organization', 'Contact', 'Owner', 'Expected close', 'Status']}>
        {list.map((d) => (
          <tr key={d.id} className="border-t border-slate-100">
            <td className="px-3 py-2">
              <Link to="/spaces/$key/crm/deals/$id" params={{ key, id: d.id }} className="font-medium text-teal-900 hover:underline">
                {d.title}
              </Link>
            </td>
            <td className="px-3 py-2 tabular-nums">{money(d.value, d.currency)}</td>
            <td className="px-3 py-2">{d.stage.name}</td>
            <td className="px-3 py-2">{d.organization && <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: d.organization.id }} className="hover:underline">{d.organization.name}</Link>}</td>
            <td className="px-3 py-2">{d.contact && <Link to="/spaces/$key/crm/contacts/$id" params={{ key, id: d.contact.id }} className="hover:underline">{d.contact.name}</Link>}</td>
            <td className="px-3 py-2">{d.owner?.displayName}</td>
            <td className="px-3 py-2">{d.expectedClose}</td>
            <td className="px-3 py-2">
              <StatusBadge status={d.status} />
            </td>
          </tr>
        ))}
      </Table>
      {list.length === 0 && !deals.isLoading && <Empty>No deals here yet.</Empty>}
    </CrmShell>
  )
}

function StatusBadge({ status }: { status: CrmDeal['status'] }) {
  return (
    <span
      className={clsx(
        'inline-flex rounded-full px-2 py-0.5 text-xs font-medium',
        status === 'open' && 'bg-sky-50 text-sky-800',
        status === 'won' && 'bg-emerald-50 text-emerald-800',
        status === 'lost' && 'bg-rose-50 text-rose-800',
      )}
    >
      {status === 'open' ? 'Open' : status === 'won' ? 'Won' : 'Lost'}
    </span>
  )
}

function Table({ head, children }: { head: string[]; children: React.ReactNode }) {
  return (
    <div className="mt-4 overflow-x-auto">
      <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
        <thead className="bg-slate-50 text-left text-xs text-slate-500 uppercase">
          <tr>
            {head.map((h) => (
              <th key={h} className="px-3 py-2 font-semibold whitespace-nowrap">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  )
}

function Empty({ children }: { children: React.ReactNode }) {
  return <p className="mt-6 text-center text-sm text-slate-500">{children}</p>
}

export function CrmOrganizations() {
  const { key, base } = useCrm()
  const canEdit = crmAllows(useCrmRole(), 'editor')
  const [q, setQ] = useState('')
  const [adding, setAdding] = useState(false)
  const nav = useNavigate()
  const orgs = useQuery({
    queryKey: crmKeys(key).orgs(q),
    queryFn: () => api<{ organizations: CrmOrganization[] }>(`${base}/organizations?q=${encodeURIComponent(q)}`).then((r) => r.organizations),
  })
  return (
    <CrmShell
      tab="organizations"
      actions={
        canEdit && (
          <Button onClick={() => setAdding(true)} className="bg-teal-700 hover:bg-teal-800">
            <Plus className="size-4" aria-hidden /> New organization
          </Button>
        )
      }
    >
      <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search organizations" className="w-72" aria-label="Search organizations" />
      {adding && (
        <div className="mt-4 max-w-3xl">
          <OrgForm onDone={(o) => (o ? nav({ to: base + '/organizations/$id', params: { key, id: o.id } }) : setAdding(false))} />
        </div>
      )}
      <Table head={['Organization', 'Website', 'Phone', 'Contacts', 'Open deals', 'Owner']}>
        {orgs.data?.map((o) => (
          <tr key={o.id} className="border-t border-slate-100">
            <td className="px-3 py-2">
              <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: o.id }} className="font-medium text-teal-900 hover:underline">
                {o.name}
              </Link>
            </td>
            <td className="px-3 py-2">{o.website}</td>
            <td className="px-3 py-2">{o.phone}</td>
            <td className="px-3 py-2 tabular-nums">{o.contacts}</td>
            <td className="px-3 py-2 tabular-nums">{o.openDeals}</td>
            <td className="px-3 py-2">{o.owner?.displayName}</td>
          </tr>
        ))}
      </Table>
      {orgs.data?.length === 0 && <Empty>No organizations yet.</Empty>}
    </CrmShell>
  )
}

export function CrmContacts() {
  const { key, base } = useCrm()
  const canEdit = crmAllows(useCrmRole(), 'editor')
  const [q, setQ] = useState('')
  const [adding, setAdding] = useState(false)
  const nav = useNavigate()
  const contacts = useQuery({
    queryKey: crmKeys(key).contacts(q),
    queryFn: () => api<{ contacts: CrmContact[] }>(`${base}/contacts?q=${encodeURIComponent(q)}`).then((r) => r.contacts),
  })
  return (
    <CrmShell
      tab="contacts"
      actions={
        canEdit && (
          <Button onClick={() => setAdding(true)} className="bg-teal-700 hover:bg-teal-800">
            <Plus className="size-4" aria-hidden /> New contact
          </Button>
        )
      }
    >
      <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search name, email or organization" className="w-72" aria-label="Search contacts" />
      {adding && (
        <div className="mt-4 max-w-3xl">
          <ContactForm onDone={(c) => (c ? nav({ to: base + '/contacts/$id', params: { key, id: c.id } }) : setAdding(false))} />
        </div>
      )}
      <ContactTable contacts={contacts.data ?? []} />
      {contacts.data?.length === 0 && <Empty>No contacts yet.</Empty>}
    </CrmShell>
  )
}

function ContactTable({ contacts }: { contacts: CrmContact[] }) {
  const { key } = useCrm()
  return (
    <Table head={['Name', 'Job title', 'Organization', 'Email', 'Phone', 'Open deals']}>
      {contacts.map((c) => (
        <tr key={c.id} className="border-t border-slate-100">
          <td className="px-3 py-2">
            <Link to="/spaces/$key/crm/contacts/$id" params={{ key, id: c.id }} className="font-medium text-teal-900 hover:underline">
              {c.name}
            </Link>
          </td>
          <td className="px-3 py-2">{c.jobTitle}</td>
          <td className="px-3 py-2">{c.organization && <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: c.organization.id }} className="hover:underline">{c.organization.name}</Link>}</td>
          <td className="px-3 py-2">{c.email && <a href={`mailto:${c.email}`} className="hover:underline">{c.email}</a>}</td>
          <td className="px-3 py-2">{c.phone && <a href={`tel:${c.phone}`} className="hover:underline">{c.phone}</a>}</td>
          <td className="px-3 py-2 tabular-nums">{c.openDeals}</td>
        </tr>
      ))}
    </Table>
  )
}

/** Planned activities, mine or everyone's, overdue first. */
export function CrmActivities() {
  const { key, base } = useCrm()
  const canEdit = crmAllows(useCrmRole(), 'editor')
  const [who, setWho] = useState<'me' | ''>('me')
  const [open, setOpen] = useState(true)
  const params = `owner=${who}&open=${open}`
  const list = useQuery({ queryKey: crmKeys(key).activities(params), queryFn: () => api<{ activities: CrmActivity[] }>(`${base}/activities?${params}`).then((r) => r.activities) })
  return (
    <CrmShell tab="activities">
      <div className="flex flex-wrap gap-2">
        <Select value={who} onChange={(e) => setWho(e.target.value as 'me' | '')} aria-label="Whose activities">
          <option value="me">My activities</option>
          <option value="">Everyone's activities</option>
        </Select>
        <Select value={open ? 'open' : 'all'} onChange={(e) => setOpen(e.target.value === 'open')} aria-label="Which activities">
          <option value="open">Planned</option>
          <option value="all">Planned and done</option>
        </Select>
      </div>
      <ul className="mt-4 max-w-3xl space-y-1.5">
        {list.data?.map((a) => (
          <ActivityRow key={a.id} a={a} canEdit={canEdit} showLinks />
        ))}
      </ul>
      {list.data?.length === 0 && <Empty>Nothing planned. Plan activities from a deal, contact or organization.</Empty>}
    </CrmShell>
  )
}

/** Pipeline stages for CRM managers: names, order and win probability. */
export function CrmStages() {
  const { key, base } = useCrm()
  const stages = useQuery(stagesQuery(key))
  const [name, setName] = useState('')
  const add = useCrmMutation((body: { name: string; probability: number }) => api<CrmStage>(base + '/stages', { method: 'POST', body: JSON.stringify(body) }), () => setName(''))
  const update = useCrmMutation(({ id, ...body }: { id: string; name?: string; position?: number; probability?: number }) =>
    api<CrmStage>(`${base}/stages/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  )
  const del = useCrmMutation((id: string) => api<void>(`${base}/stages/${id}`, { method: 'DELETE' }))
  const list = stages.data ?? []
  // Swapping renumbers the whole list, so equal positions cannot get stuck.
  function swap(i: number, j: number) {
    list.forEach((s, k) => {
      const want = k === i ? j : k === j ? i : k
      if (s.position !== want) update.mutate({ id: s.id, position: want })
    })
  }
  return (
    <CrmShell tab="stages">
      <p className="max-w-2xl text-sm text-slate-600">
        Deals move left to right through these stages. The win probability weighs each deal in the forecast. A stage can be deleted once it holds no deals.
      </p>
      <ol className="mt-4 max-w-2xl space-y-2">
        {list.map((s, i) => (
          <li key={s.id} className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white p-2">
            <div className="flex flex-col">
              <button disabled={i === 0} onClick={() => swap(i, i - 1)} className="rounded p-0.5 text-slate-500 hover:bg-slate-100 disabled:opacity-30" title="Move up">
                <ArrowUp className="size-3.5" aria-hidden />
                <span className="sr-only">Move {s.name} up</span>
              </button>
              <button disabled={i === list.length - 1} onClick={() => swap(i, i + 1)} className="rounded p-0.5 text-slate-500 hover:bg-slate-100 disabled:opacity-30" title="Move down">
                <ArrowDown className="size-3.5" aria-hidden />
                <span className="sr-only">Move {s.name} down</span>
              </button>
            </div>
            <Input
              defaultValue={s.name}
              aria-label="Stage name"
              className="flex-1"
              onBlur={(e) => e.target.value.trim() && e.target.value !== s.name && update.mutate({ id: s.id, name: e.target.value })}
            />
            <label className="flex items-center gap-1 text-sm text-slate-600">
              <Input
                type="number"
                min={0}
                max={100}
                defaultValue={s.probability}
                aria-label={`${s.name} win probability`}
                className="w-20"
                onBlur={(e) => Number(e.target.value) !== s.probability && update.mutate({ id: s.id, probability: Number(e.target.value) })}
              />
              %
            </label>
            <span className="w-16 text-right text-xs text-slate-500">{s.openDeals} open</span>
            <button onClick={() => del.mutate(s.id)} className="rounded p-1 text-slate-400 hover:bg-red-50 hover:text-red-600" title="Delete stage">
              <Trash2 className="size-4" aria-hidden />
              <span className="sr-only">Delete {s.name}</span>
            </button>
          </li>
        ))}
      </ol>
      <form
        className="mt-3 flex max-w-2xl gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          add.mutate({ name, probability: 50 })
        }}
      >
        <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="New stage" required className="flex-1" aria-label="New stage" />
        <Button type="submit" className="bg-teal-700 hover:bg-teal-800">
          Add stage
        </Button>
      </form>
      <div className="mt-2">
        <ErrorText error={add.error ?? update.error ?? del.error} />
      </div>
    </CrmShell>
  )
}

/** A deal with its details, status actions and activity timeline. */
export function CrmDealScreen({ id }: { id: string }) {
  const { key, base } = useCrm()
  const role = useCrmRole()
  const canEdit = crmAllows(role, 'editor')
  const nav = useNavigate()
  const deal = useQuery({ queryKey: crmKeys(key).deal(id), queryFn: () => api<CrmDeal>(`${base}/deals/${id}`) })
  const stages = useQuery(stagesQuery(key))
  const [editing, setEditing] = useState(false)
  const [lostReason, setLostReason] = useState('')
  const [losing, setLosing] = useState(false)
  const save = useMoveDeal()
  const del = useCrmMutation(() => api<void>(`${base}/deals/${id}`, { method: 'DELETE' }), () => nav({ to: '/spaces/$key/crm', params: { key } }))
  const d = deal.data
  if (!d) return <CrmShell tab="deals">{deal.error ? <ErrorText error={deal.error} /> : null}</CrmShell>
  const stageIndex = (stages.data ?? []).findIndex((s) => s.id === d.stage.id)
  return (
    <CrmShell tab="deals">
      <div className="flex flex-wrap items-start gap-3">
        <div className="min-w-0 flex-1">
          <h2 className="text-2xl font-semibold tracking-tight">{d.title}</h2>
          <p className="mt-0.5 text-lg font-semibold text-teal-900 tabular-nums">
            {money(d.value, d.currency)} <StatusBadge status={d.status} />
          </p>
        </div>
        {canEdit && d.status === 'open' && (
          <div className="flex gap-2">
            <Button onClick={() => save.mutate({ id, status: 'won' })} className="bg-emerald-600 hover:bg-emerald-700">
              <Trophy className="size-4" aria-hidden /> Won
            </Button>
            <Button variant="secondary" onClick={() => setLosing(true)} className="text-rose-700">
              <ThumbsDown className="size-4" aria-hidden /> Lost
            </Button>
          </div>
        )}
        {canEdit && d.status !== 'open' && (
          <Button variant="secondary" onClick={() => save.mutate({ id, status: 'open' })}>
            Reopen
          </Button>
        )}
      </div>
      {losing && (
        <form
          className="mt-3 flex max-w-xl gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate({ id, status: 'lost', lostReason })
            setLosing(false)
          }}
        >
          <Input autoFocus value={lostReason} onChange={(e) => setLostReason(e.target.value)} placeholder="Why was it lost? (optional)" className="flex-1" aria-label="Lost reason" />
          <Button type="submit" className="bg-rose-600 hover:bg-rose-700">
            Mark as lost
          </Button>
        </form>
      )}
      {d.status === 'lost' && d.lostReason && <p className="mt-2 text-sm text-rose-800">Lost: {d.lostReason}</p>}
      {/* Stage path: click a stage to move the deal there. */}
      <ol className="mt-4 flex overflow-x-auto rounded-lg border border-slate-200 bg-white text-xs" aria-label="Stage">
        {stages.data?.map((s, i) => (
          <li key={s.id} className="min-w-24 flex-1">
            <button
              disabled={!canEdit || d.status !== 'open' || s.id === d.stage.id}
              onClick={() => save.mutate({ id, stageId: s.id })}
              className={clsx(
                'w-full truncate px-2 py-2 text-center',
                i < stageIndex && 'bg-teal-50 text-teal-800',
                i === stageIndex && 'bg-teal-700 font-semibold text-white',
                i > stageIndex && 'text-slate-500 hover:bg-slate-50',
              )}
              aria-current={i === stageIndex ? 'step' : undefined}
            >
              {s.name}
            </button>
          </li>
        ))}
      </ol>
      <ErrorText error={save.error ?? del.error} />
      <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <aside className="space-y-4">
          {editing ? (
            <DealForm deal={d} onDone={() => setEditing(false)} />
          ) : (
            <dl className="space-y-3 rounded-xl border border-slate-200 bg-white p-4 text-sm">
              <Row label="Organization">{d.organization ? <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: d.organization.id }} className="text-teal-800 hover:underline">{d.organization.name}</Link> : '—'}</Row>
              <Row label="Contact person">{d.contact ? <Link to="/spaces/$key/crm/contacts/$id" params={{ key, id: d.contact.id }} className="text-teal-800 hover:underline">{d.contact.name}</Link> : '—'}</Row>
              <Row label="Owner">{d.owner?.displayName ?? '—'}</Row>
              <Row label="Expected close">{d.expectedClose ?? '—'}</Row>
              <Row label="Win probability">{d.status === 'open' ? `${d.probability}%` : '—'}</Row>
              <Row label="Created">{new Date(d.createdAt).toLocaleDateString('sv-SE')}</Row>
              {d.closedAt && <Row label="Closed">{new Date(d.closedAt).toLocaleDateString('sv-SE')}</Row>}
              {d.notes && <Row label="Notes"><span className="whitespace-pre-wrap">{d.notes}</span></Row>}
              {canEdit && (
                <div className="flex gap-2 pt-1">
                  <Button variant="secondary" onClick={() => setEditing(true)}>
                    Edit
                  </Button>
                  {crmAllows(role, 'manager') && (
                    <Button variant="danger" onClick={() => confirm(`Delete the deal "${d.title}" and its activities?`) && del.mutate(undefined)}>
                      Delete
                    </Button>
                  )}
                </div>
              )}
            </dl>
          )}
        </aside>
        <div>
          <h3 className="mb-2 flex items-center gap-1.5 text-sm font-semibold text-slate-800">
            <CalendarClock className="size-4" aria-hidden /> Activities
          </h3>
          <ActivityPanel filter={`deal=${id}`} link={{ dealId: id }} />
        </div>
      </div>
    </CrmShell>
  )
}

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <dt className="text-xs font-medium text-slate-500">{label}</dt>
      <dd className="mt-0.5 text-slate-900">{children}</dd>
    </div>
  )
}

function MiniDeals({ params }: { params: string }) {
  const { key } = useCrm()
  const deals = useDeals(params)
  if (!deals.data?.length) return <p className="text-sm text-slate-500">No deals.</p>
  return (
    <ul className="space-y-1.5">
      {deals.data.map((d) => (
        <li key={d.id} className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm">
          <Link to="/spaces/$key/crm/deals/$id" params={{ key, id: d.id }} className="min-w-0 flex-1 truncate font-medium text-teal-900 hover:underline">
            {d.title}
          </Link>
          <span className="text-xs text-slate-500">{d.status === 'open' ? d.stage.name : ''}</span>
          <span className="tabular-nums">{money(d.value, d.currency)}</span>
          <StatusBadge status={d.status} />
        </li>
      ))}
    </ul>
  )
}

export function CrmOrganizationScreen({ id }: { id: string }) {
  const { key, base } = useCrm()
  const role = useCrmRole()
  const canEdit = crmAllows(role, 'editor')
  const nav = useNavigate()
  const org = useQuery({ queryKey: ['crm', 'organization', id], queryFn: () => api<CrmOrganization>(`${base}/organizations/${id}`) })
  const contacts = useQuery({ queryKey: crmKeys(key).contacts('', id), queryFn: () => api<{ contacts: CrmContact[] }>(`${base}/contacts?organization=${id}`).then((r) => r.contacts) })
  const [editing, setEditing] = useState(false)
  const [adding, setAdding] = useState<'' | 'contact' | 'deal'>('')
  const del = useCrmMutation(() => api<void>(`${base}/organizations/${id}`, { method: 'DELETE' }), () => nav({ to: base + '/organizations' }))
  const o = org.data
  if (!o) return <CrmShell tab="organizations">{org.error ? <ErrorText error={org.error} /> : null}</CrmShell>
  return (
    <CrmShell tab="organizations">
      <div className="flex flex-wrap items-center gap-3">
        <span className="inline-flex size-10 items-center justify-center rounded-lg bg-slate-100 text-slate-600">
          <Building2 className="size-5" aria-hidden />
        </span>
        <h2 className="flex-1 text-2xl font-semibold tracking-tight">{o.name}</h2>
        {canEdit && (
          <div className="flex gap-2">
            <Button variant="secondary" onClick={() => setAdding('contact')}>
              <Plus className="size-4" aria-hidden /> Contact
            </Button>
            <Button onClick={() => setAdding('deal')} className="bg-teal-700 hover:bg-teal-800">
              <Plus className="size-4" aria-hidden /> Deal
            </Button>
          </div>
        )}
      </div>
      {adding === 'contact' && (
        <div className="mt-4 max-w-3xl">
          <ContactForm orgId={id} onDone={() => setAdding('')} />
        </div>
      )}
      {adding === 'deal' && (
        <div className="mt-4 max-w-3xl">
          <DealForm orgId={id} onDone={() => setAdding('')} />
        </div>
      )}
      <ErrorText error={del.error} />
      <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <aside className="space-y-6">
          {editing ? (
            <OrgForm org={o} onDone={() => setEditing(false)} />
          ) : (
            <dl className="space-y-3 rounded-xl border border-slate-200 bg-white p-4 text-sm">
              <Row label="Website">{o.website ? <a href={o.website.includes('://') ? o.website : `https://${o.website}`} target="_blank" rel="noreferrer" className="text-teal-800 hover:underline">{o.website}</a> : '—'}</Row>
              <Row label="Phone">{o.phone || '—'}</Row>
              <Row label="Address">{o.address || '—'}</Row>
              <Row label="Owner">{o.owner?.displayName ?? '—'}</Row>
              {o.notes && <Row label="Notes"><span className="whitespace-pre-wrap">{o.notes}</span></Row>}
              {canEdit && (
                <div className="flex gap-2 pt-1">
                  <Button variant="secondary" onClick={() => setEditing(true)}>
                    Edit
                  </Button>
                  {crmAllows(role, 'manager') && (
                    <Button variant="danger" onClick={() => confirm(`Delete ${o.name}? Its contacts and deals stay.`) && del.mutate(undefined)}>
                      Delete
                    </Button>
                  )}
                </div>
              )}
            </dl>
          )}
          <section>
            <h3 className="mb-2 text-sm font-semibold text-slate-800">People ({contacts.data?.length ?? 0})</h3>
            <ul className="space-y-1.5">
              {contacts.data?.map((c) => (
                <li key={c.id} className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm">
                  <Link to="/spaces/$key/crm/contacts/$id" params={{ key, id: c.id }} className="font-medium text-teal-900 hover:underline">
                    {c.name}
                  </Link>
                  {c.jobTitle && <span className="text-slate-500"> · {c.jobTitle}</span>}
                </li>
              ))}
            </ul>
          </section>
          <section>
            <h3 className="mb-2 text-sm font-semibold text-slate-800">Deals</h3>
            <MiniDeals params={`organization=${id}`} />
          </section>
        </aside>
        <div>
          <h3 className="mb-2 flex items-center gap-1.5 text-sm font-semibold text-slate-800">
            <CalendarClock className="size-4" aria-hidden /> Activities
          </h3>
          <ActivityPanel filter={`organization=${id}`} link={{ organizationId: id }} />
        </div>
      </div>
    </CrmShell>
  )
}

export function CrmContactScreen({ id }: { id: string }) {
  const { key, base } = useCrm()
  const role = useCrmRole()
  const canEdit = crmAllows(role, 'editor')
  const nav = useNavigate()
  const contact = useQuery({ queryKey: ['crm', 'contact', id], queryFn: () => api<CrmContact>(`${base}/contacts/${id}`) })
  const [editing, setEditing] = useState(false)
  const [erasing, setErasing] = useState(false)
  const del = useCrmMutation(() => api<void>(`${base}/contacts/${id}`, { method: 'DELETE' }), () => nav({ to: base + '/contacts' }))
  const c = contact.data
  if (!c) return <CrmShell tab="contacts">{contact.error ? <ErrorText error={contact.error} /> : null}</CrmShell>
  return (
    <CrmShell tab="contacts">
      <div className="flex items-center gap-3">
        <span className="inline-flex size-10 items-center justify-center rounded-full bg-teal-100 font-semibold text-teal-800">
          {c.name
            .split(/\s+/)
            .map((p) => p[0])
            .slice(0, 2)
            .join('')
            .toUpperCase()}
        </span>
        <div>
          <h2 className="text-2xl font-semibold tracking-tight">{c.name}</h2>
          <p className="text-sm text-slate-600">
            {c.jobTitle}
            {c.jobTitle && c.organization && ' at '}
            {c.organization && (
              <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: c.organization.id }} className="text-teal-800 hover:underline">
                {c.organization.name}
              </Link>
            )}
          </p>
        </div>
      </div>
      <ErrorText error={del.error} />
      {erasing && <EraseContactDialog contact={c} onClose={() => setErasing(false)} onErased={() => nav({ to: base + '/erasures' })} />}
      <div className="mt-6 grid gap-6 lg:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <aside className="space-y-6">
          {editing ? (
            <ContactForm contact={c} onDone={() => setEditing(false)} />
          ) : (
            <dl className="space-y-3 rounded-xl border border-slate-200 bg-white p-4 text-sm">
              <Row label="Email">{c.email ? <a href={`mailto:${c.email}`} className="text-teal-800 hover:underline">{c.email}</a> : '—'}</Row>
              <Row label="Phone">{c.phone ? <a href={`tel:${c.phone}`} className="text-teal-800 hover:underline">{c.phone}</a> : '—'}</Row>
              <Row label="Owner">{c.owner?.displayName ?? '—'}</Row>
              {c.notes && <Row label="Notes"><span className="whitespace-pre-wrap">{c.notes}</span></Row>}
              {canEdit && (
                <div className="flex gap-2 pt-1">
                  <Button variant="secondary" onClick={() => setEditing(true)}>
                    Edit
                  </Button>
                  {crmAllows(role, 'manager') && (
                    <>
                      <Button variant="danger" onClick={() => confirm(`Delete ${c.name}? Their deals stay.`) && del.mutate(undefined)}>
                        Delete
                      </Button>
                      <Button variant="secondary" onClick={() => setErasing(true)} title="GDPR right to erasure">
                        Erase personal data
                      </Button>
                    </>
                  )}
                </div>
              )}
            </dl>
          )}
          <section>
            <h3 className="mb-2 text-sm font-semibold text-slate-800">Deals</h3>
            <MiniDeals params={`contact=${id}`} />
          </section>
        </aside>
        <div>
          <h3 className="mb-2 flex items-center gap-1.5 text-sm font-semibold text-slate-800">
            <CalendarClock className="size-4" aria-hidden /> Activities
          </h3>
          <ActivityPanel filter={`contact=${id}`} link={{ contactId: id }} />
        </div>
      </div>
    </CrmShell>
  )
}

