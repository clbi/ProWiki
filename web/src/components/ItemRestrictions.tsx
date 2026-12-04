import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Lock, LockOpen, X } from 'lucide-react'
import { useState } from 'react'
import { api, type ItemRestrictions, type ItemView, type RestrictionPrincipal } from '../lib/api'
import { itemQuery } from '../lib/items'
import { AddPrincipal } from './RestrictionsPanel'
import { ErrorText } from './ui'

/** Shows whether an item is restricted and lets editors limit who can see it. */
export function ItemRestrictionsButton({ view, canEdit }: { view: ItemView; canEdit: boolean }) {
  const [open, setOpen] = useState(false)
  if (!view.restricted && !canEdit) return null
  const Icon = view.restricted ? Lock : LockOpen
  return (
    <div>
      <button
        type="button"
        onClick={() => setOpen(!open)}
        aria-expanded={open}
        className="flex w-full items-center gap-2 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-sm text-slate-700 hover:bg-slate-50"
      >
        <Icon className={view.restricted ? 'size-4 text-amber-600' : 'size-4'} aria-hidden />
        {view.restricted ? 'Restricted' : 'Visible to the space'}
      </button>
      {open && <Panel itemKey={view.item.key} canEdit={canEdit} onClose={() => setOpen(false)} />}
    </div>
  )
}

function Panel({ itemKey, canEdit, onClose }: { itemKey: string; canEdit: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const key = ['items', itemKey, 'restrictions']
  const current = useQuery({ queryKey: key, queryFn: () => api<ItemRestrictions>(`/items/${itemKey}/restrictions`) })
  const save = useMutation({
    mutationFn: (view: RestrictionPrincipal[]) =>
      api<ItemRestrictions>(`/items/${itemKey}/restrictions`, { method: 'PUT', body: JSON.stringify({ view }) }),
    onSuccess: (r) => {
      qc.setQueryData(key, r)
      qc.invalidateQueries({ queryKey: itemQuery(itemKey).queryKey })
    },
  })
  if (!current.data) return null
  const list = current.data.view
  return (
    <section aria-label="Item restrictions" className="mt-2 rounded-lg border border-slate-200 bg-white p-3 text-sm">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">Who can see this item</h2>
        <button type="button" onClick={onClose} aria-label="Close restrictions" className="rounded p-1 hover:bg-slate-100">
          <X className="size-4" aria-hidden />
        </button>
      </div>
      <p className="mt-1 text-slate-500">Empty means everyone in the space. Space admins always see the item.</p>
      <ul className="mt-2 space-y-1">
        {list.map((p) => (
          <li key={p.type + p.id} className="flex items-center justify-between rounded bg-slate-50 px-2 py-1">
            <span>
              {p.name} <span className="text-xs text-slate-500">({p.type})</span>
            </span>
            {canEdit && (
              <button
                type="button"
                aria-label={`Remove ${p.name}`}
                onClick={() => save.mutate(list.filter((x) => !(x.type === p.type && x.id === p.id)))}
                className="rounded p-0.5 text-slate-500 hover:bg-slate-200"
              >
                <X className="size-3.5" aria-hidden />
              </button>
            )}
          </li>
        ))}
        {list.length === 0 && <li className="text-slate-500">No restriction on this item</li>}
      </ul>
      {canEdit && <AddPrincipal kind="view" onAdd={(p) => save.mutate([...list, p])} />}
      {current.data.type.view.length > 0 && (
        <p className="mt-3 text-slate-600">
          All items of this type are limited to {current.data.type.view.map((p) => p.name).join(', ')}. Both lists must include a person.
        </p>
      )}
      <ErrorText error={save.error} />
    </section>
  )
}
