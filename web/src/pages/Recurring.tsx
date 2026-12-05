import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { CheckCircle2, Circle, Pencil, Play, Plus, Repeat, ShieldCheck } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Priority, type Recurrence, type RecurrenceInput, type UserRef } from '../lib/api'
import { itemTypesQuery, priorities, typeColorClass } from '../lib/items'
import {
  defaultSchedule,
  describeRule,
  fromRRule,
  monthNames,
  ordinals,
  recurrencesQuery,
  type Schedule,
  schedulePreviewQuery,
  toRRule,
  weekdayCodes,
  weekdayNames,
} from '../lib/recurrences'

const localToday = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Recurring work in a space: templates that create items on a schedule (G-07). */
export function Recurring({ spaceKey }: { spaceKey: string }) {
  const list = useQuery(recurrencesQuery(spaceKey))
  const [editing, setEditing] = useState<Recurrence | 'new' | null>(null)
  const canEdit = !!list.data?.canEdit
  const recurrences = list.data?.recurrences ?? []
  const groups = new Map<string, Recurrence[]>()
  for (const r of recurrences) groups.set(r.category || 'Other', [...(groups.get(r.category || 'Other') ?? []), r])
  const categories = [...groups.keys()].sort((a, b) => (a === 'Other' ? 1 : b === 'Other' ? -1 : a.localeCompare(b)))

  return (
    <div className="mx-auto max-w-5xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Recurring work</h1>
        <Link to="/wheel" search={{ space: spaceKey }} className="text-sm text-brand-700 hover:underline">
          Annual wheel
        </Link>
        {canEdit && editing === null && (
          <Button className="ml-auto" onClick={() => setEditing('new')}>
            <Plus className="size-4" aria-hidden /> New recurring work
          </Button>
        )}
      </div>
      <p className="mt-1 text-sm text-slate-600">Each occurrence becomes an item, created ahead of its due date by the lead time.</p>
      <ErrorText error={list.error} />
      {editing !== null && (
        <RecurrenceEditor key={editing === 'new' ? 'new' : editing.id} spaceKey={spaceKey} recurrence={editing === 'new' ? null : editing} onDone={() => setEditing(null)} />
      )}
      {list.data && recurrences.length === 0 && editing === null && (
        <p className="mt-6 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">
          No recurring work yet. Add yearly reviews, quarterly access checks or monthly reports here.
        </p>
      )}
      {categories.map((c) => (
        <section key={c} className="mt-6">
          <h2 className="mb-2 text-sm font-semibold uppercase tracking-wide text-slate-500">{c}</h2>
          <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
            {groups.get(c)!.map((r) => (
              <RecurrenceRow key={r.id} spaceKey={spaceKey} r={r} canEdit={canEdit} onEdit={() => setEditing(r)} />
            ))}
          </ul>
        </section>
      ))}
    </div>
  )
}

function RecurrenceRow({ spaceKey, r, canEdit, onEdit }: { spaceKey: string; r: Recurrence; canEdit: boolean; onEdit: () => void }) {
  const qc = useQueryClient()
  const run = useMutation({
    mutationFn: () => api<{ created: number }>(`/recurrences/${r.id}/run`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'recurrences'] }),
  })
  return (
    <li className={clsx('flex flex-wrap items-start gap-4 p-4', !r.active && 'opacity-60')}>
      <div className="min-w-64 flex-1">
        <div className="flex items-center gap-2">
          {r.controlId ? <ShieldCheck className="size-4 text-teal-600" aria-label="Control test" /> : <Repeat className="size-4 text-slate-400" aria-hidden />}
          <span className="font-medium">{r.title}</span>
          <span className={clsx('rounded px-1.5 py-0.5 text-xs text-white', typeColorClass[r.typeColor] ?? 'bg-slate-500')}>
            {r.typeName}
          </span>
          {!r.active && <span className="rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600">Paused</span>}
        </div>
        <p className="mt-0.5 text-sm text-slate-600">
          {describeRule(r.rrule)}
          {r.leadDays > 0 && `, created ${r.leadDays} days ahead`}
          {r.owner && `, owner ${r.owner.displayName}`}
        </p>
        {r.controlRef && (
          <p className="mt-0.5 text-xs text-slate-500">
            Scheduled from control {r.controlRef}. Change it in{' '}
            <Link to="/spaces/$key/controls" params={{ key: spaceKey }} className="text-brand-700 hover:underline">
              Controls
            </Link>
            .
          </p>
        )}
        <div className="mt-2 flex flex-wrap gap-x-6 gap-y-1 text-xs">
          {r.recent.length > 0 && (
            <span className="flex flex-wrap items-center gap-2">
              <span className="text-slate-500">Recent</span>
              {r.recent.map((o) => (
                <span key={o.dueDate} className="inline-flex items-center gap-1">
                  {o.done ? <CheckCircle2 className="size-3.5 text-emerald-600" aria-label="Done" /> : <Circle className="size-3.5 text-slate-400" aria-label="Open" />}
                  {o.itemKey ? (
                    <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: o.itemKey }} className="font-mono text-brand-700 hover:underline">
                      {o.itemKey}
                    </Link>
                  ) : (
                    <span className="text-slate-400">deleted</span>
                  )}
                  <span className="text-slate-500">{o.dueDate}</span>
                </span>
              ))}
            </span>
          )}
          {r.active && r.upcoming.length > 0 && (
            <span>
              <span className="text-slate-500">Next </span>
              {r.upcoming.slice(0, 3).join(', ')}
            </span>
          )}
        </div>
      </div>
      {canEdit && (
        <div className="flex gap-1">
          {r.active && (
            <Button variant="secondary" onClick={() => run.mutate()} disabled={run.isPending} title="Create items that are due within the lead time now">
              <Play className="size-3.5" aria-hidden /> Run now
            </Button>
          )}
          {!r.controlId && (
            <Button variant="secondary" onClick={onEdit} aria-label={`Edit ${r.title}`}>
              <Pencil className="size-3.5" aria-hidden />
            </Button>
          )}
        </div>
      )}
      {run.data && <p className="w-full text-xs text-slate-500">{run.data.created === 0 ? 'Nothing is due yet.' : `Created ${run.data.created} item${run.data.created === 1 ? '' : 's'}.`}</p>}
      <div className="w-full">
        <ErrorText error={run.error} />
      </div>
    </li>
  )
}

type Form = Omit<RecurrenceInput, 'ownerId' | 'rrule'> & { owner: UserRef | null; schedule: Schedule }

function formOf(r: Recurrence | null): Form {
  if (!r) return { title: '', description: '', type: 'task', category: '', startDate: localToday(), leadDays: 14, owner: null, priority: 'medium', active: true, schedule: defaultSchedule }
  return { ...r, owner: r.owner, schedule: fromRRule(r.rrule) }
}

function RecurrenceEditor({ spaceKey, recurrence, onDone }: { spaceKey: string; recurrence: Recurrence | null; onDone: () => void }) {
  const qc = useQueryClient()
  const types = useQuery(itemTypesQuery(spaceKey))
  const [form, setForm] = useState<Form>(() => formOf(recurrence))
  const set = (p: Partial<Form>) => setForm((f) => ({ ...f, ...p }))
  const setSchedule = (p: Partial<Schedule>) => setForm((f) => ({ ...f, schedule: { ...f.schedule, ...p } }))
  const rrule = toRRule(form.schedule)
  const preview = useQuery(schedulePreviewQuery(rrule, form.startDate))
  const s = form.schedule

  const save = useMutation({
    mutationFn: () => {
      const { owner, schedule, ...rest } = form
      void schedule
      const body: RecurrenceInput = { ...rest, rrule, ownerId: owner?.id ?? null }
      return recurrence
        ? api(`/recurrences/${recurrence.id}`, { method: 'PUT', body: JSON.stringify(body) })
        : api(`/spaces/${spaceKey}/recurrences`, { method: 'POST', body: JSON.stringify(body) })
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'recurrences'] })
      qc.invalidateQueries({ queryKey: ['wheel'] })
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/recurrences/${recurrence!.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'recurrences'] })
      onDone()
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }

  const daySelect = (
    <>
      <Select aria-label="Day rule" value={s.on} onChange={(e) => setSchedule({ on: e.target.value as Schedule['on'] })} className="py-1">
        <option value="day">on day</option>
        <option value="weekday">on the</option>
      </Select>
      {s.on === 'day' ? (
        <Select aria-label="Day of month" value={s.day} onChange={(e) => setSchedule({ day: Number(e.target.value) })} className="py-1">
          {Array.from({ length: 28 }, (_, i) => i + 1).map((d) => (
            <option key={d} value={d}>
              {d}
            </option>
          ))}
          <option value={-1}>last</option>
        </Select>
      ) : (
        <>
          <Select aria-label="Ordinal" value={s.ordinal} onChange={(e) => setSchedule({ ordinal: Number(e.target.value) })} className="py-1">
            {ordinals.map(([n, l]) => (
              <option key={n} value={n}>
                {l}
              </option>
            ))}
          </Select>
          <Select aria-label="Weekday" value={s.weekday} onChange={(e) => setSchedule({ weekday: e.target.value })} className="py-1">
            {weekdayCodes.map((d) => (
              <option key={d} value={d}>
                {weekdayNames[d]}
              </option>
            ))}
          </Select>
        </>
      )}
    </>
  )

  return (
    <form onSubmit={submit} className="mt-4 space-y-4 rounded-lg border border-slate-200 bg-white p-4">
      <h2 className="font-semibold">{recurrence ? 'Edit recurring work' : 'New recurring work'}</h2>
      <label className="block">
        <span className="text-xs font-medium text-slate-500">Title</span>
        <Input aria-label="Title" required value={form.title} onChange={(e) => set({ title: e.target.value })} className="w-full" placeholder="Access review {{quarter}} {{year}}" />
        <span className="text-xs text-slate-500">
          Use {'{{date}}'}, {'{{year}}'}, {'{{month}}'} or {'{{quarter}}'} to put the due date in each item's title.
        </span>
      </label>
      <label className="block">
        <span className="text-xs font-medium text-slate-500">Description</span>
        <textarea
          aria-label="Description"
          rows={3}
          value={form.description}
          onChange={(e) => set({ description: e.target.value })}
          className="w-full rounded-md border border-slate-300 px-3 py-1.5 text-sm focus:border-brand-500 focus:outline-none"
        />
      </label>
      <fieldset className="min-w-0 space-y-2 rounded-md border border-slate-200 p-3">
        <legend className="px-1 text-xs font-medium text-slate-500">Schedule</legend>
        <div className="flex flex-wrap items-center gap-2 text-sm">
          <Select aria-label="Repeat" value={s.repeat} onChange={(e) => setSchedule({ repeat: e.target.value as Schedule['repeat'], custom: s.custom || rrule })} className="py-1">
            <option value="yearly">Every year</option>
            <option value="monthly">Every few months</option>
            <option value="weekly">Every week</option>
            <option value="custom">Custom (RRULE)</option>
          </Select>
          {s.repeat === 'yearly' && (
            <>
              <span>in</span>
              <Select aria-label="Month" value={s.month} onChange={(e) => setSchedule({ month: Number(e.target.value) })} className="py-1">
                {monthNames.map((m, i) => (
                  <option key={m} value={i + 1}>
                    {m}
                  </option>
                ))}
              </Select>
              {daySelect}
            </>
          )}
          {s.repeat === 'monthly' && (
            <>
              <Select aria-label="Every" value={s.every} onChange={(e) => setSchedule({ every: Number(e.target.value) })} className="py-1">
                <option value={1}>every month</option>
                <option value={2}>every 2 months</option>
                <option value={3}>every quarter</option>
                <option value={4}>every 4 months</option>
                <option value={6}>every 6 months</option>
              </Select>
              {daySelect}
            </>
          )}
          {s.repeat === 'weekly' && (
            <span className="flex flex-wrap gap-1">
              {weekdayCodes.map((d) => (
                <label key={d} className={clsx('cursor-pointer rounded border px-2 py-1 text-xs', s.weekdays.includes(d) ? 'border-brand-500 bg-brand-50 text-brand-700' : 'border-slate-300')}>
                  <input
                    type="checkbox"
                    className="sr-only"
                    checked={s.weekdays.includes(d)}
                    onChange={(e) => setSchedule({ weekdays: e.target.checked ? weekdayCodes.filter((w) => w === d || s.weekdays.includes(w)) : s.weekdays.filter((w) => w !== d) })}
                  />
                  {weekdayNames[d].slice(0, 3)}
                </label>
              ))}
            </span>
          )}
          {s.repeat === 'custom' && (
            <Input aria-label="RRULE" value={s.custom} onChange={(e) => setSchedule({ custom: e.target.value })} className="min-w-0 flex-1 font-mono" placeholder="FREQ=MONTHLY;INTERVAL=2;BYDAY=1MO" />
          )}
        </div>
        <div className="flex flex-wrap items-center gap-4 text-sm">
          <label className="flex items-center gap-2">
            <span className="text-xs font-medium text-slate-500">Starts</span>
            <Input aria-label="Start date" type="date" required value={form.startDate} onChange={(e) => set({ startDate: e.target.value })} className="py-1" />
          </label>
          <label className="flex items-center gap-2">
            <span className="text-xs font-medium text-slate-500">Create items</span>
            <Input aria-label="Lead days" type="number" min={0} max={365} value={form.leadDays} onChange={(e) => set({ leadDays: Number(e.target.value) })} className="w-20 py-1" />
            <span className="text-xs text-slate-500">days before the due date</span>
          </label>
        </div>
        <div className="text-xs text-slate-600" aria-live="polite">
          {preview.data && (
            <>
              <span className="font-medium">{describeRule(preview.data.rrule)}.</span>{' '}
              {preview.data.dates.length ? `Next: ${preview.data.dates.join(', ')}` : 'No upcoming dates.'}
            </>
          )}
          {preview.error && <span className="text-red-600">{preview.error.message}</span>}
        </div>
      </fieldset>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3 text-sm">
        <label className="min-w-0">
          <span className="text-xs font-medium text-slate-500">Item type</span>
          <Select aria-label="Item type" value={form.type} onChange={(e) => set({ type: e.target.value })} className="w-full min-w-0 py-1">
            {(types.data ?? []).map((t) => (
              <option key={t.key} value={t.key}>
                {t.name}
              </option>
            ))}
          </Select>
        </label>
        <label className="min-w-0">
          <span className="text-xs font-medium text-slate-500">Category</span>
          <Input aria-label="Category" value={form.category} onChange={(e) => set({ category: e.target.value })} className="w-full min-w-0 py-1" placeholder="Reviews" />
        </label>
        <label className="min-w-0">
          <span className="text-xs font-medium text-slate-500">Priority</span>
          <Select aria-label="Priority" value={form.priority} onChange={(e) => set({ priority: e.target.value as Priority })} className="w-full min-w-0 py-1">
            {priorities.map((p) => (
              <option key={p} value={p}>
                {p[0].toUpperCase() + p.slice(1)}
              </option>
            ))}
          </Select>
        </label>
        <div className="min-w-0">
          <span className="block text-xs font-medium text-slate-500">Owner</span>
          <div className="py-1">
            <UserPicker label="owner" value={form.owner} onChange={(owner) => set({ owner })} />
          </div>
        </div>
      </div>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={form.active} onChange={(e) => set({ active: e.target.checked })} />
        Active
      </label>
      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={save.isPending}>
          {recurrence ? 'Save' : 'Create'}
        </Button>
        <Button type="button" variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {recurrence && (
          <Button type="button" variant="danger" className="ml-auto" onClick={() => remove.mutate()} disabled={remove.isPending}>
            Delete
          </Button>
        )}
      </div>
    </form>
  )
}
