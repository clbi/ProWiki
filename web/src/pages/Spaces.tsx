import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { Archive, Plus } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { ArchivedSpaces } from '../components/SpaceArchive'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Space, type SpaceTemplate, type SpaceType } from '../lib/api'
import { spacesQuery, spaceTypeLabel, suggestKey } from '../lib/spaces'

export function Spaces() {
  const spaces = useQuery(spacesQuery)
  const [creating, setCreating] = useState(false)
  const [showArchived, setShowArchived] = useState(false)

  return (
    <div className="mx-auto max-w-4xl">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-semibold tracking-tight">Spaces</h1>
        {spaces.data?.canCreate && !creating && (
          <Button onClick={() => setCreating(true)}>
            <Plus className="size-4" aria-hidden /> New space
          </Button>
        )}
      </div>
      {creating && <CreateSpace onCancel={() => setCreating(false)} />}
      <div className="mt-6 grid gap-3 sm:grid-cols-2">
        {spaces.data?.spaces.map((s) => (
          <Link
            key={s.id}
            to="/spaces/$key"
            params={{ key: s.key }}
            className="rounded-lg border border-slate-200 bg-white p-4 hover:border-brand-500 hover:shadow-sm"
          >
            <div className="flex items-center gap-2">
              <span className="rounded bg-brand-50 px-1.5 py-0.5 font-mono text-xs font-semibold text-brand-700">
                {s.key}
              </span>
              <span className="font-medium">{s.name}</span>
            </div>
            <div className="mt-1 text-xs text-slate-500">{spaceTypeLabel[s.type]}</div>
            {s.description && <p className="mt-2 line-clamp-2 text-sm text-slate-600">{s.description}</p>}
          </Link>
        ))}
      </div>
      {spaces.data?.spaces.length === 0 && (
        <p className="mt-6 text-slate-600">You are not a member of any space yet.</p>
      )}
      <section className="mt-10">
        <button
          type="button"
          aria-expanded={showArchived}
          onClick={() => setShowArchived(!showArchived)}
          className="flex items-center gap-2 text-sm font-medium text-slate-600 hover:text-slate-900"
        >
          <Archive className="size-4" aria-hidden /> {showArchived ? 'Hide archived spaces' : 'Show archived spaces'}
        </button>
        {showArchived && <ArchivedSpaces />}
      </section>
    </div>
  )
}

function CreateSpace({ onCancel }: { onCancel: () => void }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const [keyEdited, setKeyEdited] = useState(false)
  const [type, setType] = useState<SpaceType>('product')
  const [template, setTemplate] = useState('')
  const templates = useQuery({
    queryKey: ['space-templates'],
    queryFn: () => api<{ templates: SpaceTemplate[] }>('/space-templates').then((r) => r.templates),
    enabled: type === 'management-system',
  })

  const create = useMutation({
    mutationFn: () => api<Space>('/spaces', { method: 'POST', body: JSON.stringify({ name, key, type, template: type === 'management-system' ? template : '' }) }),
    onSuccess: (s) => {
      qc.invalidateQueries({ queryKey: ['spaces'] })
      navigate({ to: '/spaces/$key', params: { key: s.key } })
    },
  })

  function onName(v: string) {
    setName(v)
    if (!keyEdited) setKey(suggestKey(v))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }

  return (
    <form onSubmit={submit} className="mt-6 space-y-4 rounded-lg border border-slate-200 bg-white p-5">
      <div className="grid gap-4 sm:grid-cols-[1fr_8rem_12rem]">
        <label className="text-sm">
          <span className="font-medium">Name</span>
          <Input required autoFocus value={name} onChange={(e) => onName(e.target.value)} className="mt-1 w-full" />
        </label>
        <label className="text-sm">
          <span className="font-medium">Key</span>
          <Input
            required
            value={key}
            maxLength={10}
            onChange={(e) => {
              setKeyEdited(true)
              setKey(e.target.value.toUpperCase())
            }}
            className="mt-1 w-full font-mono uppercase"
          />
        </label>
        <label className="text-sm">
          <span className="font-medium">Type</span>
          <Select value={type} onChange={(e) => setType(e.target.value as SpaceType)} className="mt-1 w-full">
            {Object.entries(spaceTypeLabel).map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
          </Select>
        </label>
      </div>
      <p className="text-xs text-slate-500">The key prefixes item numbers, for example {key || 'PAY'}-123.</p>
      {type === 'support' && (
        <p className="text-sm text-slate-600">
          Tickets from email with replies sent from ProWiki, an FAQ, reply guidelines, and AI that drafts answers. Connect a mailbox in the space settings
          (Mailboxes) once the space is created.
        </p>
      )}
      {type === 'contracts' && (
        <p className="text-sm text-slate-600">
          A contract register with parties, value, term and notice period, an approval workflow, reminders before the notice deadline and automatic
          renewal. Link contracts to suppliers with "is contract for".
        </p>
      )}
      {type === 'vendors' && (
        <p className="text-sm text-slate-600">
          A vendor register with criticality, owners, services and data processed, due diligence with questionnaires, periodic reviews in the annual wheel,
          vendor risks in the risk register, offboarding, and register views for DORA, NIS2 and processors.
        </p>
      )}
      {type === 'management-system' && (
        <fieldset className="min-w-0">
          <legend className="text-sm font-medium">Start from</legend>
          <div className="mt-2 grid gap-3 sm:grid-cols-3">
            {[{ key: '', name: 'Blank management system', standard: '', description: 'Default item types for tasks, nonconformities, audit findings, risks and control tests. Add the rest yourself.', includes: [] }, ...(templates.data ?? [])].map((t) => (
              <label
                key={t.key}
                className={clsx('flex cursor-pointer flex-col gap-1 rounded-lg border p-3 text-sm', template === t.key ? 'border-brand-500 bg-brand-50 ring-1 ring-brand-500' : 'border-slate-200 hover:bg-slate-50')}
              >
                <span className="flex items-center gap-2 font-medium">
                  <input type="radio" name="template" value={t.key} checked={template === t.key} onChange={() => setTemplate(t.key)} />
                  {t.name}
                </span>
                <span className="text-xs text-slate-600">{t.description}</span>
                {t.includes.length > 0 && (
                  <ul className="mt-1 list-disc space-y-0.5 pl-4 text-xs text-slate-500">
                    {t.includes.map((i) => (
                      <li key={i}>{i}</li>
                    ))}
                  </ul>
                )}
              </label>
            ))}
          </div>
        </fieldset>
      )}
      <ErrorText error={create.error} />
      <div className="flex gap-2">
        <Button type="submit" disabled={create.isPending}>
          Create space
        </Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}
