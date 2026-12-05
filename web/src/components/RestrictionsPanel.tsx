import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useState } from 'react'
import { api, type Group, type Restrictions, type RestrictionPrincipal, type User } from '../lib/api'
import { pageQuery } from '../lib/pages'
import { ErrorText, Input, Select } from './ui'

/** Edit who may view and edit a page. Restrictions are inherited by child pages. */
export function RestrictionsPanel({ pageId, onClose }: { pageId: string; onClose: () => void }) {
  const qc = useQueryClient()
  const key = ['pages', pageId, 'restrictions']
  const current = useQuery({ queryKey: key, queryFn: () => api<Restrictions>(`/pages/${pageId}/restrictions`) })
  const save = useMutation({
    mutationFn: (r: Restrictions) => api<Restrictions>(`/pages/${pageId}/restrictions`, { method: 'PUT', body: JSON.stringify(r) }),
    onSuccess: (r) => {
      qc.setQueryData(key, r)
      qc.invalidateQueries({ queryKey: pageQuery(pageId).queryKey })
      qc.invalidateQueries({ queryKey: ['spaces'] })
    },
  })
  if (!current.data) return null
  const r = current.data
  const update = (kind: 'view' | 'edit', list: RestrictionPrincipal[]) => save.mutate({ ...r, [kind]: list })

  return (
    <aside className="w-full shrink-0 rounded-lg lg:w-96 border border-slate-200 bg-white p-4 text-sm" aria-label="Page restrictions">
      <div className="flex items-center justify-between">
        <h2 className="font-semibold">Restrictions</h2>
        <button onClick={onClose} aria-label="Close restrictions" className="rounded p-1 hover:bg-slate-100">
          <X className="size-4" aria-hidden />
        </button>
      </div>
      <p className="mt-1 text-slate-500">
        Empty lists mean everyone in the space with the right role. Restrictions also apply to pages below this one.
      </p>
      {(['view', 'edit'] as const).map((kind) => (
        <section key={kind} className="mt-4">
          <h3 className="font-medium">{kind === 'view' ? 'Who can view' : 'Who can edit'}</h3>
          <ul className="mt-1 space-y-1">
            {r[kind].map((p) => (
              <li key={p.type + p.id} className="flex items-center justify-between rounded bg-slate-50 px-2 py-1">
                <span>
                  {p.name} <span className="text-xs text-slate-500">({p.type})</span>
                </span>
                <button
                  aria-label={`Remove ${p.name}`}
                  onClick={() => update(kind, r[kind].filter((x) => !(x.type === p.type && x.id === p.id)))}
                  className="rounded p-0.5 text-slate-500 hover:bg-slate-200"
                >
                  <X className="size-3.5" aria-hidden />
                </button>
              </li>
            ))}
            {r[kind].length === 0 && <li className="text-slate-500">No restriction</li>}
          </ul>
          <AddPrincipal kind={kind} onAdd={(p) => update(kind, [...r[kind], p])} />
        </section>
      ))}
      <ErrorText error={save.error} />
    </aside>
  )
}

export function AddPrincipal({ kind, onAdd }: { kind: string; onAdd: (p: RestrictionPrincipal) => void }) {
  const [type, setType] = useState<'user' | 'group'>('user')
  const [q, setQ] = useState('')
  const users = useQuery({
    queryKey: ['users', q],
    queryFn: () => api<{ users: User[] }>(`/users?q=${encodeURIComponent(q)}`),
    enabled: type === 'user' && q.length >= 2,
  })
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<{ groups: Group[] }>('/groups'), enabled: type === 'group' })

  return (
    <div className="mt-2 flex gap-2">
      <Select aria-label={`Add to ${kind}: type`} value={type} onChange={(e) => setType(e.target.value as 'user' | 'group')} className="w-24">
        <option value="user">User</option>
        <option value="group">Group</option>
      </Select>
      {type === 'user' ? (
        <div className="flex-1">
          <Input aria-label={`Add user to ${kind}`} placeholder="Search…" value={q} onChange={(e) => setQ(e.target.value)} className="w-full" />
          {users.data?.users.map((u) => (
            <button key={u.id} onClick={() => { onAdd({ type: 'user', id: u.id }); setQ('') }} className="block w-full rounded px-2 py-1 text-left hover:bg-slate-100">
              {u.displayName} <span className="text-xs text-slate-500">{u.email}</span>
            </button>
          ))}
        </div>
      ) : (
        <Select
          aria-label={`Add group to ${kind}`}
          value=""
          onChange={(e) => e.target.value && onAdd({ type: 'group', id: e.target.value })}
          className="flex-1"
        >
          <option value="">Choose a group…</option>
          {groups.data?.groups.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </Select>
      )}
    </div>
  )
}
