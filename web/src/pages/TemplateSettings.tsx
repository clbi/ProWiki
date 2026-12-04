import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Copy, Pencil, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { DocEditor } from '../components/Editor'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Classification, type Doc, type PageStatus, type PageTemplate } from '../lib/api'
import { classificationLabels, groupTemplates, statusLabels, templatesQuery } from '../lib/pages'

const emptyDoc: Doc = { type: 'doc', content: [{ type: 'paragraph' }] }

type Editing = { id: string | null; base: PageTemplate | null; global: boolean }

/** Space settings tab: page templates of the space (and global ones for admins). */
export function TemplateSettings({ spaceKey }: { spaceKey: string }) {
  const qc = useQueryClient()
  const templates = useQuery(templatesQuery(spaceKey))
  const [editing, setEditing] = useState<Editing | null>(null)
  const remove = useMutation({
    mutationFn: (id: string) => api(`/templates/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: templatesQuery(spaceKey).queryKey }),
  })
  if (!templates.data) return null
  const { canManageGlobal } = templates.data
  const canChange = (t: PageTemplate) => t.scope === 'space' || (t.scope === 'global' && canManageGlobal)

  if (editing) {
    return <TemplateForm key={editing.id ?? 'new'} spaceKey={spaceKey} editing={editing} onDone={() => setEditing(null)} />
  }
  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <p className="text-sm text-slate-600">
          New pages can start from these templates. <code className="rounded bg-slate-100 px-1">{'{{date}}'}</code>,{' '}
          <code className="rounded bg-slate-100 px-1">{'{{user}}'}</code> and <code className="rounded bg-slate-100 px-1">{'{{space}}'}</code> are filled in.
        </p>
        <Button onClick={() => setEditing({ id: null, base: null, global: false })}>
          <Plus className="size-4" aria-hidden /> New template
        </Button>
      </div>
      {groupTemplates(templates.data.templates).map((g) => (
        <section key={g.label}>
          <h2 className="mb-2 text-xs font-semibold tracking-wide text-slate-500 uppercase">{g.label}</h2>
          <ul className="divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
            {g.templates.map((t) => (
              <li key={t.id} className="flex items-center gap-3 px-4 py-3 text-sm">
                <div className="min-w-0 flex-1">
                  <div className="font-medium">{t.name}</div>
                  <div className="truncate text-slate-500">{t.description || 'No description'}</div>
                </div>
                {canChange(t) ? (
                  <>
                    <button type="button" aria-label={`Edit ${t.name}`} className="text-slate-400 hover:text-slate-700" onClick={() => setEditing({ id: t.id, base: t, global: t.scope === 'global' })}>
                      <Pencil className="size-4" />
                    </button>
                    <button
                      type="button"
                      aria-label={`Delete ${t.name}`}
                      className="text-slate-400 hover:text-red-600"
                      onClick={() => window.confirm(`Delete the template ${t.name}? Pages made from it stay.`) && remove.mutate(t.id)}
                    >
                      <Trash2 className="size-4" />
                    </button>
                  </>
                ) : (
                  <button
                    type="button"
                    className="flex items-center gap-1 text-brand-600 hover:underline"
                    onClick={() => setEditing({ id: null, base: { ...t, name: `${t.name} (copy)` }, global: false })}
                  >
                    <Copy className="size-3.5" aria-hidden /> Copy to this space
                  </button>
                )}
              </li>
            ))}
          </ul>
        </section>
      ))}
      <ErrorText error={remove.error} />
    </div>
  )
}

function TemplateForm({ spaceKey, editing, onDone }: { spaceKey: string; editing: Editing; onDone: () => void }) {
  const qc = useQueryClient()
  const templates = useQuery(templatesQuery(spaceKey))
  const b = editing.base
  const [name, setName] = useState(b?.name ?? '')
  const [description, setDescription] = useState(b?.description ?? '')
  const [title, setTitle] = useState(b?.title ?? '')
  const [status, setStatus] = useState<PageStatus>(b?.properties.status ?? '')
  const [classification, setClassification] = useState<Classification>(b?.properties.classification ?? '')
  const [interval, setInterval] = useState(b?.properties.reviewIntervalMonths ? String(b.properties.reviewIntervalMonths) : '')
  const [global, setGlobal] = useState(editing.global)
  const [body, setBody] = useState<Doc>(b?.body ?? emptyDoc)
  const save = useMutation({
    mutationFn: () => {
      const input = {
        name,
        description,
        title,
        body,
        properties: { status, classification, reviewIntervalMonths: interval ? Number(interval) : null, custom: b?.properties.custom ?? {} },
      }
      return editing.id
        ? api(`/templates/${editing.id}`, { method: 'PUT', body: JSON.stringify(input) })
        : api(`/spaces/${spaceKey}/templates`, { method: 'POST', body: JSON.stringify({ ...input, global }) })
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: templatesQuery(spaceKey).queryKey })
      onDone()
    },
  })
  return (
    <div className="space-y-4">
      <h2 className="text-lg font-semibold">{editing.id ? 'Edit template' : 'New template'}</h2>
      <div className="grid grid-cols-2 gap-4">
        <label className="text-sm">
          <span className="mb-1 block font-medium">Name</span>
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={100} className="w-full" />
        </label>
        <label className="text-sm">
          <span className="mb-1 block font-medium">Title of new pages</span>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="e.g. Meeting {{date}}" maxLength={300} className="w-full" />
        </label>
        <label className="col-span-2 text-sm">
          <span className="mb-1 block font-medium">Description</span>
          <Input value={description} onChange={(e) => setDescription(e.target.value)} maxLength={500} className="w-full" />
        </label>
        <label className="text-sm">
          <span className="mb-1 block font-medium">Status</span>
          <Select value={status} onChange={(e) => setStatus(e.target.value as PageStatus)} className="w-full">
            <option value="">None</option>
            {Object.entries(statusLabels).map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
          </Select>
        </label>
        <div className="grid grid-cols-2 gap-2">
          <label className="text-sm">
            <span className="mb-1 block font-medium">Classification</span>
            <Select value={classification} onChange={(e) => setClassification(e.target.value as Classification)} className="w-full">
              <option value="">None</option>
              {Object.entries(classificationLabels).map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </Select>
          </label>
          <label className="text-sm">
            <span className="mb-1 block font-medium">Review every (months)</span>
            <Input type="number" min={1} max={120} value={interval} onChange={(e) => setInterval(e.target.value)} className="w-full" />
          </label>
        </div>
      </div>
      {!editing.id && templates.data?.canManageGlobal && (
        <label className="flex items-center gap-1.5 text-sm text-slate-600">
          <input type="checkbox" checked={global} onChange={(e) => setGlobal(e.target.checked)} /> Available in all spaces
        </label>
      )}
      <DocEditor doc={b?.body ?? emptyDoc} onChange={setBody} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()} disabled={!name.trim() || save.isPending}>
          Save template
        </Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
      </div>
      <ErrorText error={save.error} />
    </div>
  )
}
