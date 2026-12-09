import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { ArrowDown, ArrowUp, Download, Plus, Trash2, X } from 'lucide-react'
import { useState } from 'react'
import { TypeIcon } from '../components/ItemBits'
import { AddPrincipal } from '../components/RestrictionsPanel'
import { AutomationRules, GitLabSettings } from './AutomationSettings'
import { TemplateSettings } from './TemplateSettings'
import { SpaceLifecycle } from '../components/SpaceArchive'
import { MailboxSettings } from './MailboxSettings'
import { TrackerSettings } from './TrackerSettings'
import { WebhookSettings } from './WebhookSettings'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type FieldDef, type FieldType, type ItemType, type RestrictionPrincipal, type Scoring, type ScoringModel, type Space, type Status, type StatusCategory, type Transition, type Workflow } from '../lib/api'
import { categoryLabel, itemTypesQuery, typeColors, workflowsQuery } from '../lib/items'
import { spaceQuery } from '../lib/spaces'
import { groupsQuery } from '../lib/groups'

const categories: StatusCategory[] = ['todo', 'in_progress', 'done']
const fieldTypes: FieldType[] = ['text', 'number', 'select', 'multi_select', 'user', 'date', 'url', 'rating', 'yes_no']

const scoringModels: { model: ScoringModel; label: string; inputs: string[] }[] = [
  { model: 'rice', label: 'RICE (reach × impact × confidence% ÷ effort)', inputs: ['reach', 'impact', 'confidence', 'effort'] },
  { model: 'ice', label: 'ICE (impact × confidence × ease)', inputs: ['impact', 'confidence', 'ease'] },
  { model: 'value_effort', label: 'Value ÷ effort', inputs: ['value', 'effort'] },
  { model: 'weighted', label: 'Weighted criteria', inputs: [] },
]

/** Space admin settings for item types and workflows. */
export function SpaceSettings({ spaceKey }: { spaceKey: string }) {
  const space = useQuery(spaceQuery(spaceKey))
  const [chosen, setTab] = useState<'types' | 'workflows' | 'templates' | 'automation' | 'mailboxes' | 'gitlab' | 'sync' | 'webhooks' | 'ai' | 'export' | 'lifecycle'>('types')
  if (!space.data) return null
  // Archived spaces are read-only: only archive, restore, delete and export apply.
  const limited = !!space.data.archivedAt || space.data.myRole !== 'admin'
  const tab = limited && chosen !== 'export' ? 'lifecycle' : chosen
  return (
    <div className="mx-auto max-w-5xl">
      <h1 className="text-2xl font-semibold tracking-tight">Space settings</h1>
      <div role="tablist" className="mt-4 mb-6 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {(
          [
            ['types', 'Item types'],
            ['workflows', 'Workflows'],
            ['templates', 'Page templates'],
            ['automation', 'Automation'],
            ['mailboxes', 'Mailboxes'],
            ['gitlab', 'GitLab'],
            ['sync', 'Issue sync'],
            ['webhooks', 'Webhooks'],
            ['ai', 'AI'],
            ['export', 'Export'],
            ['lifecycle', 'Archive and delete'],
          ] as const
        )
          .filter(([t]) => !limited || t === 'lifecycle' || t === 'export')
          .map(([t, label]) => (
          <button
            key={t}
            role="tab"
            aria-selected={tab === t}
            className={clsx('-mb-px border-b-2 pb-2', tab === t ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => setTab(t)}
          >
            {label}
          </button>
        ))}
      </div>
      {tab === 'types' && <ItemTypes spaceKey={spaceKey} />}
      {tab === 'workflows' && <Workflows spaceKey={spaceKey} />}
      {tab === 'templates' && <TemplateSettings spaceKey={spaceKey} />}
      {tab === 'automation' && <AutomationRules spaceKey={spaceKey} />}
      {tab === 'mailboxes' && <MailboxSettings spaceKey={spaceKey} />}
      {tab === 'gitlab' && <GitLabSettings spaceKey={spaceKey} />}
      {tab === 'sync' && <TrackerSettings spaceKey={spaceKey} />}
      {tab === 'webhooks' && <WebhookSettings spaceKey={spaceKey} />}
      {tab === 'ai' && <SpaceAiSettings spaceKey={spaceKey} />}
      {tab === 'export' && <SpaceExport spaceKey={spaceKey} />}
      {tab === 'lifecycle' && <SpaceLifecycle space={space.data} />}
    </div>
  )
}

// ---- export ----

function SpaceExport({ spaceKey }: { spaceKey: string }) {
  return (
    <div className="max-w-2xl rounded-lg border border-slate-200 bg-white p-4 text-sm">
      <h2 className="font-medium">Export the whole space</h2>
      <p className="mt-1 text-slate-600">
        A ZIP file with the space settings, members, item types, workflows, controls, recurring work, page templates, every page and item as JSON
        (with comments, history and versions) and all attachments. The export is recorded in the audit log.
      </p>
      <a
        href={`/api/v1/spaces/${spaceKey}/export`}
        download
        className="mt-3 inline-flex items-center gap-1.5 rounded-md bg-brand-600 px-3 py-1.5 font-medium text-white hover:bg-brand-700"
      >
        <Download className="size-4" aria-hidden /> Download export
      </a>
      <p className="mt-3 text-slate-500">Registers (items, risks, controls, page register, Statement of Applicability) also export to Excel and CSV from their own pages.</p>
    </div>
  )
}

// ---- AI ----

function SpaceAiSettings({ spaceKey }: { spaceKey: string }) {
  const qc = useQueryClient()
  const space = useQuery(spaceQuery(spaceKey))
  const save = useMutation({
    mutationFn: (aiEnabled: boolean) => api<Space>(`/spaces/${spaceKey}`, { method: 'PATCH', body: JSON.stringify({ aiEnabled }) }),
    onSuccess: (s) => qc.setQueryData(['spaces', spaceKey], s),
  })
  if (!space.data) return null
  return (
    <div className="max-w-2xl rounded-lg border border-slate-200 bg-white p-4 text-sm">
      <label className="flex items-center gap-2 font-medium">
        <input type="checkbox" checked={space.data.aiEnabled} disabled={save.isPending} onChange={(e) => save.mutate(e.target.checked)} />
        Allow AI in this space
      </label>
      <p className="mt-2 text-slate-600">
        When this is off, the in-app assistant and MCP clients such as GitHub Copilot cannot see or change anything in this space, for anyone. Use it
        for sensitive content such as HR or incident details.
      </p>
      <ErrorText error={save.error} />
    </div>
  )
}

// ---- item types ----

function ItemTypes({ spaceKey }: { spaceKey: string }) {
  const types = useQuery(itemTypesQuery(spaceKey))
  const workflows = useQuery(workflowsQuery(spaceKey))
  const [open, setOpen] = useState<string | null>(null)
  const qc = useQueryClient()
  const discovery = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/discovery`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey] }),
  })
  if (!types.data || !workflows.data) return null
  const blank: ItemType = {
    id: '',
    key: '',
    name: '',
    description: '',
    color: 'slate',
    workflowId: workflows.data[0]?.id ?? '',
    level: 0,
    position: 0,
    fields: [],
    scoring: null,
    risk: false,
    milestone: false,
    dueInDays: 0,
    reporting: false,
    notifyGroupId: null,
  }
  const hasIdeas = types.data.some((t) => t.key === 'idea')
  return (
    <div className="space-y-2">
      {types.data.map((t) => (
        <div key={t.id} className="rounded-lg border border-slate-200 bg-white">
          <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === t.id} onClick={() => setOpen(open === t.id ? null : t.id)}>
            <TypeIcon color={t.color} name={t.name} />
            <span className="font-medium">{t.name}</span>
            <span className="font-mono text-xs text-slate-500">{t.key}</span>
            <span className="ml-auto text-xs text-slate-500">
              level {t.level} · {workflows.data.find((w) => w.id === t.workflowId)?.name} · {t.fields.length} fields
            </span>
          </button>
          {open === t.id && <TypeForm key={t.id} spaceKey={spaceKey} initial={t} types={types.data} workflows={workflows.data} onDone={() => setOpen(null)} />}
        </div>
      ))}
      <div className="rounded-lg border border-dashed border-slate-300 bg-white">
        {open === 'new' ? (
          <TypeForm spaceKey={spaceKey} initial={blank} types={types.data} workflows={workflows.data} onDone={() => setOpen(null)} />
        ) : (
          <button type="button" className="flex w-full items-center gap-2 px-4 py-3 text-sm text-slate-600" onClick={() => setOpen('new')}>
            <Plus className="size-4" aria-hidden /> New item type
          </button>
        )}
      </div>
      {!hasIdeas && (
        <div className="flex items-center gap-3 rounded-lg border border-slate-200 bg-white px-4 py-3 text-sm">
          <span className="flex-1 text-slate-600">Ideas usually live in an ideas space. To evaluate ideas in this space too, add the Idea type and Discovery workflow.</span>
          <Button variant="secondary" onClick={() => discovery.mutate()} disabled={discovery.isPending}>
            Add discovery
          </Button>
          <ErrorText error={discovery.error} />
        </div>
      )}
    </div>
  )
}

function TypeForm({
  spaceKey,
  initial,
  types,
  workflows,
  onDone,
}: {
  spaceKey: string
  initial: ItemType
  types: ItemType[]
  workflows: Workflow[]
  onDone: () => void
}) {
  const qc = useQueryClient()
  const [t, setT] = useState<ItemType>(initial)
  const isNew = initial.id === ''
  const set = (patch: Partial<ItemType>) => setT({ ...t, ...patch })
  const setField = (i: number, patch: Partial<FieldDef>) => set({ fields: t.fields.map((f, j) => (j === i ? { ...f, ...patch } : f)) })
  const groups = useQuery(groupsQuery)
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey] })
  const save = useMutation({
    mutationFn: () =>
      api(isNew ? `/spaces/${spaceKey}/item-types` : `/spaces/${spaceKey}/item-types/${initial.key}`, {
        method: isNew ? 'POST' : 'PUT',
        body: JSON.stringify(t),
      }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/item-types/${initial.key}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
  return (
    <div className="space-y-4 border-t border-slate-100 p-4">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <label className="text-sm">
          Name
          <Input className="mt-1 w-full" value={t.name} onChange={(e) => set({ name: e.target.value, key: isNew ? e.target.value.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '') : t.key })} />
        </label>
        <label className="text-sm">
          Key
          <Input className="mt-1 w-full font-mono" value={t.key} disabled={!isNew} onChange={(e) => set({ key: e.target.value })} />
        </label>
        <label className="text-sm">
          Workflow
          <Select className="mt-1 w-full" value={t.workflowId} onChange={(e) => set({ workflowId: e.target.value })}>
            {workflows.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </Select>
        </label>
        <label className="text-sm">
          Hierarchy level
          <Input className="mt-1 w-full" type="number" min={0} max={9} value={t.level} onChange={(e) => set({ level: Number(e.target.value) })} />
        </label>
        <label className="text-sm" title="New items without a due date get one this many days out, such as 3 for a 72-hour deadline. 0 for none.">
          Due in days
          <Input className="mt-1 w-full" type="number" min={0} max={365} value={t.dueInDays} onChange={(e) => set({ dueInDays: Number(e.target.value) })} />
        </label>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        Color
        {typeColors.map((c) => (
          <button
            key={c}
            type="button"
            aria-label={c}
            aria-pressed={t.color === c}
            className={clsx('rounded p-0.5', t.color === c && 'ring-2 ring-brand-500')}
            onClick={() => set({ color: c })}
          >
            <TypeIcon color={c} name={t.name || c} />
          </button>
        ))}
        <span className="ml-4 text-xs text-slate-500">Parents must have a higher level, e.g. epic 2 › story 1 › task 0.</span>
      </div>

      <div>
        <h3 className="text-sm font-semibold">Custom fields</h3>
        <div className="mt-2 overflow-x-auto"><table className="w-full text-sm">
          <thead className="text-left text-xs text-slate-500">
            <tr>
              <th className="py-1 pr-2 font-medium">Name</th>
              <th className="py-1 pr-2 font-medium">Key</th>
              <th className="py-1 pr-2 font-medium">Type</th>
              <th className="py-1 pr-2 font-medium">Options</th>
              <th className="py-1 pr-2 font-medium">Required</th>
              <th className="py-1 pr-2 font-medium">Visible to</th>
              {t.reporting && <th className="py-1 pr-2 font-medium">In report form</th>}
              <th />
            </tr>
          </thead>
          <tbody>
            {t.fields.map((f, i) => (
              <tr key={i}>
                <td className="py-1 pr-2">
                  <Input aria-label="Field name" className="w-full" value={f.name} onChange={(e) => setField(i, { name: e.target.value, key: f.id ? f.key : e.target.value.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '') })} />
                </td>
                <td className="py-1 pr-2">
                  <Input aria-label="Field key" className="w-full font-mono" value={f.key} onChange={(e) => setField(i, { key: e.target.value })} />
                </td>
                <td className="py-1 pr-2">
                  <Select aria-label="Field type" value={f.type} onChange={(e) => setField(i, { type: e.target.value as FieldType })}>
                    {fieldTypes.map((ft) => (
                      <option key={ft} value={ft}>
                        {ft.replace('_', ' ')}
                      </option>
                    ))}
                  </Select>
                </td>
                <td className="py-1 pr-2">
                  {(f.type === 'select' || f.type === 'multi_select') && (
                    <Input
                      aria-label="Options"
                      className="w-full"
                      placeholder="comma separated"
                      value={f.options.join(', ')}
                      onChange={(e) => setField(i, { options: e.target.value.split(',').map((o) => o.trimStart()) })}
                    />
                  )}
                  {f.type === 'yes_no' && (
                    <div className="flex flex-wrap items-center gap-2">
                      <label className="flex items-center gap-1 text-xs">
                        <input type="checkbox" checked={f.group === 'screening'} onChange={(e) => setField(i, { group: e.target.checked ? 'screening' : '' })} />
                        Screening
                      </label>
                      <Select
                        aria-label={`On yes, create (${f.name})`}
                        className="py-1 text-xs"
                        value={f.createsType}
                        onChange={(e) => setField(i, { createsType: e.target.value, createsTitle: e.target.value ? f.createsTitle : '' })}
                      >
                        <option value="">On yes: nothing</option>
                        {types.map((ty) => (
                          <option key={ty.key} value={ty.key}>
                            On yes: create {ty.name.toLowerCase()}
                          </option>
                        ))}
                      </Select>
                      {f.createsType && (
                        <Input
                          aria-label={`Follow-up title (${f.name})`}
                          className="min-w-40 flex-1 py-1 text-xs"
                          placeholder={`${f.name}: {{title}}`}
                          value={f.createsTitle}
                          onChange={(e) => setField(i, { createsTitle: e.target.value })}
                        />
                      )}
                    </div>
                  )}
                </td>
                <td className="py-1 pr-2 text-center">
                  <input type="checkbox" aria-label="Required" checked={f.required} onChange={(e) => setField(i, { required: e.target.checked })} />
                </td>
                <td className="py-1 pr-2">
                  <Select
                    aria-label={`Visible to (${f.name})`}
                    value={f.restrictedGroups?.[0] ?? ''}
                    onChange={(e) => setField(i, { restrictedGroups: e.target.value ? [e.target.value] : [] })}
                  >
                    <option value="">Everyone</option>
                    {groups.data?.groups.map((g) => (
                      <option key={g.id} value={g.id}>
                        {g.name} only
                      </option>
                    ))}
                  </Select>
                </td>
                {t.reporting && (
                  <td className="py-1 pr-2 text-center">
                    <input type="checkbox" aria-label={`In report form (${f.name})`} checked={f.onReport} onChange={(e) => setField(i, { onReport: e.target.checked })} />
                  </td>
                )}
                <td className="py-1 text-right">
                  <Button variant="danger" aria-label={`Remove field ${f.name}`} onClick={() => set({ fields: t.fields.filter((_, j) => j !== i) })}>
                    <Trash2 className="size-4" aria-hidden />
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table></div>
        <Button
          variant="secondary"
          className="mt-2"
          onClick={() => set({ fields: [...t.fields, { id: '', key: '', name: '', type: 'text', options: [], required: false, group: '', createsType: '', createsTitle: '', restrictedGroups: [], onReport: false }] })}
        >
          <Plus className="size-4" aria-hidden /> Add field
        </Button>
      </div>
      <ScoringForm fields={t.fields} scoring={t.scoring} onChange={(scoring) => set({ scoring })} />
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.risk} onChange={(e) => set({ risk: e.target.checked })} />
        Risk type: items get a risk assessment and appear in the risk register
      </label>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.milestone} onChange={(e) => set({ milestone: e.target.checked })} />
        Milestone: items show as a diamond at their due date on the timeline
      </label>
      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={t.reporting} onChange={(e) => set({ reporting: e.target.checked })} />
        Reportable: every member can report these from Report an incident, without access to this space (choose the form's fields above)
      </label>
      <label className="flex flex-wrap items-center gap-2 text-sm">
        Notify about new items
        <Select aria-label="Notify group" value={t.notifyGroupId ?? ''} onChange={(e) => set({ notifyGroupId: e.target.value || null })}>
          <option value="">{t.reporting ? 'Space admins' : 'Nobody extra'}</option>
          {groups.data?.groups.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </Select>
        <span className="text-xs text-slate-500">They are told at once and watch the item. Only members of this space are reached.</span>
      </label>
      {!isNew && <TypeRestrictions spaceKey={spaceKey} typeKey={initial.key} />}
      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()}>{isNew ? 'Create type' : 'Save'}</Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {!isNew && (
          <Button variant="danger" className="ml-auto" onClick={() => remove.mutate()}>
            <Trash2 className="size-4" aria-hidden /> Delete type
          </Button>
        )}
      </div>
    </div>
  )
}

/** Who can see items of a type. Saved right away, apart from the type form. */
function TypeRestrictions({ spaceKey, typeKey }: { spaceKey: string; typeKey: string }) {
  const qc = useQueryClient()
  const path = `/spaces/${spaceKey}/item-types/${typeKey}/restrictions`
  const key = ['spaces', spaceKey, 'type-restrictions', typeKey]
  const current = useQuery({ queryKey: key, queryFn: () => api<{ view: RestrictionPrincipal[] }>(path) })
  const save = useMutation({
    mutationFn: (view: RestrictionPrincipal[]) => api<{ view: RestrictionPrincipal[] }>(path, { method: 'PUT', body: JSON.stringify({ view }) }),
    onSuccess: (r) => qc.setQueryData(key, r),
  })
  if (!current.data) return null
  const list = current.data.view
  return (
    <section className="rounded-md border border-slate-200 p-3 text-sm" aria-label="Type restrictions">
      <h3 className="font-semibold">Who can see items of this type</h3>
      <p className="mt-1 text-slate-500">Empty means everyone in the space. Space admins always see them. Changes save right away.</p>
      <ul className="mt-2 flex flex-wrap gap-2">
        {list.map((p) => (
          <li key={p.type + p.id} className="flex items-center gap-1 rounded bg-slate-100 px-2 py-0.5">
            {p.name} <span className="text-xs text-slate-500">({p.type})</span>
            <button
              type="button"
              aria-label={`Remove ${p.name}`}
              onClick={() => save.mutate(list.filter((x) => !(x.type === p.type && x.id === p.id)))}
              className="rounded p-0.5 text-slate-500 hover:bg-slate-200"
            >
              <X className="size-3" aria-hidden />
            </button>
          </li>
        ))}
        {list.length === 0 && <li className="text-slate-500">No restriction</li>}
      </ul>
      <div className="max-w-md">
        <AddPrincipal kind="type" onAdd={(p) => save.mutate([...list, p])} />
      </div>
      <ErrorText error={save.error} />
    </section>
  )
}

// ---- workflows ----

function Workflows({ spaceKey }: { spaceKey: string }) {
  const workflows = useQuery(workflowsQuery(spaceKey))
  const [open, setOpen] = useState<string | null>(null)
  if (!workflows.data) return null
  const blank: Workflow = {
    id: '',
    spaceId: '',
    name: '',
    statuses: [
      { id: '', name: 'To do', category: 'todo', position: 0, wipLimit: null },
      { id: '', name: 'Done', category: 'done', position: 1, wipLimit: null },
    ],
    transitions: [
      { from: '', to: 'To do', name: '', requiredRole: null, requiredFields: [] },
      { from: '', to: 'Done', name: '', requiredRole: null, requiredFields: [] },
    ],
  }
  return (
    <div className="space-y-2">
      {workflows.data.map((w) => (
        <div key={w.id} className="rounded-lg border border-slate-200 bg-white">
          <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === w.id} onClick={() => setOpen(open === w.id ? null : w.id)}>
            <span className="font-medium">{w.name}</span>
            <span className="ml-auto text-xs text-slate-500">{w.statuses.map((s) => s.name).join(' → ')}</span>
          </button>
          {open === w.id && <WorkflowForm key={w.id} spaceKey={spaceKey} initial={w} onDone={() => setOpen(null)} />}
        </div>
      ))}
      <div className="rounded-lg border border-dashed border-slate-300 bg-white">
        {open === 'new' ? (
          <WorkflowForm spaceKey={spaceKey} initial={blank} onDone={() => setOpen(null)} />
        ) : (
          <button type="button" className="flex w-full items-center gap-2 px-4 py-3 text-sm text-slate-600" onClick={() => setOpen('new')}>
            <Plus className="size-4" aria-hidden /> New workflow
          </button>
        )}
      </div>
    </div>
  )
}

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase()

function WorkflowForm({ spaceKey, initial, onDone }: { spaceKey: string; initial: Workflow; onDone: () => void }) {
  const qc = useQueryClient()
  const [w, setW] = useState<Workflow>(initial)
  const isNew = initial.id === ''
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey] })
  const save = useMutation({
    mutationFn: () =>
      api(isNew ? `/spaces/${spaceKey}/workflows` : `/spaces/${spaceKey}/workflows/${initial.id}`, {
        method: isNew ? 'POST' : 'PUT',
        body: JSON.stringify({ ...w, transitions: w.transitions.map((t) => ({ ...t, requiredFields: t.requiredFields.map((f) => f.trim()).filter(Boolean) })) }),
      }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/workflows/${initial.id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })

  const setStatus = (i: number, patch: Partial<Status>) => {
    const old = w.statuses[i]
    const statuses = w.statuses.map((s, j) => (j === i ? { ...s, ...patch } : s))
    // Keep transitions pointing at a renamed status.
    const transitions =
      patch.name !== undefined
        ? w.transitions.map((t) => ({ ...t, from: same(t.from, old.name) ? patch.name! : t.from, to: same(t.to, old.name) ? patch.name! : t.to }))
        : w.transitions
    setW({ ...w, statuses, transitions })
  }
  const moveStatus = (i: number, d: number) => {
    const s = [...w.statuses]
    ;[s[i], s[i + d]] = [s[i + d], s[i]]
    setW({ ...w, statuses: s })
  }
  const removeStatus = (i: number) => {
    const name = w.statuses[i].name
    setW({ ...w, statuses: w.statuses.filter((_, j) => j !== i), transitions: w.transitions.filter((t) => !same(t.from, name) && !same(t.to, name)) })
  }
  const find = (from: string, to: string) => w.transitions.find((t) => same(t.from, from) && same(t.to, to))
  const toggle = (from: string, to: string) => {
    const has = find(from, to)
    setW({
      ...w,
      transitions: has ? w.transitions.filter((t) => t !== has) : [...w.transitions, { from, to, name: '', requiredRole: null, requiredFields: [] }],
    })
  }
  const setTransition = (t: Transition, patch: Partial<Transition>) => setW({ ...w, transitions: w.transitions.map((x) => (x === t ? { ...x, ...patch } : x)) })

  return (
    <div className="space-y-5 border-t border-slate-100 p-4">
      <label className="block max-w-sm text-sm">
        Name
        <Input className="mt-1 w-full" value={w.name} onChange={(e) => setW({ ...w, name: e.target.value })} />
      </label>

      <div>
        <h3 className="text-sm font-semibold">Statuses</h3>
        <p className="text-xs text-slate-500">New items start in the first status. The category decides board grouping and when an item counts as done.</p>
        <ul className="mt-2 space-y-1.5">
          {w.statuses.map((s, i) => (
            <li key={s.id || i} className="flex items-center gap-2">
              <Input aria-label="Status name" value={s.name} onChange={(e) => setStatus(i, { name: e.target.value })} className="w-48" />
              <Select aria-label="Category" value={s.category} onChange={(e) => setStatus(i, { category: e.target.value as StatusCategory })} className="w-36">
                {categories.map((c) => (
                  <option key={c} value={c}>
                    {categoryLabel[c]}
                  </option>
                ))}
              </Select>
              <Input
                aria-label="WIP limit"
                type="number"
                min={1}
                placeholder="WIP limit"
                value={s.wipLimit ?? ''}
                onChange={(e) => setStatus(i, { wipLimit: e.target.value ? Number(e.target.value) : null })}
                className="w-28"
              />
              <Button variant="secondary" aria-label="Move up" disabled={i === 0} onClick={() => moveStatus(i, -1)}>
                <ArrowUp className="size-4" />
              </Button>
              <Button variant="secondary" aria-label="Move down" disabled={i === w.statuses.length - 1} onClick={() => moveStatus(i, 1)}>
                <ArrowDown className="size-4" />
              </Button>
              <Button variant="danger" aria-label={`Remove ${s.name}`} onClick={() => removeStatus(i)}>
                <Trash2 className="size-4" />
              </Button>
            </li>
          ))}
        </ul>
        <Button
          variant="secondary"
          className="mt-2"
          onClick={() => setW({ ...w, statuses: [...w.statuses, { id: '', name: `Status ${w.statuses.length + 1}`, category: 'in_progress', position: w.statuses.length, wipLimit: null }] })}
        >
          <Plus className="size-4" aria-hidden /> Add status
        </Button>
      </div>

      <div>
        <h3 className="text-sm font-semibold">Transitions</h3>
        <p className="text-xs text-slate-500">Tick where items may move. “Any status” allows the move from everywhere.</p>
        <div className="mt-2 overflow-x-auto">
          <table className="text-sm">
            <thead>
              <tr>
                <th className="p-1 text-left text-xs font-medium text-slate-500">From ↓ To →</th>
                {w.statuses.map((s) => (
                  <th key={s.name} className="p-1 text-xs font-medium">
                    {s.name}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {[{ name: '' }, ...w.statuses].map((from) => (
                <tr key={from.name || '*'} className="border-t border-slate-100">
                  <td className="p-1 pr-3 text-xs font-medium">{from.name || 'Any status'}</td>
                  {w.statuses.map((to) => (
                    <td key={to.name} className="p-1 text-center">
                      {!same(from.name, to.name) && (
                        <input type="checkbox" aria-label={`${from.name || 'Any status'} to ${to.name}`} checked={!!find(from.name, to.name)} onChange={() => toggle(from.name, to.name)} />
                      )}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <details className="mt-3">
          <summary className="cursor-pointer text-sm text-slate-600">Conditions ({w.transitions.filter((t) => t.requiredRole || t.requiredFields.length || t.name).length} set)</summary>
          <div className="mt-2 overflow-x-auto"><table className="w-full text-sm">
            <thead className="text-left text-xs text-slate-500">
              <tr>
                <th className="py-1 font-medium">Transition</th>
                <th className="py-1 font-medium">Button label</th>
                <th className="py-1 font-medium">Who</th>
                <th className="py-1 font-medium">Required fields</th>
              </tr>
            </thead>
            <tbody>
              {w.transitions.map((t) => (
                <tr key={`${t.from}>${t.to}`}>
                  <td className="py-1 pr-2 text-xs">
                    {t.from || 'Any'} → {t.to}
                  </td>
                  <td className="py-1 pr-2">
                    <Input aria-label="Button label" className="w-full" value={t.name} onChange={(e) => setTransition(t, { name: e.target.value })} />
                  </td>
                  <td className="py-1 pr-2">
                    <Select aria-label="Who may use it" value={t.requiredRole ?? ''} onChange={(e) => setTransition(t, { requiredRole: (e.target.value || null) as Transition['requiredRole'] })}>
                      <option value="">Editors</option>
                      <option value="admin">Space admins</option>
                    </Select>
                  </td>
                  <td className="py-1">
                    <Input
                      aria-label="Required fields"
                      className="w-full"
                      placeholder="e.g. assignee, estimate, root_cause"
                      value={t.requiredFields.join(', ')}
                      onChange={(e) => setTransition(t, { requiredFields: e.target.value.split(',').map((f) => f.trimStart()) })}
                    />
                  </td>
                </tr>
              ))}
            </tbody>
          </table></div>
        </details>
      </div>

      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()}>{isNew ? 'Create workflow' : 'Save'}</Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {!isNew && (
          <Button variant="danger" className="ml-auto" onClick={() => remove.mutate()}>
            <Trash2 className="size-4" aria-hidden /> Delete workflow
          </Button>
        )}
      </div>
    </div>
  )
}

/** Scoring model of an item type (discovery). Inputs map to number or rating fields. */
function ScoringForm({ fields, scoring, onChange }: { fields: FieldDef[]; scoring: Scoring | null; onChange: (s: Scoring | null) => void }) {
  const numeric = fields.filter((f) => (f.type === 'number' || f.type === 'rating') && f.key)
  const model = scoringModels.find((m) => m.model === scoring?.model)
  const fieldSelect = (label: string, value: string, set: (v: string) => void) => (
    <Select aria-label={label} className="w-full py-1" value={value} onChange={(e) => set(e.target.value)}>
      <option value="">—</option>
      {numeric.map((f) => (
        <option key={f.key} value={f.key}>
          {f.name}
        </option>
      ))}
    </Select>
  )
  return (
    <div>
      <h3 className="text-sm font-semibold">Scoring</h3>
      <p className="text-xs text-slate-500">Scored types appear under Ideas in the space's navigation, ranked by score.</p>
      <Select
        aria-label="Scoring model"
        className="mt-2"
        value={scoring?.model ?? ''}
        onChange={(e) => {
          const m = e.target.value as ScoringModel | ''
          if (!m) return onChange(null)
          const def = scoringModels.find((x) => x.model === m)!
          onChange({
            model: m,
            inputs: Object.fromEntries(def.inputs.map((k) => [k, numeric.find((f) => f.key === k)?.key ?? ''])),
            criteria: m === 'weighted' ? numeric.slice(0, 2).map((f) => ({ field: f.key, weight: 1 })) : undefined,
          })
        }}
      >
        <option value="">Not scored</option>
        {scoringModels.map((m) => (
          <option key={m.model} value={m.model}>
            {m.label}
          </option>
        ))}
      </Select>
      {scoring && model && model.inputs.length > 0 && (
        <div className="mt-2 grid grid-cols-2 gap-2 md:grid-cols-4">
          {model.inputs.map((k) => (
            <label key={k} className="text-xs capitalize">
              {k}
              {fieldSelect(`Scoring input ${k}`, scoring.inputs?.[k] ?? '', (v) => onChange({ ...scoring, inputs: { ...scoring.inputs, [k]: v }, matrixX: undefined, matrixY: undefined }))}
            </label>
          ))}
        </div>
      )}
      {scoring?.model === 'weighted' && (
        <div className="mt-2 space-y-2">
          {(scoring.criteria ?? []).map((c, i) => (
            <div key={i} className="flex items-center gap-2">
              <div className="w-48">
                {fieldSelect(`Criterion ${i + 1}`, c.field, (v) =>
                  onChange({ ...scoring, criteria: scoring.criteria!.map((x, j) => (j === i ? { ...x, field: v } : x)) }),
                )}
              </div>
              <Input
                aria-label={`Weight ${i + 1}`}
                type="number"
                step="0.1"
                className="w-24 py-1"
                value={c.weight}
                onChange={(e) => onChange({ ...scoring, criteria: scoring.criteria!.map((x, j) => (j === i ? { ...x, weight: Number(e.target.value) } : x)) })}
              />
              <Button variant="danger" aria-label={`Remove criterion ${i + 1}`} onClick={() => onChange({ ...scoring, criteria: scoring.criteria!.filter((_, j) => j !== i) })}>
                <Trash2 className="size-4" aria-hidden />
              </Button>
            </div>
          ))}
          <Button variant="secondary" onClick={() => onChange({ ...scoring, criteria: [...(scoring.criteria ?? []), { field: '', weight: 1 }] })}>
            <Plus className="size-4" aria-hidden /> Add criterion
          </Button>
          <p className="text-xs text-slate-500">Score = sum of weight × value. Use a negative weight for costs such as effort or risk.</p>
        </div>
      )}
    </div>
  )
}
