import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ArrowUpRight, CircleAlert, CircleCheck, Eye, EyeOff, CircleDashed, CircleX, GitBranch, GitCommitHorizontal, GitMerge, GitPullRequest, Link2, Pencil, Plus, Trash2, X } from 'lucide-react'
import { type FormEvent, type ReactNode, useEffect, useState } from 'react'
import { Attachments } from '../components/Attachments'
import { DocEditor, DocView } from '../components/Editor'
import { RiskAssessment } from '../components/RiskBits'
import { ControlStatusPill } from '../components/ControlBits'
import { Avatar, CreateItem, PriorityIcon, StatusPill, TypeIcon, UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { useUploader } from '../lib/attachments'
import { api, type Comment, type Doc, type ExternalLink, type FieldDef, type HistoryEntry, type Item, type ItemView, type Priority } from '../lib/api'
import { formatValue, itemQuery, itemsChanged, itemTypesQuery, missingRequired, priorities } from '../lib/items'
import { useMe } from '../lib/session'
import { spacesQuery } from '../lib/spaces'
import { ItemRestrictionsButton } from '../components/ItemRestrictions'
import { ItemTracker } from '../components/ItemTracker'
import { SupportConversation } from '../components/SupportConversation'
import { LabelEditor, LabelList } from '../components/Labels'
import { CycleExecution, TestCoverage, TestHistory, TestScript } from '../components/TestBits'

const emptyDoc: Doc = { type: 'doc', content: [{ type: 'paragraph' }] }

const linkTypes: { value: string; label: string }[] = [
  { value: 'blocks', label: 'blocks' },
  { value: 'relates_to', label: 'relates to' },
  { value: 'duplicates', label: 'duplicates' },
  { value: 'implements', label: 'implements' },
  { value: 'mitigates', label: 'mitigates' },
  { value: 'evidence_for', label: 'is evidence for' },
  { value: 'contract_for', label: 'is contract for' },
  { value: 'tests', label: 'tests' },
]

export function ItemScreen({ spaceKey, itemKey }: { spaceKey: string; itemKey: string }) {
  const view = useQuery(itemQuery(itemKey))
  const qc = useQueryClient()
  const navigate = useNavigate()

  const onView = (v: ItemView) => itemsChanged(qc, v)
  const patch = useMutation({
    mutationFn: (body: Record<string, unknown>) => api<ItemView>(`/items/${itemKey}`, { method: 'PATCH', body: JSON.stringify(body) }),
    onSuccess: onView,
  })
  const transition = useMutation({
    mutationFn: (status: string) => api<ItemView>(`/items/${itemKey}/transition`, { method: 'POST', body: JSON.stringify({ status }) }),
    onSuccess: onView,
  })
  const remove = useMutation({
    mutationFn: () => api(`/items/${itemKey}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: itemQuery(itemKey).queryKey })
      itemsChanged(qc)
      navigate({ to: '/spaces/$key/items', params: { key: spaceKey }, search: {} })
    },
  })

  // An item that moved to another space (an idea moved to an ideas space)
  // is found by its old key: show it under its new one.
  const movedKey = view.data && view.data.item.key !== itemKey ? view.data.item.key : ''
  const movedSpace = view.data?.item.spaceKey ?? ''
  useEffect(() => {
    if (movedKey) navigate({ to: '/spaces/$key/items/$itemKey', params: { key: movedSpace, itemKey: movedKey }, replace: true })
  }, [movedKey, movedSpace, navigate])

  if (view.isError) return <p className="text-slate-600">This item does not exist or you do not have access.</p>
  if (!view.data) return null
  const { item, type, canEdit } = view.data
  const save = (body: Record<string, unknown>) => patch.mutate(body)

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-8 lg:flex-row">
      <div className="min-w-0 flex-1">
        <nav aria-label="Breadcrumb" className="mb-2 flex flex-wrap items-center gap-1.5 text-sm text-slate-500">
          <Link to="/spaces/$key/items" params={{ key: spaceKey }} search={{}} className="hover:underline">
            {spaceKey} items
          </Link>
          {item.parentKey && (
            <>
              <span aria-hidden>/</span>
              <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: item.parentKey }} className="hover:underline">
                {item.parentKey}
              </Link>
            </>
          )}
          <span aria-hidden>/</span>
          <span className="flex items-center gap-1">
            <TypeIcon color={item.typeColor} name={item.typeName} /> {item.key}
          </span>
        </nav>
        <Title title={item.title} canEdit={canEdit} onSave={(title) => save({ title })} />
        <ErrorText error={patch.error ?? transition.error ?? remove.error} />
        <MissingFields fields={missingRequired(type.fields, item.fields)} />

        <Section title="Description">
          <Description
            doc={item.description ?? null}
            canEdit={canEdit}
            owner={`/items/${item.key}`}
            onSave={(description) => patch.mutateAsync({ description })}
          />
        </Section>
        {view.data.support && (
          <SupportConversation
            itemKey={item.key}
            spaceKey={spaceKey}
            statuses={view.data.statuses.map((s) => s.name)}
            currentStatus={item.statusName}
            onChanged={() => qc.invalidateQueries({ queryKey: itemQuery(itemKey).queryKey })}
          />
        )}
        {item.typeKey === 'test-case' && <TestScript itemKey={item.key} canEdit={canEdit} />}
        {item.typeKey === 'test-cycle' && <CycleExecution itemKey={item.key} spaceKey={spaceKey} canEdit={canEdit} />}
        {view.data.links.some((l) => l.type === 'tests' && !l.outward) && <TestCoverage itemKey={item.key} />}
        {view.data.risk && <RiskAssessment view={view.data} />}
        {view.data.controls.length > 0 && <LinkedControls view={view.data} />}
        <Attachments owner={`/items/${item.key}`} canEdit={canEdit} className="mt-6" />

        {type.fields.some((f) => f.group === 'screening') && <Screening view={view.data} canEdit={canEdit} onSave={(fields) => save({ fields })} />}

        {(type.level > 0 || view.data.children.length > 0) && <Children view={view.data} spaceKey={spaceKey} />}
        <Links view={view.data} onView={onView} />
        {item.typeKey === 'test-case' && <TestHistory itemKey={item.key} />}
        {view.data.externalLinks.length > 0 && <Development links={view.data.externalLinks} />}
        <Activity itemKey={itemKey} canEdit={canEdit} />
      </div>

      <aside className="w-full shrink-0 space-y-4 lg:w-80">
        <div>
          {canEdit && view.data.transitions.length > 0 ? (
            <Select
              aria-label="Status"
              value=""
              onChange={(e) => e.target.value && transition.mutate(e.target.value)}
              className="w-full font-semibold"
            >
              <option value="">{item.statusName}</option>
              {view.data.transitions.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.label === t.name ? `→ ${t.name}` : `${t.label} → ${t.name}`}
                </option>
              ))}
            </Select>
          ) : (
            <StatusPill name={item.statusName} category={item.statusCategory} />
          )}
        </div>
        <WatchButton view={view.data} onView={onView} />
        <ItemRestrictionsButton view={view.data} canEdit={canEdit} />
        <ItemTracker itemKey={item.key} canEdit={canEdit} />
        {type.scoring && <Discovery view={view.data} spaceKey={spaceKey} onView={onView} />}
        <dl className="space-y-3 rounded-lg border border-slate-200 bg-white p-4 text-sm">
          <Row label="Assignee">
            {canEdit ? (
              <UserPicker label="assignee" value={item.assignee} onChange={(u) => save({ assigneeId: u?.id ?? null })} />
            ) : item.assignee ? (
              <span className="flex items-center gap-2">
                <Avatar user={item.assignee} /> {item.assignee.displayName}
              </span>
            ) : (
              'Unassigned'
            )}
          </Row>
          <Row label="Reporter">
            <span className="flex items-center gap-2">
              <Avatar user={item.reporter} /> {item.reporter?.displayName ?? '—'}
            </span>
          </Row>
          <Row label="Priority">
            <span className="flex items-center gap-2">
              <PriorityIcon priority={item.priority} />
              {canEdit ? (
                <Select aria-label="Priority" value={item.priority} onChange={(e) => save({ priority: e.target.value as Priority })} className="flex-1 py-1">
                  {priorities.map((p) => (
                    <option key={p} value={p}>
                      {p}
                    </option>
                  ))}
                </Select>
              ) : (
                item.priority
              )}
            </span>
          </Row>
          <Row label="Labels">
            {canEdit ? (
              <LabelEditor labels={item.labels} spaceKey={spaceKey} items onChange={(labels) => save({ labels })} />
            ) : item.labels.length ? (
              <LabelList labels={item.labels} spaceKey={spaceKey} items />
            ) : (
              '—'
            )}
          </Row>
          <Row label="Parent">
            <TextField label="Parent" value={item.parentKey ?? ''} canEdit={canEdit} placeholder="e.g. PROD-1" onSave={(v) => save({ parent: v.trim().toUpperCase() || null })} />
          </Row>
          <Row label="Start date">
            <TextField label="Start date" type="date" value={item.startDate ?? ''} canEdit={canEdit} onSave={(v) => save({ startDate: v || null })} />
          </Row>
          <Row label="Due date">
            <TextField label="Due date" type="date" value={item.dueDate ?? ''} canEdit={canEdit} onSave={(v) => save({ dueDate: v || null })} />
          </Row>
          <Row label="Estimate">
            <TextField
              label="Estimate"
              type="number"
              value={item.estimate === null ? '' : String(item.estimate)}
              canEdit={canEdit}
              onSave={(v) => save({ estimate: v === '' ? null : Number(v) })}
            />
          </Row>
          {type.fields
            .filter((f) => f.group !== 'screening')
            .map((f) => (
            <Row key={f.key} label={f.name + (f.required ? ' *' : '')}>
              <CustomField def={f} view={view.data} canEdit={canEdit} onSave={(v) => save({ fields: { [f.key]: v } })} />
            </Row>
          ))}
        </dl>
        <p className="text-xs text-slate-500">
          Created {new Date(item.createdAt).toLocaleString()}
          <br />
          Updated {new Date(item.updatedAt).toLocaleString()}
          {item.resolvedAt && (
            <>
              <br />
              Resolved {new Date(item.resolvedAt).toLocaleString()}
            </>
          )}
        </p>
        {canEdit && (
          <Button
            variant="danger"
            onClick={() => {
              if (window.confirm(`Delete ${item.key}? Its children lose their parent.`)) remove.mutate()
            }}
          >
            <Trash2 className="size-4" aria-hidden /> Delete item
          </Button>
        )}
      </aside>
    </div>
  )
}

/** Lists required fields that are still empty; they must be filled in before the item can be done. */
function MissingFields({ fields }: { fields: FieldDef[] }) {
  if (fields.length === 0) return null
  return (
    <div role="status" className="mt-3 flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900">
      <CircleAlert className="mt-0.5 size-4 shrink-0" aria-hidden />
      <p>
        Required {fields.length === 1 ? 'field' : 'fields'} missing: <strong>{fields.map((f) => f.name).join(', ')}</strong>. Fill{' '}
        {fields.length === 1 ? 'it' : 'them'} in before the item can be marked done.
      </p>
    </div>
  )
}

function Section({ title, children, action }: { title: string; children: ReactNode; action?: ReactNode }) {
  return (
    <section className="mt-6">
      <div className="mb-2 flex items-center justify-between">
        <h2 className="text-sm font-semibold text-slate-700">{title}</h2>
        {action}
      </div>
      {children}
    </section>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[6.5rem_1fr] items-center gap-2">
      <dt className="text-slate-500">{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </div>
  )
}

function Title({ title, canEdit, onSave }: { title: string; canEdit: boolean; onSave: (t: string) => void }) {
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState(title)
  if (!editing) {
    return (
      <h1
        className={clsx('text-2xl font-semibold tracking-tight', canEdit && 'cursor-text rounded hover:bg-slate-100')}
        onClick={() => {
          if (!canEdit) return
          setDraft(title)
          setEditing(true)
        }}
      >
        {title}
      </h1>
    )
  }
  const commit = () => {
    setEditing(false)
    if (draft.trim() && draft !== title) onSave(draft.trim())
  }
  return (
    <input
      autoFocus
      aria-label="Title"
      className="w-full rounded-md border border-brand-300 px-2 py-1 text-2xl font-semibold tracking-tight outline-none"
      value={draft}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => {
        if (e.key === 'Enter') commit()
        if (e.key === 'Escape') setEditing(false)
      }}
    />
  )
}

function TextField({
  label,
  value,
  canEdit,
  onSave,
  type = 'text',
  placeholder,
}: {
  label: string
  value: string
  canEdit: boolean
  onSave: (v: string) => void
  type?: string
  placeholder?: string
}) {
  const [draft, setDraft] = useState<string | null>(null)
  if (!canEdit) return <span>{value || '—'}</span>
  const commit = () => {
    if (draft !== null && draft !== value) onSave(draft)
    setDraft(null)
  }
  return (
    <Input
      aria-label={label}
      type={type}
      className="w-full py-1"
      placeholder={placeholder}
      value={draft ?? value}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={commit}
      onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()}
    />
  )
}

function CustomField({ def, view, canEdit, onSave }: { def: FieldDef; view: ItemView; canEdit: boolean; onSave: (v: unknown) => void }) {
  const value = view.item.fields[def.key]
  switch (def.type) {
    case 'select':
      return canEdit ? (
        <Select aria-label={def.name} value={(value as string) ?? ''} onChange={(e) => onSave(e.target.value || null)} className="w-full py-1">
          <option value="">—</option>
          {def.options.map((o) => (
            <option key={o}>{o}</option>
          ))}
        </Select>
      ) : (
        <span>{formatValue(value)}</span>
      )
    case 'multi_select': {
      const list = (value as string[]) ?? []
      return canEdit ? (
        <div className="flex flex-wrap gap-x-3 gap-y-1">
          {def.options.map((o) => (
            <label key={o} className="flex items-center gap-1">
              <input
                type="checkbox"
                checked={list.includes(o)}
                onChange={(e) => onSave(e.target.checked ? [...list, o] : list.filter((x) => x !== o))}
              />
              {o}
            </label>
          ))}
        </div>
      ) : (
        <span>{formatValue(value)}</span>
      )
    }
    case 'rating':
      return (
        <span className="flex gap-0.5" role="group" aria-label={def.name}>
          {[1, 2, 3, 4, 5].map((n) => (
            <button
              key={n}
              type="button"
              disabled={!canEdit}
              aria-label={`${n} of 5`}
              className={clsx('text-lg leading-none', (value as number) >= n ? 'text-amber-500' : 'text-slate-300')}
              onClick={() => onSave(value === n ? null : n)}
            >
              ★
            </button>
          ))}
        </span>
      )
    case 'yes_no':
      return <YesNo label={def.name} value={value as boolean | undefined} canEdit={canEdit} onSave={onSave} />
    case 'user': {
      const u = typeof value === 'string' ? (view.fieldUsers[value] ?? { id: value, displayName: value, email: '' }) : null
      return canEdit ? <UserPicker label={def.name} value={u} onChange={(x) => onSave(x?.id ?? null)} /> : <span>{u?.displayName ?? '—'}</span>
    }
    case 'url':
      if (!canEdit && typeof value === 'string')
        return (
          <a href={value} target="_blank" rel="noreferrer noopener" className="text-brand-700 hover:underline">
            {value}
          </a>
        )
      break
  }
  const inputType = def.type === 'number' ? 'number' : def.type === 'date' ? 'date' : def.type === 'url' ? 'url' : 'text'
  return (
    <TextField
      label={def.name}
      type={inputType}
      value={value === undefined || value === null ? '' : String(value)}
      canEdit={canEdit}
      onSave={(v) => onSave(v === '' ? null : def.type === 'number' ? Number(v) : v)}
    />
  )
}

function Description({
  doc,
  canEdit,
  owner,
  onSave,
}: {
  doc: Doc | null
  canEdit: boolean
  owner: string
  onSave: (d: Doc | null) => Promise<unknown>
}) {
  const upload = useUploader(owner)
  const [editing, setEditing] = useState(false)
  const [draft, setDraft] = useState<Doc>(doc ?? emptyDoc)
  if (editing) {
    return (
      <div>
        <DocEditor doc={doc ?? emptyDoc} onChange={setDraft} upload={upload} />
        <div className="mt-2 flex gap-2">
          <Button onClick={() => onSave(draft).then(() => setEditing(false))}>Save</Button>
          <Button variant="secondary" onClick={() => setEditing(false)}>
            Cancel
          </Button>
        </div>
      </div>
    )
  }
  return (
    <div
      className={clsx('rounded-md', canEdit && 'cursor-text hover:bg-slate-50')}
      onClick={() => {
        if (!canEdit) return
        setDraft(doc ?? emptyDoc)
        setEditing(true)
      }}
    >
      {doc ? <DocView doc={doc} /> : <p className="py-2 text-sm text-slate-400">{canEdit ? 'Add a description…' : 'No description.'}</p>}
    </div>
  )
}

function Children({ view, spaceKey }: { view: ItemView; spaceKey: string }) {
  const [adding, setAdding] = useState(false)
  const done = view.children.filter((c) => c.statusCategory === 'done').length
  return (
    <Section
      title={`Child items ${view.children.length ? `(${done}/${view.children.length} done)` : ''}`}
      action={
        view.canEdit && (
          <Button variant="secondary" onClick={() => setAdding(true)} aria-label="Add child item">
            <Plus className="size-4" aria-hidden />
          </Button>
        )
      }
    >
      {view.children.length > 0 && (
        <div className="mb-2 h-1.5 overflow-hidden rounded bg-slate-200">
          <div className="h-full bg-green-500" style={{ width: `${(done / view.children.length) * 100}%` }} />
        </div>
      )}
      {adding && (
        <div className="mb-2">
          <CreateItem spaceKey={spaceKey} parent={view.item.key} onDone={() => setAdding(false)} onCreated={() => setAdding(false)} />
        </div>
      )}
      <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
        {view.children.map((c) => (
          <li key={c.id} className="flex items-center gap-2 px-3 py-2 text-sm">
            <TypeIcon color={c.typeColor} name={c.typeName} />
            <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: c.key }} className="font-mono text-xs text-slate-500 hover:underline">
              {c.key}
            </Link>
            <span className="min-w-0 flex-1 truncate">{c.title}</span>
            <Avatar user={c.assignee} />
            <StatusPill name={c.statusName} category={c.statusCategory} />
          </li>
        ))}
        {view.children.length === 0 && !adding && <li className="px-3 py-2 text-sm text-slate-400">No child items.</li>}
      </ul>
    </Section>
  )
}

function Links({ view, onView }: { view: ItemView; onView: (v: ItemView) => void }) {
  const [adding, setAdding] = useState(false)
  const [type, setType] = useState('relates_to')
  const [target, setTarget] = useState('')
  const add = useMutation({
    mutationFn: () => api<ItemView>(`/items/${view.item.key}/links`, { method: 'POST', body: JSON.stringify({ type, target: target.trim().toUpperCase() }) }),
    onSuccess: (v) => {
      onView(v)
      setTarget('')
      setAdding(false)
    },
  })
  const remove = useMutation({
    mutationFn: (id: string) => api<ItemView>(`/items/${view.item.key}/links/${id}`, { method: 'DELETE' }),
    onSuccess: onView,
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    if (target.trim()) add.mutate()
  }
  if (!view.canEdit && view.links.length === 0) return null
  return (
    <Section
      title="Links"
      action={
        view.canEdit && (
          <Button variant="secondary" onClick={() => setAdding(true)} aria-label="Add link">
            <Link2 className="size-4" aria-hidden />
          </Button>
        )
      }
    >
      {adding && (
        <form onSubmit={submit} className="mb-2 flex flex-wrap gap-2">
          <Select aria-label="Link type" value={type} onChange={(e) => setType(e.target.value)} className="w-40">
            {linkTypes.map((t) => (
              <option key={t.value} value={t.value}>
                {t.label}
              </option>
            ))}
          </Select>
          <Input autoFocus aria-label="Linked item key" placeholder="e.g. PROD-12" value={target} onChange={(e) => setTarget(e.target.value)} className="w-40" />
          <Button type="submit">Link</Button>
          <Button type="button" variant="secondary" onClick={() => setAdding(false)}>
            Cancel
          </Button>
          <div className="basis-full">
            <ErrorText error={add.error} />
          </div>
        </form>
      )}
      <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
        {view.links.map((l) => (
          <li key={l.id} className="flex items-center gap-2 px-3 py-2 text-sm">
            <span className="w-28 shrink-0 text-slate-500">{l.label}</span>
            <TypeIcon color={l.typeColor} name="" />
            <Link
              to="/spaces/$key/items/$itemKey"
              params={{ key: l.itemKey.split('-')[0], itemKey: l.itemKey }}
              className={clsx('font-mono text-xs hover:underline', l.statusCategory === 'done' ? 'text-slate-400 line-through' : 'text-slate-500')}
            >
              {l.itemKey}
            </Link>
            <span className="min-w-0 flex-1 truncate">{l.itemTitle}</span>
            <StatusPill name={l.statusName} category={l.statusCategory} />
            {view.canEdit && (
              <button type="button" aria-label={`Remove link to ${l.itemKey}`} className="text-slate-400 hover:text-red-600" onClick={() => remove.mutate(l.id)}>
                <X className="size-4" />
              </button>
            )}
          </li>
        ))}
        {view.links.length === 0 && <li className="px-3 py-2 text-sm text-slate-400">No links.</li>}
      </ul>
    </Section>
  )
}

const devGroups: { kind: ExternalLink['kind']; label: string }[] = [
  { kind: 'gitlab_mr', label: 'Merge requests' },
  { kind: 'gitlab_branch', label: 'Branches' },
  { kind: 'gitlab_pipeline', label: 'Pipelines' },
  { kind: 'gitlab_commit', label: 'Commits' },
]

function DevIcon({ link }: { link: ExternalLink }) {
  const cls = 'size-4 shrink-0'
  switch (link.kind) {
    case 'gitlab_mr':
      return link.state === 'merged' ? <GitMerge className={clsx(cls, 'text-violet-600')} aria-label="merged" /> : <GitPullRequest className={clsx(cls, link.state === 'closed' ? 'text-slate-400' : 'text-green-600')} aria-label={link.state} />
    case 'gitlab_branch':
      return <GitBranch className={clsx(cls, link.state === 'deleted' ? 'text-slate-400' : 'text-slate-600')} aria-label={link.state} />
    case 'gitlab_pipeline':
      return link.state === 'success' ? (
        <CircleCheck className={clsx(cls, 'text-green-600')} aria-label="passed" />
      ) : link.state === 'failed' ? (
        <CircleX className={clsx(cls, 'text-red-600')} aria-label="failed" />
      ) : (
        <CircleDashed className={clsx(cls, 'text-blue-600')} aria-label={link.state} />
      )
    default:
      return <GitCommitHorizontal className={clsx(cls, 'text-slate-500')} aria-label="commit" />
  }
}

function Development({ links }: { links: ExternalLink[] }) {
  return (
    <Section title="Development">
      <div className="space-y-3 rounded-lg border border-slate-200 bg-white p-3">
        {devGroups.map((g) => {
          const list = links.filter((l) => l.kind === g.kind)
          if (list.length === 0) return null
          return (
            <div key={g.kind}>
              <h3 className="text-xs font-semibold text-slate-500 uppercase">{g.label}</h3>
              <ul className="mt-1 space-y-1">
                {list.slice(0, g.kind === 'gitlab_commit' ? 5 : 20).map((l) => (
                  <li key={l.id} className="flex items-center gap-2 text-sm">
                    <DevIcon link={l} />
                    <a href={l.url} target="_blank" rel="noreferrer noopener" className="min-w-0 flex-1 truncate hover:text-brand-700 hover:underline">
                      {l.title || l.externalId}
                    </a>
                    <span className="text-xs text-slate-500">{l.kind === 'gitlab_commit' ? l.externalId.slice(0, 8) : l.state}</span>
                  </li>
                ))}
              </ul>
            </div>
          )
        })}
      </div>
    </Section>
  )
}

function Activity({ itemKey, canEdit }: { itemKey: string; canEdit: boolean }) {
  const [tab, setTab] = useState<'comments' | 'history'>('comments')
  return (
    <section className="mt-8">
      <div role="tablist" className="mb-3 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {(['comments', 'history'] as const).map((t) => (
          <button
            key={t}
            role="tab"
            aria-selected={tab === t}
            className={clsx('-mb-px border-b-2 pb-2 capitalize', tab === t ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => setTab(t)}
          >
            {t}
          </button>
        ))}
      </div>
      {tab === 'comments' ? <Comments itemKey={itemKey} canEdit={canEdit} /> : <HistoryList itemKey={itemKey} />}
    </section>
  )
}

function Comments({ itemKey, canEdit }: { itemKey: string; canEdit: boolean }) {
  const me = useMe()
  const qc = useQueryClient()
  const key = ['items', itemKey, 'comments']
  const comments = useQuery({ queryKey: key, queryFn: () => api<{ comments: Comment[] }>(`/items/${itemKey}/comments`) })
  const [draft, setDraft] = useState<Doc>(emptyDoc)
  const [editorKey, setEditorKey] = useState(0)
  const [editing, setEditing] = useState<string | null>(null)
  const invalidate = () => {
    qc.invalidateQueries({ queryKey: key })
    qc.invalidateQueries({ queryKey: ['items', itemKey, 'history'] })
  }
  const add = useMutation({
    mutationFn: () => api(`/items/${itemKey}/comments`, { method: 'POST', body: JSON.stringify({ body: draft }) }),
    onSuccess: () => {
      invalidate()
      setDraft(emptyDoc)
      setEditorKey((k) => k + 1)
    },
  })
  const update = useMutation({
    mutationFn: (v: { id: string; body: Doc }) => api(`/items/${itemKey}/comments/${v.id}`, { method: 'PUT', body: JSON.stringify({ body: v.body }) }),
    onSuccess: () => {
      invalidate()
      setEditing(null)
    },
  })
  const remove = useMutation({
    mutationFn: (id: string) => api(`/items/${itemKey}/comments/${id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
  return (
    <div className="space-y-4">
      {comments.data?.comments.map((c) => (
        <div key={c.id} className="flex gap-3">
          <Avatar user={c.author} size="md" />
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-x-2 text-sm">
              <span className="font-medium">{c.author?.displayName ?? 'Automation'}</span>
              <span className="text-xs text-slate-500">{new Date(c.createdAt).toLocaleString()}</span>
              {c.updatedAt !== c.createdAt && <span className="text-xs text-slate-400">(edited)</span>}
              {canEdit && c.author?.id === me.user.id && editing !== c.id && (
                <span className="ml-auto flex gap-1">
                  <button type="button" aria-label="Edit comment" className="text-slate-400 hover:text-slate-700" onClick={() => setEditing(c.id)}>
                    <Pencil className="size-3.5" />
                  </button>
                  <button type="button" aria-label="Delete comment" className="text-slate-400 hover:text-red-600" onClick={() => remove.mutate(c.id)}>
                    <Trash2 className="size-3.5" />
                  </button>
                </span>
              )}
            </div>
            {editing === c.id ? (
              <EditComment initial={c.body} onCancel={() => setEditing(null)} onSave={(body) => update.mutate({ id: c.id, body })} />
            ) : (
              <div className="rounded-lg bg-white p-3 text-sm shadow-sm ring-1 ring-slate-200">
                <DocView doc={c.body} />
              </div>
            )}
          </div>
        </div>
      ))}
      {comments.data?.comments.length === 0 && <p className="text-sm text-slate-400">No comments yet.</p>}
      {canEdit && (
        <div>
          <DocEditor key={editorKey} doc={emptyDoc} onChange={setDraft} compact />
          <ErrorText error={add.error ?? update.error ?? remove.error} />
          <Button className="mt-2" onClick={() => add.mutate()} disabled={add.isPending}>
            Comment
          </Button>
        </div>
      )}
    </div>
  )
}

function EditComment({ initial, onSave, onCancel }: { initial: Doc; onSave: (d: Doc) => void; onCancel: () => void }) {
  const [draft, setDraft] = useState(initial)
  return (
    <div>
      <DocEditor doc={initial} onChange={setDraft} compact />
      <div className="mt-2 flex gap-2">
        <Button onClick={() => onSave(draft)}>Save</Button>
        <Button variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </div>
  )
}

const fieldLabel: Record<string, string> = {
  created: 'created the item',
  title: 'changed the title',
  description: 'updated the description',
  assignee: 'changed the assignee',
  priority: 'changed the priority',
  labels: 'changed the labels',
  startDate: 'changed the start date',
  dueDate: 'changed the due date',
  estimate: 'changed the estimate',
  parent: 'changed the parent',
  status: 'changed the status',
  link: 'added a link',
  promoted: 'promoted the idea to',
  'risk.category': 'changed the risk category',
  'risk.owner': 'changed the risk owner',
  'risk.threat': 'changed the threat',
  'risk.vulnerability': 'changed the vulnerability',
  'risk.assets': 'changed the affected assets',
  'risk.likelihood': 'changed the likelihood',
  'risk.impact': 'changed the impact',
  'risk.treatment': 'changed the treatment',
  'risk.treatmentPlan': 'changed the treatment plan',
  'risk.residualLikelihood': 'changed the residual likelihood',
  'risk.residualImpact': 'changed the residual impact',
  'risk.reviewDate': 'changed the review date',
  'risk.acceptance': 'changed the acceptance status',
}

function HistoryList({ itemKey }: { itemKey: string }) {
  const history = useQuery({ queryKey: ['items', itemKey, 'history'], queryFn: () => api<{ history: HistoryEntry[] }>(`/items/${itemKey}/history`) })
  return (
    <ol className="space-y-3 text-sm">
      {history.data?.history.map((h) => (
        <li key={h.id} className="flex gap-3">
          <Avatar user={h.actor} />
          <div>
            <div>
              <span className="font-medium">{h.actor?.displayName ?? 'ProWiki'}</span>{' '}
              <span className="text-xs text-slate-500">{new Date(h.createdAt).toLocaleString()}</span>
            </div>
            <ul>
              {h.changes.map((c, i) => (
                <li key={i} className="text-slate-700">
                  {fieldLabel[c.field] ?? `changed ${c.field.replace(/^fields\./, '')}`}
                  {c.field !== 'description' && c.field !== 'created' && c.field !== 'link' && c.field !== 'promoted' && (
                    <>
                      : <span className="text-slate-500 line-through">{formatValue(c.from)}</span> → <span className="font-medium">{formatValue(c.to)}</span>
                    </>
                  )}
                  {(c.field === 'link' || c.field === 'promoted') && <span className="font-medium"> {formatValue(c.to)}</span>}
                </li>
              ))}
            </ul>
          </div>
        </li>
      ))}
    </ol>
  )
}

function YesNo({ label, value, canEdit, onSave }: { label: string; value: boolean | undefined; canEdit: boolean; onSave: (v: boolean | null) => void }) {
  if (!canEdit) return <span>{formatValue(value)}</span>
  return (
    <span className="inline-flex overflow-hidden rounded-md border border-slate-300 text-xs" role="group" aria-label={label}>
      {([true, false] as const).map((v) => (
        <button
          key={String(v)}
          type="button"
          aria-pressed={value === v}
          className={clsx(
            'px-2.5 py-1',
            !v && 'border-l border-slate-300',
            value === v ? (v ? 'bg-amber-100 font-semibold text-amber-900' : 'bg-slate-200 font-semibold text-slate-800') : 'bg-white text-slate-600 hover:bg-slate-50',
          )}
          onClick={() => onSave(value === v ? null : v)}
        >
          {v ? 'Yes' : 'No'}
        </button>
      ))}
    </span>
  )
}

/** Compliance screening: yes/no questions in the screening group (spec 5.1). */
function Screening({ view, canEdit, onSave }: { view: ItemView; canEdit: boolean; onSave: (fields: Record<string, unknown>) => void }) {
  const questions = view.type.fields.filter((f) => f.group === 'screening')
  const answered = questions.filter((f) => typeof view.item.fields[f.key] === 'boolean').length
  return (
    <Section title={`Screening (${answered}/${questions.length} answered)`}>
      <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
        {questions.map((f) => (
          <li key={f.key} className="flex items-center gap-3 px-3 py-2 text-sm">
            <div className="min-w-0 flex-1">
              {f.name}
              {f.createsType && (
                <span className="block text-xs text-slate-500">Yes creates a linked {f.createsType}: “{f.createsTitle.replace('{{title}}', view.item.title).replace('{{key}}', view.item.key)}”</span>
              )}
            </div>
            <YesNo label={f.name} value={view.item.fields[f.key] as boolean | undefined} canEdit={canEdit} onSave={(v) => onSave({ [f.key]: v })} />
          </li>
        ))}
      </ul>
    </Section>
  )
}

const modelLabel: Record<string, string> = { rice: 'RICE', ice: 'ICE', value_effort: 'Value ÷ effort', weighted: 'Weighted' }

/** Score and promotion of an idea. */
function Discovery({ view, spaceKey, onView }: { view: ItemView; spaceKey: string; onView: (v: ItemView) => void }) {
  const { item, type, canEdit } = view
  const qc = useQueryClient()
  const navigate = useNavigate()
  const open = canEdit && !item.promotedToKey
  // Ideas are promoted into a space where delivery work happens, usually a product space.
  const spaces = useQuery({ ...spacesQuery, enabled: open })
  // The server checks that the caller can create items in the chosen space.
  const writable = (spaces.data?.spaces ?? []).filter((s) => !s.archivedAt && (s.type !== 'ideas' || s.key === spaceKey))
  const [targetSpace, setTargetSpace] = useState('')
  const space =
    targetSpace ||
    (writable.find((s) => s.type === 'product') ?? writable.find((s) => s.key === spaceKey) ?? writable[0])?.key ||
    ''
  const types = useQuery({ ...itemTypesQuery(space), enabled: open && !!space })
  const targets = (types.data ?? []).filter((t) => t.id !== type.id && !t.scoring)
  const [target, setTarget] = useState('')
  const chosen = (targets.some((t) => t.key === target) ? target : '') || (targets.find((t) => t.key === 'epic') ?? targets[0])?.key || ''
  // When the workflow has a Promoted status, promotion follows its transitions (usually only from Approved).
  const hasPromoted = view.statuses.some((s) => s.name.toLowerCase() === 'promoted')
  const canPromote = !hasPromoted || view.transitions.some((t) => t.name.toLowerCase() === 'promoted')
  const promote = useMutation({
    mutationFn: () => api<Item>(`/items/${item.key}/promote`, { method: 'POST', body: JSON.stringify({ type: chosen, space }) }),
    onSuccess: (created) => {
      itemsChanged(qc)
      api<ItemView>(`/items/${item.key}`).then(onView)
      navigate({ to: '/spaces/$key/items/$itemKey', params: { key: created.spaceKey, itemKey: created.key } })
    },
  })
  return (
    <div className="rounded-lg border border-amber-200 bg-amber-50 p-4 text-sm">
      <div className="flex items-baseline justify-between">
        <span className="text-slate-600">{modelLabel[type.scoring!.model]} score</span>
        <span className="text-2xl font-semibold text-slate-900" aria-label="Score">
          {item.score === null ? '—' : item.score.toLocaleString()}
        </span>
      </div>
      {item.score === null && <p className="mt-1 text-xs text-slate-500">Fill in the scoring fields to get a score.</p>}
      {item.promotedToKey ? (
        <p className="mt-3">
          Promoted to{' '}
          <Link
            to="/spaces/$key/items/$itemKey"
            params={{ key: item.promotedToKey.split('-')[0], itemKey: item.promotedToKey }}
            className="font-medium text-brand-700 hover:underline"
          >
            {item.promotedToKey}
          </Link>
        </p>
      ) : canEdit && !canPromote ? (
        <p className="mt-2 text-xs text-slate-500">Approve the idea to promote it to delivery work.</p>
      ) : (
        canEdit &&
        (writable.length === 0 ? (
          spaces.data && <p className="mt-2 text-xs text-slate-500">There is no space to promote the idea into. Create a product space first.</p>
        ) : (
          <div className="mt-3 flex flex-col gap-2">
            <Select aria-label="Promote to space" value={space} onChange={(e) => setTargetSpace(e.target.value)} className="py-1">
              {writable.map((s) => (
                <option key={s.key} value={s.key}>
                  {s.name} ({s.key})
                </option>
              ))}
            </Select>
            <div className="flex gap-2">
              <Select aria-label="Promote to type" value={chosen} onChange={(e) => setTarget(e.target.value)} className="flex-1 py-1">
                {targets.map((t) => (
                  <option key={t.key} value={t.key}>
                    {t.name}
                  </option>
                ))}
              </Select>
              <Button onClick={() => promote.mutate()} disabled={promote.isPending || !chosen}>
                <ArrowUpRight className="size-4" aria-hidden /> Promote
              </Button>
            </div>
          </div>
        ))
      )}
      <ErrorText error={promote.error} />
    </div>
  )
}

function WatchButton({ view, onView }: { view: ItemView; onView: (v: ItemView) => void }) {
  const watch = useMutation({
    mutationFn: () => api<{ watching: boolean; watchers: number }>(`/items/${view.item.key}/watch`, { method: view.watching ? 'DELETE' : 'PUT' }),
    onSuccess: (w) => onView({ ...view, ...w }),
  })
  const Icon = view.watching ? EyeOff : Eye
  return (
    <button
      type="button"
      aria-pressed={view.watching}
      className="flex w-full items-center gap-2 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-sm text-slate-700 hover:bg-slate-50"
      onClick={() => watch.mutate()}
      disabled={watch.isPending}
    >
      <Icon className="size-4 text-slate-500" aria-hidden />
      {view.watching ? 'Stop watching' : 'Watch'}
      <span className="ml-auto text-xs text-slate-500">
        {view.watchers} {view.watchers === 1 ? 'watcher' : 'watchers'}
      </span>
    </button>
  )
}

const controlLinkLabel = { mitigates: 'Mitigated by', evidence: 'Evidence for', policy: 'Policy for' } as const

function LinkedControls({ view }: { view: ItemView }) {
  return (
    <Section title="Controls">
      <ul className="space-y-1 rounded-lg border border-slate-200 bg-white p-3 text-sm">
        {view.controls.map((c) => (
          <li key={`${c.id}-${c.kind}`} className="flex items-center gap-2">
            <span className="w-24 shrink-0 text-xs text-slate-500">{controlLinkLabel[c.kind || 'mitigates']}</span>
            <Link to="/spaces/$key/controls" params={{ key: c.spaceKey }} className="truncate hover:underline">
              <span className="font-medium">{c.ref}</span> {c.title}
            </Link>
            <span className="text-xs text-slate-500">{c.spaceKey}</span>
            <span className="ml-auto">
              <ControlStatusPill status={c.status} />
            </span>
          </li>
        ))}
      </ul>
    </Section>
  )
}
