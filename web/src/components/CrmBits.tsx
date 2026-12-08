import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import {
  CalendarClock,
  Check,
  Handshake,
  Lock,
  Trash2,
  type LucideIcon,
} from 'lucide-react'
import { useState, type FormEvent, type ReactNode } from 'react'
import { api } from '../lib/api'
import type {
  CrmActivity,
  CrmActivityInput,
  CrmActivityKind,
  CrmContact,
  CrmContactInput,
  CrmDeal,
  CrmDealInput,
  CrmOrganization,
  CrmOrganizationInput,
  UserRef,
} from '../lib/api.gen'
import { activityKinds, crmAllows, crmRoleOf, dueState } from '../lib/crm'
import { useMe } from '../lib/session'
import { CrmSpaceContext, crmKeys, initials, kindIcon, stagesQuery, useCrm, useCrmMutation, useCrmRole } from '../lib/crmData'
import { spaceQuery } from '../lib/spaces'
import { Button, ErrorText, Input, Select } from './ui'

type CrmTab = 'pipeline' | 'deals' | 'organizations' | 'contacts' | 'activities' | 'stages' | 'erasures'

const tabs = [
  { tab: 'pipeline', label: 'Pipeline', to: '/spaces/$key/crm' },
  { tab: 'deals', label: 'Deals', to: '/spaces/$key/crm/deals' },
  { tab: 'organizations', label: 'Organizations', to: '/spaces/$key/crm/organizations' },
  { tab: 'contacts', label: 'Contacts', to: '/spaces/$key/crm/contacts' },
  { tab: 'activities', label: 'Activities', to: '/spaces/$key/crm/activities' },
  { tab: 'stages', label: 'Stages', to: '/spaces/$key/crm/stages', manager: true },
  { tab: 'erasures', label: 'Erasures', to: '/spaces/$key/crm/erasures', manager: true },
] as const satisfies readonly { tab: CrmTab; label: string; to: string; manager?: boolean }[]

/** The CRM's header and tabs inside a CRM space. Without access to the
 * space it explains how to get it instead of showing the children. */
export function CrmShell({ tab, actions, children }: { tab?: CrmTab; actions?: ReactNode; children: ReactNode }) {
  const { key, name, role } = useCrm()
  if (!role) return <NoAccess />
  return (
    <div className="-mx-4 -mt-4 sm:-mx-6 sm:-mt-6 lg:-mx-8 lg:-mt-8">
      <div className="border-b border-teal-900/10 bg-gradient-to-r from-teal-50 via-white to-white px-4 pt-4 sm:px-6 lg:px-8">
        <div className="flex flex-wrap items-center gap-3">
          <span className="inline-flex size-9 items-center justify-center rounded-lg bg-teal-700 text-white">
            <Handshake className="size-5" aria-hidden />
          </span>
          <div>
            <h1 className="text-lg leading-tight font-semibold tracking-tight text-slate-900">{name}</h1>
            <p className="text-xs text-slate-500">
              Sales CRM · your role: <span className="font-medium text-teal-800">{role === 'manager' ? 'admin' : role}</span>
            </p>
          </div>
          <div className="ml-auto flex items-center gap-2">{actions}</div>
        </div>
        <nav className="-mb-px mt-3 flex gap-1 overflow-x-auto text-sm" aria-label="CRM">
          {tabs
            .filter((t) => !('manager' in t) || crmAllows(role, 'manager'))
            .map((t) => (
              <Link
                key={t.tab}
                to={t.to}
                params={{ key }}
                className={clsx(
                  'border-b-2 px-3 py-2 whitespace-nowrap',
                  tab === t.tab ? 'border-teal-700 font-medium text-teal-900' : 'border-transparent text-slate-600 hover:text-slate-900',
                )}
              >
                {t.label}
              </Link>
            ))}
        </nav>
      </div>
      <div className="px-4 py-4 sm:px-6 lg:px-8">{children}</div>
    </div>
  )
}

/** Provides the CRM space to the CRM screens inside it, and renders them
 * only in CRM spaces the user can open, so they do not call the API
 * otherwise. */
export function CrmSpace({ spaceKey, children }: { spaceKey: string; children: ReactNode }) {
  const space = useQuery(spaceQuery(spaceKey))
  if (space.isPending) return null
  const s = space.data
  if (!s || s.type !== 'crm') return <NoAccess />
  const value = { key: s.key, name: s.name, base: `/spaces/${s.key}/crm`, role: crmRoleOf(s.myRole) }
  return <CrmSpaceContext.Provider value={value}>{value.role ? children : <NoAccess />}</CrmSpaceContext.Provider>
}

function NoAccess() {
  return (
    <div className="mx-auto mt-16 max-w-md rounded-xl border border-slate-200 bg-white p-6 text-center">
      <Lock className="mx-auto size-8 text-slate-400" aria-hidden />
      <h1 className="mt-3 text-lg font-semibold">No CRM here</h1>
      <p className="mt-1 text-sm text-slate-600">
        This is not a Sales CRM space, or you are not a member of it. A space admin adds members on the space's overview.
      </p>
    </div>
  )
}

export function Avatar({ user, className }: { user: UserRef | null; className?: string }) {
  if (!user) return null
  return (
    <span
      title={user.displayName}
      className={clsx('inline-flex size-6 shrink-0 items-center justify-center rounded-full bg-teal-100 text-[10px] font-semibold text-teal-800', className)}
    >
      {initials(user.displayName ?? '')}
    </span>
  )
}

export function Field({ label, children, className }: { label: string; children: ReactNode; className?: string }) {
  return (
    <label className={clsx('flex flex-col gap-1 text-sm', className)}>
      <span className="text-xs font-medium text-slate-500">{label}</span>
      {children}
    </label>
  )
}

export function OwnerSelect({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { key, base } = useCrm()
  const users = useQuery({ queryKey: crmKeys(key).users, queryFn: () => api<{ users: UserRef[] }>(base + '/users').then((r) => r.users) })
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label="Owner">
      <option value="">No owner</option>
      {users.data?.map((u) => (
        <option key={u.id} value={u.id}>
          {u.displayName}
        </option>
      ))}
    </Select>
  )
}

export function OrgSelect({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { key, base } = useCrm()
  const orgs = useQuery({ queryKey: crmKeys(key).orgs(), queryFn: () => api<{ organizations: CrmOrganization[] }>(base + '/organizations').then((r) => r.organizations) })
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label="Organization">
      <option value="">None</option>
      {orgs.data?.map((o) => (
        <option key={o.id} value={o.id}>
          {o.name}
        </option>
      ))}
    </Select>
  )
}

export function ContactSelect({ value, onChange, org }: { value: string; onChange: (v: string) => void; org?: string }) {
  const { key, base } = useCrm()
  const contacts = useQuery({ queryKey: crmKeys(key).contacts(), queryFn: () => api<{ contacts: CrmContact[] }>(base + '/contacts').then((r) => r.contacts) })
  const list = (contacts.data ?? []).filter((c) => !org || c.organization?.id === org || c.id === value)
  return (
    <Select value={value} onChange={(e) => onChange(e.target.value)} aria-label="Contact person">
      <option value="">None</option>
      {list.map((c) => (
        <option key={c.id} value={c.id}>
          {c.name}
          {c.organization ? ` (${c.organization.name})` : ''}
        </option>
      ))}
    </Select>
  )
}

/** Creates or edits a deal. */
export function DealForm({ deal, stageId, orgId, onDone }: { deal?: CrmDeal; stageId?: string; orgId?: string; onDone: (d?: CrmDeal) => void }) {
  const { key, base } = useCrm()
  const me = useMe()
  const stages = useQuery(stagesQuery(key))
  const [v, setV] = useState({
    title: deal?.title ?? '',
    value: deal ? String(deal.value) : '',
    currency: deal?.currency ?? 'SEK',
    stageId: deal?.stage.id ?? stageId ?? '',
    organizationId: deal?.organization?.id ?? orgId ?? '',
    contactId: deal?.contact?.id ?? '',
    ownerId: deal ? (deal.owner?.id ?? '') : me.user.id,
    expectedClose: deal?.expectedClose ?? '',
    notes: deal?.notes ?? '',
  })
  const set = (k: keyof typeof v) => (x: string) => setV((p) => ({ ...p, [k]: x }))
  const save = useCrmMutation(
    (body: CrmDealInput) => api<CrmDeal>(deal ? `${base}/deals/${deal.id}` : base + '/deals', { method: deal ? 'PATCH' : 'POST', body: JSON.stringify(body) }),
    (d) => onDone(d),
  )
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate({
      title: v.title,
      value: Number(v.value.replace(/\s/g, '').replace(',', '.')) || 0,
      currency: v.currency,
      stageId: v.stageId || undefined,
      organizationId: v.organizationId,
      contactId: v.contactId,
      ownerId: v.ownerId,
      expectedClose: v.expectedClose,
      notes: v.notes,
    })
  }
  return (
    <form onSubmit={submit} className="grid gap-3 rounded-xl border border-teal-200 bg-white p-4 shadow-sm sm:grid-cols-2">
      <Field label="Deal title" className="sm:col-span-2">
        <Input autoFocus required value={v.title} onChange={(e) => set('title')(e.target.value)} placeholder="What are you selling, and to whom?" />
      </Field>
      <div className="flex gap-2">
        <Field label="Value" className="flex-1">
          <Input inputMode="decimal" value={v.value} onChange={(e) => set('value')(e.target.value)} placeholder="0" />
        </Field>
        <Field label="Currency" className="w-24">
          <Input value={v.currency} maxLength={3} onChange={(e) => set('currency')(e.target.value.toUpperCase())} />
        </Field>
      </div>
      <Field label="Stage">
        <Select value={v.stageId} onChange={(e) => set('stageId')(e.target.value)}>
          {!v.stageId && <option value="">First stage</option>}
          {stages.data?.map((s) => (
            <option key={s.id} value={s.id}>
              {s.name}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="Organization">
        <OrgSelect value={v.organizationId} onChange={set('organizationId')} />
      </Field>
      <Field label="Contact person">
        <ContactSelect value={v.contactId} onChange={set('contactId')} org={v.organizationId} />
      </Field>
      <Field label="Owner">
        <OwnerSelect value={v.ownerId} onChange={set('ownerId')} />
      </Field>
      <Field label="Expected close">
        <Input type="date" value={v.expectedClose} onChange={(e) => set('expectedClose')(e.target.value)} />
      </Field>
      <Field label="Notes" className="sm:col-span-2">
        <textarea rows={3} value={v.notes} onChange={(e) => set('notes')(e.target.value)} className="rounded-md border border-slate-300 px-3 py-1.5 text-sm" />
      </Field>
      <div className="flex items-center gap-2 sm:col-span-2">
        <Button type="submit" disabled={save.isPending} className="bg-teal-700 hover:bg-teal-800">
          {deal ? 'Save deal' : 'Add deal'}
        </Button>
        <Button type="button" variant="secondary" onClick={() => onDone()}>
          Cancel
        </Button>
        <ErrorText error={save.error} />
      </div>
    </form>
  )
}

/** Creates or edits an organization. */
export function OrgForm({ org, onDone }: { org?: CrmOrganization; onDone: (o?: CrmOrganization) => void }) {
  const { base } = useCrm()
  const me = useMe()
  const [v, setV] = useState({
    name: org?.name ?? '',
    website: org?.website ?? '',
    phone: org?.phone ?? '',
    address: org?.address ?? '',
    notes: org?.notes ?? '',
    ownerId: org ? (org.owner?.id ?? '') : me.user.id,
  })
  const set = (k: keyof typeof v) => (x: string) => setV((p) => ({ ...p, [k]: x }))
  const save = useCrmMutation(
    (body: CrmOrganizationInput) =>
      api<CrmOrganization>(org ? `${base}/organizations/${org.id}` : base + '/organizations', { method: org ? 'PATCH' : 'POST', body: JSON.stringify(body) }),
    (o) => onDone(o),
  )
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(v)
      }}
      className="grid gap-3 rounded-xl border border-teal-200 bg-white p-4 shadow-sm sm:grid-cols-2"
    >
      <Field label="Name" className="sm:col-span-2">
        <Input autoFocus required value={v.name} onChange={(e) => set('name')(e.target.value)} />
      </Field>
      <Field label="Website">
        <Input value={v.website} onChange={(e) => set('website')(e.target.value)} />
      </Field>
      <Field label="Phone">
        <Input value={v.phone} onChange={(e) => set('phone')(e.target.value)} />
      </Field>
      <Field label="Address">
        <Input value={v.address} onChange={(e) => set('address')(e.target.value)} />
      </Field>
      <Field label="Owner">
        <OwnerSelect value={v.ownerId} onChange={set('ownerId')} />
      </Field>
      <Field label="Notes" className="sm:col-span-2">
        <textarea rows={3} value={v.notes} onChange={(e) => set('notes')(e.target.value)} className="rounded-md border border-slate-300 px-3 py-1.5 text-sm" />
      </Field>
      <FormButtons pending={save.isPending} error={save.error} label={org ? 'Save' : 'Add organization'} onCancel={() => onDone()} />
    </form>
  )
}

/** Creates or edits a contact. */
export function ContactForm({ contact, orgId, onDone }: { contact?: CrmContact; orgId?: string; onDone: (c?: CrmContact) => void }) {
  const { base } = useCrm()
  const me = useMe()
  const [v, setV] = useState({
    name: contact?.name ?? '',
    email: contact?.email ?? '',
    phone: contact?.phone ?? '',
    jobTitle: contact?.jobTitle ?? '',
    notes: contact?.notes ?? '',
    organizationId: contact?.organization?.id ?? orgId ?? '',
    ownerId: contact ? (contact.owner?.id ?? '') : me.user.id,
  })
  const set = (k: keyof typeof v) => (x: string) => setV((p) => ({ ...p, [k]: x }))
  const save = useCrmMutation(
    (body: CrmContactInput) =>
      api<CrmContact>(contact ? `${base}/contacts/${contact.id}` : base + '/contacts', { method: contact ? 'PATCH' : 'POST', body: JSON.stringify(body) }),
    (c) => onDone(c),
  )
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(v)
      }}
      className="grid gap-3 rounded-xl border border-teal-200 bg-white p-4 shadow-sm sm:grid-cols-2"
    >
      <Field label="Name">
        <Input autoFocus required value={v.name} onChange={(e) => set('name')(e.target.value)} />
      </Field>
      <Field label="Job title">
        <Input value={v.jobTitle} onChange={(e) => set('jobTitle')(e.target.value)} />
      </Field>
      <Field label="Email">
        <Input type="email" value={v.email} onChange={(e) => set('email')(e.target.value)} />
      </Field>
      <Field label="Phone">
        <Input value={v.phone} onChange={(e) => set('phone')(e.target.value)} />
      </Field>
      <Field label="Organization">
        <OrgSelect value={v.organizationId} onChange={set('organizationId')} />
      </Field>
      <Field label="Owner">
        <OwnerSelect value={v.ownerId} onChange={set('ownerId')} />
      </Field>
      <Field label="Notes" className="sm:col-span-2">
        <textarea rows={3} value={v.notes} onChange={(e) => set('notes')(e.target.value)} className="rounded-md border border-slate-300 px-3 py-1.5 text-sm" />
      </Field>
      <FormButtons pending={save.isPending} error={save.error} label={contact ? 'Save' : 'Add contact'} onCancel={() => onDone()} />
    </form>
  )
}

function FormButtons({ pending, error, label, onCancel }: { pending: boolean; error: unknown; label: string; onCancel: () => void }) {
  return (
    <div className="flex items-center gap-2 sm:col-span-2">
      <Button type="submit" disabled={pending} className="bg-teal-700 hover:bg-teal-800">
        {label}
      </Button>
      <Button type="button" variant="secondary" onClick={onCancel}>
        Cancel
      </Button>
      <ErrorText error={error} />
    </div>
  )
}

/** A due time with colour for overdue and today. */
export function Due({ a }: { a: Pick<CrmActivity, 'dueAt' | 'done'> }) {
  if (!a.dueAt) return null
  const state = dueState(a)
  return (
    <span
      className={clsx(
        'inline-flex items-center gap-1 text-xs',
        state === 'overdue' && 'font-medium text-red-700',
        state === 'today' && 'font-medium text-amber-700',
        (state === 'later' || state === 'none') && 'text-slate-500',
      )}
    >
      <CalendarClock className="size-3" aria-hidden />
      {new Date(a.dueAt).toLocaleString('sv-SE', { dateStyle: 'short', timeStyle: 'short' })}
    </span>
  )
}

/** Activities on a deal, contact or organization, with a composer to log
 * a note or plan the next step. */
export function ActivityPanel({ filter, link }: { filter: string; link: Pick<CrmActivityInput, 'dealId' | 'contactId' | 'organizationId'> }) {
  const { key, base } = useCrm()
  const role = useCrmRole()
  const canEdit = crmAllows(role, 'editor')
  const list = useQuery({
    queryKey: crmKeys(key).activities(filter),
    queryFn: () => api<{ activities: CrmActivity[] }>(`${base}/activities?${filter}`).then((r) => r.activities),
  })
  const [kind, setKind] = useState<CrmActivityKind>('call')
  const [subject, setSubject] = useState('')
  const [due, setDue] = useState('')
  const [notes, setNotes] = useState('')
  const add = useCrmMutation(
    (body: CrmActivityInput) => api<CrmActivity>(base + '/activities', { method: 'POST', body: JSON.stringify(body) }),
    () => {
      setSubject('')
      setNotes('')
      setDue('')
    },
  )
  const open = (list.data ?? []).filter((a) => !a.done)
  const done = (list.data ?? []).filter((a) => a.done)
  return (
    <section className="space-y-4">
      {canEdit && (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            add.mutate({ ...link, kind, subject, notes, dueAt: due ? new Date(due).toISOString() : undefined })
          }}
          className="rounded-xl border border-slate-200 bg-white p-3"
        >
          <div className="flex flex-wrap gap-1" role="radiogroup" aria-label="Activity kind">
            {activityKinds.map(({ kind: k, label }) => {
              const Icon = kindIcon[k]
              return (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={kind === k}
                  onClick={() => setKind(k)}
                  className={clsx(
                    'inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs',
                    kind === k ? 'border-teal-700 bg-teal-700 text-white' : 'border-slate-300 text-slate-600 hover:bg-slate-50',
                  )}
                >
                  <Icon className="size-3.5" aria-hidden /> {label}
                </button>
              )
            })}
          </div>
          <div className="mt-2 flex flex-wrap gap-2">
            <Input required value={subject} onChange={(e) => setSubject(e.target.value)} placeholder={kind === 'note' ? 'What happened?' : 'Next step'} className="min-w-48 flex-1" aria-label="Subject" />
            {kind !== 'note' && <Input type="datetime-local" value={due} onChange={(e) => setDue(e.target.value)} aria-label="Due" />}
          </div>
          <textarea rows={2} value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Details (optional)" aria-label="Details" className="mt-2 w-full rounded-md border border-slate-300 px-3 py-1.5 text-sm" />
          <div className="mt-2 flex items-center gap-2">
            <Button type="submit" disabled={add.isPending} className="bg-teal-700 hover:bg-teal-800">
              {kind === 'note' ? 'Log note' : 'Plan activity'}
            </Button>
            <ErrorText error={add.error} />
          </div>
        </form>
      )}
      <div>
        <h3 className="text-xs font-semibold tracking-wide text-slate-500 uppercase">Planned</h3>
        {open.length === 0 && <p className="mt-1 text-sm text-amber-700">Nothing planned. Schedule the next step so the deal does not stall.</p>}
        <ul className="mt-1 space-y-1.5">
          {open.map((a) => (
            <ActivityRow key={a.id} a={a} canEdit={canEdit} />
          ))}
        </ul>
      </div>
      {done.length > 0 && (
        <div>
          <h3 className="text-xs font-semibold tracking-wide text-slate-500 uppercase">History</h3>
          <ol className="mt-1 space-y-1.5 border-l-2 border-slate-200 pl-3">
            {done.map((a) => (
              <ActivityRow key={a.id} a={a} canEdit={canEdit} />
            ))}
          </ol>
        </div>
      )}
    </section>
  )
}

/** One activity with a done toggle. */
export function ActivityRow({ a, canEdit, showLinks }: { a: CrmActivity; canEdit: boolean; showLinks?: boolean }) {
  const { key, base } = useCrm()
  const Icon = kindIcon[a.kind]
  const toggle = useCrmMutation((done: boolean) => api<CrmActivity>(`${base}/activities/${a.id}`, { method: 'PATCH', body: JSON.stringify({ done }) }))
  const del = useCrmMutation(() => api<void>(`${base}/activities/${a.id}`, { method: 'DELETE' }))
  return (
    <li className="group flex items-start gap-2 rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm">
      {a.kind === 'note' ? (
        <Icon className="mt-0.5 size-4 shrink-0 text-slate-400" aria-hidden />
      ) : (
        <button
          type="button"
          disabled={!canEdit || toggle.isPending}
          onClick={() => toggle.mutate(!a.done)}
          title={a.done ? 'Mark as not done' : 'Mark as done'}
          className={clsx(
            'mt-0.5 inline-flex size-4 shrink-0 items-center justify-center rounded border',
            a.done ? 'border-teal-700 bg-teal-700 text-white' : 'border-slate-400 hover:border-teal-700',
          )}
        >
          {a.done && <Check className="size-3" aria-hidden />}
          <span className="sr-only">{a.done ? 'Done' : 'Not done'}</span>
        </button>
      )}
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2">
          {a.kind !== 'note' && <Icon className="size-3.5 text-slate-400" aria-hidden />}
          <span className={clsx('font-medium', a.done && a.kind !== 'note' && 'text-slate-500 line-through')}>{a.subject}</span>
          <Due a={a} />
        </div>
        {a.notes && <p className="mt-0.5 whitespace-pre-wrap text-slate-600">{a.notes}</p>}
        <p className="mt-0.5 text-xs text-slate-400">
          {showLinks && a.deal && (
            <>
              <Link to="/spaces/$key/crm/deals/$id" params={{ key, id: a.deal.id }} className="text-teal-800 hover:underline">
                {a.deal.name}
              </Link>{' '}
              ·{' '}
            </>
          )}
          {showLinks && !a.deal && a.contact && (
            <>
              <Link to="/spaces/$key/crm/contacts/$id" params={{ key, id: a.contact.id }} className="text-teal-800 hover:underline">
                {a.contact.name}
              </Link>{' '}
              ·{' '}
            </>
          )}
          {showLinks && !a.deal && !a.contact && a.organization && (
            <>
              <Link to="/spaces/$key/crm/organizations/$id" params={{ key, id: a.organization.id }} className="text-teal-800 hover:underline">
                {a.organization.name}
              </Link>{' '}
              ·{' '}
            </>
          )}
          {a.owner?.displayName ?? 'No owner'}
          {a.done && a.doneAt && <> · {new Date(a.doneAt).toLocaleDateString('sv-SE')}</>}
        </p>
      </div>
      {canEdit && (
        <button
          type="button"
          onClick={() => del.mutate(undefined)}
          className="rounded p-1 text-slate-400 opacity-0 group-hover:opacity-100 hover:bg-red-50 hover:text-red-600 focus:opacity-100"
          title="Delete activity"
        >
          <Trash2 className="size-3.5" aria-hidden />
          <span className="sr-only">Delete activity</span>
        </button>
      )}
    </li>
  )
}

/** Small icon + text line on cards and detail pages. */
export function Meta({ icon: Icon, children }: { icon: LucideIcon; children: ReactNode }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1 text-xs text-slate-500">
      <Icon className="size-3 shrink-0" aria-hidden />
      <span className="truncate">{children}</span>
    </span>
  )
}

