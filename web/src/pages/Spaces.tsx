import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { Plus } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Space, type SpaceType } from '../lib/api'
import { spacesQuery, spaceTypeLabel, suggestKey } from '../lib/spaces'

export function Spaces() {
  const spaces = useQuery(spacesQuery)
  const [creating, setCreating] = useState(false)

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

  const create = useMutation({
    mutationFn: () => api<Space>('/spaces', { method: 'POST', body: JSON.stringify({ name, key, type }) }),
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
