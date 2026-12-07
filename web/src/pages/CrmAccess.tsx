import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Handshake, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { CrmAccess as Access, CrmRole, User } from '../lib/api.gen'
import { useMe } from '../lib/session'

const roles: { role: CrmRole; text: string }[] = [
  { role: 'viewer', text: 'Viewer: reads organizations, contacts, deals and activities' },
  { role: 'editor', text: 'Editor: also adds and changes records and activities' },
  { role: 'manager', text: 'Manager: also deletes records and changes the pipeline stages' },
]

/** Superadmins decide who may use the CRM. Nobody has access by default. */
export function CrmAccess() {
  const me = useMe()
  const qc = useQueryClient()
  const access = useQuery({ queryKey: ['crm', 'access'], queryFn: () => api<{ access: Access[] }>('/crm/access').then((r) => r.access), enabled: me.user.globalRole === 'superadmin' })
  const [q, setQ] = useState('')
  const [role, setRole] = useState<CrmRole>('editor')
  const users = useQuery({
    queryKey: ['users', 'search', q],
    queryFn: () => api<{ users: User[] }>(`/users?q=${encodeURIComponent(q)}`).then((r) => r.users),
    enabled: q.trim().length > 0,
  })
  const grant = useMutation({
    mutationFn: ({ user, role }: { user: string; role: CrmRole }) => api<void>(`/crm/access/${user}`, { method: 'PUT', body: JSON.stringify({ role }) }),
    onSuccess: () => {
      setQ('')
      qc.invalidateQueries({ queryKey: ['crm'] })
      qc.invalidateQueries({ queryKey: ['me'] })
    },
  })
  const revoke = useMutation({
    mutationFn: (user: string) => api<void>(`/crm/access/${user}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['crm'] })
      qc.invalidateQueries({ queryKey: ['me'] })
    },
  })
  if (me.user.globalRole !== 'superadmin') return <p className="text-slate-600">Only superadmins manage CRM access.</p>
  const has = new Set(access.data?.map((a) => a.user.id))
  return (
    <div className="max-w-3xl">
      <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
        <Handshake className="size-6 text-teal-700" aria-hidden /> CRM access
      </h1>
      <p className="mt-1 text-sm text-slate-600">
        The sales CRM is separate from spaces and off for everyone until you grant a role here, including admins and yourself.
      </p>
      <ul className="mt-3 space-y-0.5 text-xs text-slate-500">
        {roles.map((r) => (
          <li key={r.role}>{r.text}</li>
        ))}
      </ul>
      <div className="mt-5 rounded-xl border border-slate-200 bg-white p-4">
        <h2 className="text-sm font-semibold">Grant access</h2>
        <div className="mt-2 flex flex-wrap gap-2">
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a user by name or email" className="min-w-64 flex-1" aria-label="Find a user" />
          <Select value={role} onChange={(e) => setRole(e.target.value as CrmRole)} aria-label="Role to grant">
            {roles.map((r) => (
              <option key={r.role} value={r.role}>
                {r.role}
              </option>
            ))}
          </Select>
        </div>
        {q.trim() && (
          <ul className="mt-2 divide-y divide-slate-100 text-sm">
            {users.data?.map((u) => (
              <li key={u.id} className="flex items-center gap-2 py-1.5">
                <span className="flex-1">
                  {u.displayName} <span className="text-slate-500">{u.email}</span>
                </span>
                <Button variant="secondary" disabled={grant.isPending} onClick={() => grant.mutate({ user: u.id, role })}>
                  {has.has(u.id) ? `Make ${role}` : `Grant ${role}`}
                </Button>
              </li>
            ))}
            {users.data?.length === 0 && <li className="py-1.5 text-slate-500">No users found.</li>}
          </ul>
        )}
        <ErrorText error={grant.error} />
      </div>
      <h2 className="mt-6 text-sm font-semibold">People with access ({access.data?.length ?? 0})</h2>
      <ul className="mt-2 divide-y divide-slate-100 rounded-xl border border-slate-200 bg-white text-sm">
        {access.data?.map((a) => (
          <li key={a.user.id} className="flex items-center gap-3 px-4 py-2">
            <span className="flex-1">
              {a.user.displayName} <span className="text-slate-500">{a.user.email}</span>
            </span>
            <Select value={a.role} onChange={(e) => grant.mutate({ user: a.user.id, role: e.target.value as CrmRole })} aria-label={`CRM role of ${a.user.displayName}`}>
              {roles.map((r) => (
                <option key={r.role} value={r.role}>
                  {r.role}
                </option>
              ))}
            </Select>
            <button onClick={() => revoke.mutate(a.user.id)} className="rounded p-1 text-slate-400 hover:bg-red-50 hover:text-red-600" title="Remove access">
              <Trash2 className="size-4" aria-hidden />
              <span className="sr-only">Remove access for {a.user.displayName}</span>
            </button>
          </li>
        ))}
        {access.data?.length === 0 && <li className="px-4 py-3 text-slate-500">Nobody has CRM access yet.</li>}
      </ul>
      <ErrorText error={revoke.error ?? access.error} />
    </div>
  )
}
