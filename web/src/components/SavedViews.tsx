import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bookmark, Trash2, Users } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { api } from '../lib/api'
import { useMe } from '../lib/session'
import { type SavedView, type ViewInput, type ViewKind, viewsQuery } from '../lib/views'
import { Button, ErrorText, Input, Select } from './ui'

/** Picker for saved views plus a form to save the current one. */
export function SavedViews({
  spaceKey,
  kind,
  current,
  canShare,
  isAdmin,
  onApply,
}: {
  spaceKey: string
  kind: ViewKind
  current: { query: string; config: Record<string, unknown> }
  canShare: boolean
  isAdmin: boolean
  onApply: (v: SavedView) => void
}) {
  const me = useMe()
  const qc = useQueryClient()
  const views = useQuery(viewsQuery(spaceKey, kind))
  const [selected, setSelected] = useState('')
  const [saving, setSaving] = useState(false)
  const [name, setName] = useState('')
  const [shared, setShared] = useState(false)
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'views'] })
  const create = useMutation({
    mutationFn: (v: ViewInput) => api<SavedView>(`/spaces/${spaceKey}/views`, { method: 'POST', body: JSON.stringify(v) }),
    onSuccess: (v) => {
      invalidate()
      setSelected(v.id)
      setSaving(false)
      setName('')
      setShared(false)
    },
  })
  const update = useMutation({
    mutationFn: (v: SavedView) =>
      api<SavedView>(`/spaces/${spaceKey}/views/${v.id}`, { method: 'PUT', body: JSON.stringify({ ...v, query: current.query, config: current.config }) }),
    onSuccess: invalidate,
  })
  const remove = useMutation({
    mutationFn: (id: string) => api(`/spaces/${spaceKey}/views/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      setSelected('')
      invalidate()
    },
  })
  // The list page remounts when its query changes, so find the view again by its query.
  const matching = kind === 'list' && current.query ? views.data?.find((v) => v.query === current.query)?.id : undefined
  const active = selected || matching || ''
  const view = views.data?.find((v) => v.id === active)
  const canManage = view && (view.ownerId === me.user.id || (view.shared && isAdmin))

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate({ kind, name, query: current.query, config: current.config, shared })
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Bookmark className="size-4 text-slate-400" aria-hidden />
      <Select
        aria-label="Saved views"
        value={active}
        onChange={(e) => {
          setSelected(e.target.value)
          const v = views.data?.find((x) => x.id === e.target.value)
          if (v) onApply(v)
        }}
        className="w-56"
      >
        <option value="">Saved views…</option>
        {views.data?.map((v) => (
          <option key={v.id} value={v.id}>
            {v.name}
            {v.shared ? ` (shared${v.ownerId === me.user.id ? '' : ` by ${v.ownerName}`})` : ''}
          </option>
        ))}
      </Select>
      {canManage && (
        <>
          <Button type="button" variant="secondary" onClick={() => update.mutate(view)} disabled={update.isPending} title="Save the current filters into this view">
            Update
          </Button>
          <Button
            type="button"
            variant="danger"
            aria-label={`Delete view ${view.name}`}
            onClick={() => window.confirm(`Delete the view "${view.name}"?`) && remove.mutate(view.id)}
          >
            <Trash2 className="size-4" aria-hidden />
          </Button>
        </>
      )}
      {saving ? (
        <form onSubmit={submit} className="flex items-center gap-2">
          <Input autoFocus required aria-label="View name" placeholder="View name" value={name} onChange={(e) => setName(e.target.value)} className="w-44" />
          {canShare && (
            <label className="flex items-center gap-1 text-sm" title="Everyone in the space sees shared views">
              <input type="checkbox" checked={shared} onChange={(e) => setShared(e.target.checked)} />
              <Users className="size-3.5" aria-hidden /> Share
            </label>
          )}
          <Button type="submit" disabled={create.isPending}>
            Save
          </Button>
          <Button type="button" variant="secondary" onClick={() => setSaving(false)}>
            Cancel
          </Button>
        </form>
      ) : (
        <Button type="button" variant="secondary" onClick={() => setSaving(true)}>
          Save view
        </Button>
      )}
      <ErrorText error={create.error ?? update.error ?? remove.error} />
    </div>
  )
}
