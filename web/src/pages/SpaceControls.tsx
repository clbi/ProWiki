import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import clsx from 'clsx'
import { CircleAlert, FileText, Plus, ShieldAlert, Trash2, X } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { ControlStatusPill, LinkAdder, RequirementPicker } from '../components/ControlBits'
import { Avatar, UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Control, type ControlInput, type ControlLinkKind, type ControlStatus, type Effectiveness, type RequirementRef, type UserRef } from '../lib/api'
import { controlStatuses, controlsQuery, effectivenessLabels, emptyControl, filterControls, inputOfControl, nextRef } from '../lib/controls'
import { ExportLinks } from '../components/ExportLinks'
import { Attachments } from '../components/Attachments'

/** Control catalog of a space (spec 5.3). */
export function SpaceControls({ spaceKey, initial }: { spaceKey: string; initial?: string }) {
  const data = useQuery(controlsQuery(spaceKey))
  const [selected, setSelected] = useState<string | 'new' | null>(initial ?? null)
  const [q, setQ] = useState('')
  const [status, setStatus] = useState<ControlStatus | ''>('')
  const [overdue, setOverdue] = useState(false)
  const [lastSaved, setLastSaved] = useState<Control | null>(null)
  if (data.isError) return <ErrorText error={data.error} />
  if (!data.data) return null
  const { controls, canEdit } = data.data
  const shown = filterControls(controls, q, status, overdue)
  const current = controls.find((c) => c.id === selected) ?? (lastSaved?.id === selected ? lastSaved : undefined)

  return (
    <div className="mx-auto max-w-7xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Controls</h1>
        <span className="text-sm text-slate-500">{controls.length} in this space</span>
        <span className="ml-auto">
          <ExportLinks path={`/spaces/${spaceKey}/exports/controls`} />
        </span>
        {canEdit && (
          <Button onClick={() => setSelected('new')}>
            <Plus className="size-4" aria-hidden /> New control
          </Button>
        )}
      </div>
      <p className="mt-1 text-sm text-slate-500">Your own measures, mapped to framework requirements, risks and policies.</p>
      <div className="mt-4 flex flex-wrap items-center gap-3">
        <Input aria-label="Filter controls" placeholder="Filter by ref, title or requirement" value={q} onChange={(e) => setQ(e.target.value)} className="w-72" />
        <Select aria-label="Status filter" value={status} onChange={(e) => setStatus(e.target.value as ControlStatus | '')} className="w-44">
          <option value="">Any status</option>
          {controlStatuses.map((s) => (
            <option key={s.value} value={s.value}>
              {s.label}
            </option>
          ))}
        </Select>
        <label className="flex items-center gap-2 text-sm text-slate-600">
          <input type="checkbox" checked={overdue} onChange={(e) => setOverdue(e.target.checked)} /> Test or evidence overdue
        </label>
      </div>

      <div className="mt-4 flex gap-6">
        <div className="min-w-0 flex-1 overflow-x-auto rounded-lg border border-slate-200 bg-white">
          {shown.length === 0 ? (
            <p className="p-6 text-sm text-slate-500">{controls.length ? 'No control matches the filter.' : 'No controls yet.'}</p>
          ) : (
            <table className="w-full text-sm">
              <thead className="border-b border-slate-200 text-left text-xs text-slate-500">
                <tr>
                  <th className="px-3 py-2 font-medium">Control</th>
                  <th className="px-3 py-2 font-medium">Owner</th>
                  <th className="px-3 py-2 font-medium">Status</th>
                  <th className="px-3 py-2 font-medium">Requirements</th>
                  <th className="px-3 py-2 font-medium">Next test</th>
                  <th className="px-3 py-2 font-medium">Evidence due</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((c) => (
                  <tr
                    key={c.id}
                    className={clsx('cursor-pointer border-b border-slate-100 last:border-0 hover:bg-slate-50', selected === c.id && 'bg-brand-50')}
                    onClick={() => setSelected(c.id)}
                  >
                    <td className="min-w-56 px-3 py-2">
                      <button type="button" className="text-left" onClick={() => setSelected(c.id)}>
                        <span className="font-medium text-brand-700">{c.ref}</span> {c.title}
                      </button>
                      {c.links.some((l) => l.kind === 'mitigates') && (
                        <div className="text-xs text-slate-500">Mitigates {c.links.filter((l) => l.kind === 'mitigates').length} risk(s)</div>
                      )}
                    </td>
                    <td className="px-3 py-2">{c.owner ? <Avatar user={c.owner} /> : <span className="text-slate-400">—</span>}</td>
                    <td className="px-3 py-2">
                      <ControlStatusPill status={c.status} />
                      {c.effectiveness && <div className="mt-0.5 text-xs text-slate-500">{effectivenessLabels[c.effectiveness]}</div>}
                    </td>
                    <td className="px-3 py-2 text-xs text-slate-600">
                      {c.requirements.slice(0, 4).map((r) => r.ref).join(', ')}
                      {c.requirements.length > 4 && ` +${c.requirements.length - 4}`}
                    </td>
                    <td className={clsx('px-3 py-2 whitespace-nowrap', c.testOverdue && 'font-medium text-red-700')}>
                      {c.testOverdue && <CircleAlert className="mr-1 inline size-3.5" aria-label="Overdue" />}
                      {c.nextTestDue ?? (c.testFrequencyMonths ? 'Not tested' : '—')}
                    </td>
                    <td className={clsx('px-3 py-2 whitespace-nowrap', c.evidenceOverdue && 'font-medium text-red-700')}>
                      {c.evidenceOverdue && <CircleAlert className="mr-1 inline size-3.5" aria-label="Evidence overdue" />}
                      {c.nextEvidenceDue ?? (c.evidenceFrequencyMonths ? 'No evidence' : '—')}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
        {selected && (
          <ControlEditor
            key={selected}
            spaceKey={spaceKey}
            control={current}
            canEdit={canEdit}
            suggestedRef={nextRef(controls)}
            onClose={() => setSelected(null)}
            onSaved={(c) => {
              setLastSaved(c)
              setSelected(c.id)
            }}
          />
        )}
      </div>
    </div>
  )
}

function ControlEditor({
  spaceKey,
  control,
  canEdit,
  suggestedRef,
  onClose,
  onSaved,
}: {
  spaceKey: string
  control?: Control
  canEdit: boolean
  suggestedRef: string
  onClose: () => void
  onSaved: (c: Control) => void
}) {
  const qc = useQueryClient()
  const [form, setForm] = useState<ControlInput>(control ? inputOfControl(control) : { ...emptyControl, ref: suggestedRef })
  const [reqs, setReqs] = useState<RequirementRef[]>(control?.requirements ?? [])
  const [owner, setOwner] = useState<UserRef | null>(control?.owner ?? null)
  const [saved, setSaved] = useState(false)
  const set = (patch: Partial<ControlInput>) => {
    setForm({ ...form, ...patch })
    setSaved(false)
  }
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'controls'] })
    qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'soa'] })
    qc.invalidateQueries({ queryKey: ['compliance'] })
  }
  const save = useMutation({
    mutationFn: () => {
      const body = JSON.stringify({ ...form, ownerId: owner?.id ?? null, requirementIds: reqs.map((r) => r.id) })
      return control ? api<Control>(`/controls/${control.id}`, { method: 'PUT', body }) : api<Control>(`/spaces/${spaceKey}/controls`, { method: 'POST', body })
    },
    onSuccess: (c) => {
      refresh()
      setSaved(true)
      onSaved(c)
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/controls/${control?.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      refresh()
      onClose()
    },
  })
  const link = useMutation({
    mutationFn: ({ kind, target }: { kind: ControlLinkKind; target: { item?: string; pageId?: string } }) =>
      api<Control>(`/controls/${control?.id}/links`, { method: 'POST', body: JSON.stringify({ kind, ...target }) }),
    onSuccess: (c) => {
      refresh()
      // Linking evidence starts a new interval; keep the form in step so saving does not undo it.
      if (c?.lastEvidenceAt) setForm((f) => ({ ...f, lastEvidenceAt: c.lastEvidenceAt }))
    },
  })
  const unlink = useMutation({
    mutationFn: (id: string) => api<Control>(`/controls/${control?.id}/links/${id}`, { method: 'DELETE' }),
    onSuccess: refresh,
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate()
  }

  return (
    <aside className="w-96 shrink-0 self-start rounded-lg border border-slate-200 bg-white p-4" aria-label="Control details">
      <div className="mb-3 flex items-center justify-between">
        <h2 className="font-semibold">{control ? `${control.ref} ${control.title}` : 'New control'}</h2>
        <button type="button" aria-label="Close" className="rounded p-1 text-slate-500 hover:bg-slate-100" onClick={onClose}>
          <X className="size-4" aria-hidden />
        </button>
      </div>
      <form onSubmit={submit} className="space-y-3 text-sm">
        <fieldset disabled={!canEdit} className="min-w-0 space-y-3">
          <div className="grid grid-cols-[6rem_minmax(0,1fr)] gap-2">
            <label>
              <span className="text-xs font-medium text-slate-500">Ref</span>
              <Input value={form.ref} onChange={(e) => set({ ref: e.target.value })} className="w-full min-w-0 py-1" aria-label="Ref" required />
            </label>
            <label>
              <span className="text-xs font-medium text-slate-500">Title</span>
              <Input value={form.title} onChange={(e) => set({ title: e.target.value })} className="w-full min-w-0 py-1" aria-label="Title" required />
            </label>
          </div>
          <label className="block">
            <span className="text-xs font-medium text-slate-500">Description</span>
            <textarea
              aria-label="Description"
              rows={3}
              value={form.description}
              onChange={(e) => set({ description: e.target.value })}
              className="w-full rounded-md border border-slate-300 px-2 py-1 focus:border-blue-500 focus:outline-none"
            />
          </label>
          <div>
            <span className="block text-xs font-medium text-slate-500">Owner</span>
            {canEdit ? (
              <UserPicker label="control owner" value={owner} onChange={(u) => {
                setOwner(u)
                setSaved(false)
              }} />
            ) : (
              <div>{owner?.displayName ?? '—'}</div>
            )}
          </div>
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-2">
            <label>
              <span className="text-xs font-medium text-slate-500">Status</span>
              <Select aria-label="Status" value={form.status} onChange={(e) => set({ status: e.target.value as ControlStatus })} className="w-full min-w-0 py-1">
                {controlStatuses.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </Select>
            </label>
            <label>
              <span className="text-xs font-medium text-slate-500">Effectiveness</span>
              <Select aria-label="Effectiveness" value={form.effectiveness} onChange={(e) => set({ effectiveness: e.target.value as Effectiveness })} className="w-full min-w-0 py-1">
                {Object.entries(effectivenessLabels).map(([v, l]) => (
                  <option key={v} value={v}>
                    {l}
                  </option>
                ))}
              </Select>
            </label>
            <label>
              <span className="text-xs font-medium text-slate-500">Test every (months)</span>
              <Input
                aria-label="Test every (months)"
                type="number"
                min={1}
                max={60}
                value={form.testFrequencyMonths ?? ''}
                onChange={(e) => set({ testFrequencyMonths: e.target.value ? Number(e.target.value) : null })}
                className="w-full min-w-0 py-1"
              />
            </label>
            <label>
              <span className="text-xs font-medium text-slate-500">Last tested</span>
              <Input aria-label="Last tested" type="date" value={form.lastTestedAt ?? ''} onChange={(e) => set({ lastTestedAt: e.target.value || null })} className="w-full min-w-0 py-1" />
            </label>
          </div>
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={form.scheduleTests} disabled={!form.testFrequencyMonths} onChange={(e) => set({ scheduleTests: e.target.checked })} />
            Create test items
            <span className="text-xs text-slate-500">(a control test item is created ahead of each due test and its result updates effectiveness)</span>
          </label>
          {control?.nextTestDue && (
            <p className={clsx('text-xs', control.testOverdue ? 'font-medium text-red-700' : 'text-slate-500')}>
              Next test due {control.nextTestDue}
              {control.testOverdue && ' (overdue)'}
            </p>
          )}
          <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)] gap-2">
            <label>
              <span className="text-xs font-medium text-slate-500">Evidence every (months)</span>
              <Input
                aria-label="Evidence every (months)"
                type="number"
                min={1}
                max={60}
                value={form.evidenceFrequencyMonths ?? ''}
                onChange={(e) => set({ evidenceFrequencyMonths: e.target.value ? Number(e.target.value) : null })}
                className="w-full min-w-0 py-1"
              />
            </label>
            <label>
              <span className="text-xs font-medium text-slate-500">Last evidence</span>
              <Input aria-label="Last evidence" type="date" value={form.lastEvidenceAt ?? ''} onChange={(e) => set({ lastEvidenceAt: e.target.value || null })} className="w-full min-w-0 py-1" />
            </label>
          </div>
          {form.evidenceFrequencyMonths && (
            <div className="space-y-0.5 text-xs">
              {(control?.nextEvidenceDue || control?.evidenceOverdue) && (
                <p className={control.evidenceOverdue ? 'font-medium text-red-700' : 'text-slate-500'}>
                  {control.nextEvidenceDue ? `Next evidence due ${control.nextEvidenceDue}` : 'No evidence yet'}
                  {control.evidenceOverdue && ' (overdue)'}
                </p>
              )}
              <p className="text-slate-500">The owner is reminded two weeks ahead and when it is due. Attaching a file or linking evidence starts a new interval.</p>
            </div>
          )}
          <label className="block">
            <span className="text-xs font-medium text-slate-500">Evidence notes</span>
            <textarea
              aria-label="Evidence notes"
              rows={2}
              placeholder="Where the evidence lives, such as reports, tickets or links"
              value={form.evidence}
              onChange={(e) => set({ evidence: e.target.value })}
              className="w-full rounded-md border border-slate-300 px-2 py-1 focus:border-blue-500 focus:outline-none"
            />
          </label>
          <div>
            <span className="text-xs font-medium text-slate-500">Requirements</span>
            {canEdit ? (
              <RequirementPicker value={reqs} onChange={(v) => {
                setReqs(v)
                setSaved(false)
              }} />
            ) : (
              <ul className="text-xs">
                {reqs.map((r) => (
                  <li key={r.id}>
                    {r.ref} {r.title}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </fieldset>
        <ErrorText error={save.error ?? remove.error} />
        {canEdit && (
          <div className="flex items-center gap-2">
            <Button type="submit" disabled={save.isPending}>
              {control ? 'Save control' : 'Create control'}
            </Button>
            {saved && <span className="text-green-700">Saved.</span>}
            {control && (
              <Button
                type="button"
                variant="danger"
                className="ml-auto"
                onClick={() => {
                  if (window.confirm(`Delete control ${control.ref}?`)) remove.mutate()
                }}
              >
                <Trash2 className="size-4" aria-hidden /> Delete
              </Button>
            )}
          </div>
        )}
      </form>

      {control && (
        <section className="mt-5 border-t border-slate-200 pt-4 text-sm" aria-label="Links">
          <h3 className="mb-2 text-xs font-semibold tracking-wide text-slate-500 uppercase">Risks, evidence and policies</h3>
          <ul className="mb-3 space-y-1">
            {control.links.length === 0 && <li className="text-slate-500">Nothing linked yet.</li>}
            {control.links.map((l) => (
              <li key={l.id} className="flex items-center gap-2">
                {l.kind === 'policy' ? <FileText className="size-4 text-slate-400" aria-hidden /> : <ShieldAlert className="size-4 text-slate-400" aria-hidden />}
                <span className="w-20 shrink-0 text-xs text-slate-500">{l.kind === 'mitigates' ? 'mitigates' : l.kind === 'evidence' ? 'evidence' : 'policy'}</span>
                {l.itemKey ? (
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: l.spaceKey, itemKey: l.itemKey }} className={clsx('truncate hover:underline', l.done && 'line-through')}>
                    <span className="font-medium">{l.itemKey}</span> {l.title}
                  </Link>
                ) : (
                  <Link to="/spaces/$key/pages/$pageId" params={{ key: l.spaceKey, pageId: l.pageId ?? '' }} search={{}} className="truncate hover:underline">
                    {l.title}
                  </Link>
                )}
                {canEdit && (
                  <button type="button" aria-label={`Unlink ${l.title}`} className="ml-auto rounded p-0.5 text-slate-400 hover:text-red-600" onClick={() => unlink.mutate(l.id)}>
                    <X className="size-3.5" aria-hidden />
                  </button>
                )}
              </li>
            ))}
          </ul>
          {canEdit && <LinkAdder pending={link.isPending} onAdd={(kind, target) => link.mutate({ kind, target })} />}
          <ErrorText error={link.error ?? unlink.error} />
        </section>
      )}
      {control && (
        <Attachments
          owner={`/controls/${control.id}`}
          canEdit={canEdit}
          title="Evidence files"
          className="mt-4 border-0 p-0"
          onUploaded={() => {
            refresh()
            setForm((f) => ({ ...f, lastEvidenceAt: new Date().toISOString().slice(0, 10) }))
          }}
        />
      )}
    </aside>
  )
}
