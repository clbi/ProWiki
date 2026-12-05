import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { X } from 'lucide-react'
import { UserPicker } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { type AdminUser, api, type Group, type PasswordLink, type User } from '../lib/api'
import type { GraphSync, SCIMToken } from '../lib/api.gen'
import { useMe } from '../lib/session'

type UsersView = { users: AdminUser[]; localAccounts: boolean; emailEnabled: boolean }

const providerName: Record<string, string> = { dev: 'Dev sign-in' }

/** Admin page: list users, change role and status, invite local accounts. */
export function Users() {
  const [q, setQ] = useState('')
  const users = useQuery({ queryKey: ['admin-users', q], queryFn: () => api<UsersView>(`/admin/users?q=${encodeURIComponent(q)}`) })
  const [link, setLink] = useState<{ email: string } & PasswordLink>()
  const superadmin = useMe().user.globalRole === 'superadmin'

  return (
    <div className="mx-auto max-w-5xl">
      <h1 className="text-2xl font-semibold tracking-tight">Users</h1>
      <p className="mt-2 text-slate-600">
        Superadmins also change system settings, such as sign-in, email and AI, and grant the superadmin role. Admins manage every space, users and
        groups. Members can create spaces. Guests only see spaces they are added to. Disabling a user signs
        them out at once.
      </p>
      {users.data?.localAccounts && <InviteForm emailEnabled={users.data.emailEnabled} onLink={setLink} />}
      {link && <LinkBox link={link} onClose={() => setLink(undefined)} />}
      <div className="mt-6 flex items-center gap-3">
        <Input type="search" placeholder="Filter by name or email" value={q} onChange={(e) => setQ(e.target.value)} className="w-72" aria-label="Filter users" />
      </div>
      <ErrorText error={users.error} />
      {users.data && (
        <div className="mt-3 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
          <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
            <tr>
              <th className="px-3 py-2">User</th>
              <th className="px-3 py-2">Sign-in</th>
              <th className="px-3 py-2">Last sign-in</th>
              <th className="px-3 py-2">Role</th>
              <th className="px-3 py-2">Status</th>
              {users.data.localAccounts && <th className="px-3 py-2" />}
            </tr>
          </thead>
          <tbody>
            {users.data.users.map((u) => (
              <UserRow key={u.id} user={u} localAccounts={users.data.localAccounts} emailEnabled={users.data.emailEnabled} onLink={setLink} />
            ))}
          </tbody>
        </table></div>
      )}
      <Groups />
      {superadmin && <Provisioning />}
      {superadmin && <GraphSyncPanel />}
    </div>
  )
}



/** SCIM provisioning: the endpoint URL and the tokens an identity provider uses to create users and groups. */
function Provisioning() {
  const qc = useQueryClient()
  const data = useQuery({ queryKey: ['scim'], queryFn: () => api<{ url: string; tokens: SCIMToken[] }>('/admin/scim') })
  const [name, setName] = useState('')
  const [secret, setSecret] = useState('')
  const create = useMutation({
    mutationFn: () => api<{ secret: string }>('/admin/scim/tokens', { method: 'POST', body: JSON.stringify({ name }) }),
    onSuccess: (r) => {
      setSecret(r.secret)
      setName('')
      qc.invalidateQueries({ queryKey: ['scim'] })
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api(`/admin/scim/tokens/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['scim'] }),
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }
  if (!data.data) return null
  const active = data.data.tokens.filter((t) => !t.revokedAt)
  return (
    <section className="mt-10">
      <h2 className="text-xl font-semibold tracking-tight">Provisioning (SCIM)</h2>
      <p className="mt-1 text-sm text-slate-600">
        Let Microsoft Entra ID, Okta or another identity provider create, update and disable users and keep group members up to date. Use the tenant URL{' '}
        <code className="rounded bg-slate-100 px-1 font-mono text-xs">{data.data.url}</code> and a token from here. A provisioned group with the same name
        as an existing group takes it over, so its space roles keep working.
      </p>
      <form onSubmit={submit} className="mt-3 flex items-end gap-3">
        <label className="text-sm">
          <span className="font-medium">Token name</span>
          <Input required value={name} onChange={(e) => setName(e.target.value)} placeholder="e.g. Entra ID" className="mt-1 block w-64" />
        </label>
        <Button type="submit" disabled={create.isPending}>
          Create token
        </Button>
      </form>
      <ErrorText error={create.error} />
      {secret && (
        <div role="status" className="mt-3 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm">
          <div className="font-medium">Copy the token into your identity provider now. It will not be shown again.</div>
          <code className="mt-2 block break-all rounded bg-white px-2 py-1 font-mono text-xs">{secret}</code>
        </div>
      )}
      {active.length > 0 && (
        <ul className="mt-3 divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white text-sm">
          {active.map((t) => (
            <li key={t.id} className="flex items-center justify-between px-3 py-2">
              <span>
                {t.name} <span className="font-mono text-xs text-slate-500">{t.prefix}…</span>
                <span className="ml-2 text-xs text-slate-500">{t.lastUsedAt ? `last used ${new Date(t.lastUsedAt).toLocaleString()}` : 'never used'}</span>
              </span>
              <button type="button" onClick={() => revoke.mutate(t.id)} className="text-red-600 hover:underline">
                Revoke
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/** Group sync from Microsoft Graph, shown only when an Entra provider has it turned on. */
function GraphSyncPanel() {
  const qc = useQueryClient()
  const data = useQuery({ queryKey: ['graph-sync'], queryFn: () => api<GraphSync>('/admin/graph-sync') })
  const run = useMutation({
    mutationFn: () => api<GraphSync>('/admin/graph-sync', { method: 'POST' }),
    onSuccess: (r) => {
      qc.setQueryData(['graph-sync'], r)
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
  })
  if (!data.data?.enabled) return null
  const st = data.data.status
  return (
    <section className="mt-10">
      <h2 className="text-xl font-semibold tracking-tight">Group sync (Microsoft Graph)</h2>
      <p className="mt-1 text-sm text-slate-600">
        Members of mapped Entra groups are read from Microsoft Graph every hour, so people who leave a group lose access without signing in again.
        Provider: {data.data.providers.join(', ')}.
      </p>
      <div className="mt-3 flex items-center gap-3 text-sm">
        <Button type="button" onClick={() => run.mutate()} disabled={run.isPending}>
          {run.isPending ? 'Syncing…' : 'Sync now'}
        </Button>
        {st ? (
          <span className={st.ok ? 'text-slate-600' : 'text-red-700'}>
            Last run {new Date(st.ranAt).toLocaleString()}: {st.groups} groups, {st.added} added, {st.removed} removed
            {st.error ? `. ${st.error}` : ''}
          </span>
        ) : (
          <span className="text-slate-500">Not run yet.</span>
        )}
      </div>
      <ErrorText error={run.error} />
    </section>
  )
}

type GroupMember = { userId: string; displayName: string; email: string; source: string }

/** Groups and their members. Members from the identity provider are synced at sign-in. */
function Groups() {
  const qc = useQueryClient()
  const groups = useQuery({ queryKey: ['groups'], queryFn: () => api<{ groups: Group[] }>('/groups') })
  const [name, setName] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const create = useMutation({
    mutationFn: () => api<Group>('/groups', { method: 'POST', body: JSON.stringify({ name, description: '' }) }),
    onSuccess: (g) => {
      setName('')
      setOpen(g.id)
      qc.invalidateQueries({ queryKey: ['groups'] })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }
  return (
    <section className="mt-10" aria-label="Groups">
      <h2 className="text-xl font-semibold tracking-tight">Groups</h2>
      <p className="mt-1 text-sm text-slate-600">
        Give groups a role in spaces, or limit restricted pages, items and fields to them. Members added here stay until removed; members from your identity
        provider are updated at each sign-in.
      </p>
      <form onSubmit={submit} className="mt-3 flex gap-2">
        <Input required aria-label="New group name" placeholder="New group name" value={name} onChange={(e) => setName(e.target.value)} className="w-64" />
        <Button type="submit" variant="secondary" disabled={create.isPending}>
          Create group
        </Button>
      </form>
      <ErrorText error={create.error} />
      <ul className="mt-3 space-y-2">
        {groups.data?.groups.map((g) => (
          <li key={g.id} className="rounded-lg border border-slate-200 bg-white">
            <button type="button" className="w-full px-4 py-2 text-left text-sm font-medium" aria-expanded={open === g.id} onClick={() => setOpen(open === g.id ? null : g.id)}>
              {g.name}
            </button>
            {open === g.id && <GroupMembers group={g} />}
          </li>
        ))}
      </ul>
    </section>
  )
}

function GroupMembers({ group }: { group: Group }) {
  const qc = useQueryClient()
  const key = ['groups', group.id, 'members']
  const members = useQuery({ queryKey: key, queryFn: () => api<{ members: GroupMember[] }>(`/groups/${group.id}/members`) })
  const add = useMutation({
    mutationFn: (userId: string) => api(`/groups/${group.id}/members`, { method: 'POST', body: JSON.stringify({ userId }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  })
  const remove = useMutation({
    mutationFn: (userId: string) => api(`/groups/${group.id}/members/${userId}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  })
  return (
    <div className="border-t border-slate-100 px-4 py-3 text-sm">
      <ul className="space-y-1">
        {members.data?.members.map((m) => (
          <li key={m.userId} className="flex items-center gap-2">
            <span>{m.displayName}</span>
            <span className="text-xs text-slate-500">{m.email}</span>
            {m.source.includes('idp') && <span className="rounded bg-slate-100 px-1.5 text-xs text-slate-600">from identity provider</span>}
            {m.source.includes('scim') && <span className="rounded bg-slate-100 px-1.5 text-xs text-slate-600">provisioned</span>}
            {m.source.includes('local') && (
              <button
                type="button"
                aria-label={`Remove ${m.displayName} from ${group.name}`}
                className="rounded p-0.5 text-slate-500 hover:bg-slate-100"
                onClick={() => remove.mutate(m.userId)}
              >
                <X className="size-3.5" aria-hidden />
              </button>
            )}
          </li>
        ))}
        {members.data?.members.length === 0 && <li className="text-slate-500">No members yet.</li>}
      </ul>
      <div className="mt-2 w-72">
        <UserPicker label={`member of ${group.name}`} value={null} emptyText="Add a member" onChange={(u) => u && add.mutate(u.id)} />
      </div>
      <ErrorText error={add.error ?? remove.error} />
    </div>
  )
}

function signInMethods(u: AdminUser): string {
  const parts = u.providers.map((p) => providerName[p] ?? p)
  if (u.hasPassword) parts.unshift('Password')
  return parts.length ? parts.join(', ') : 'Invited, not signed in yet'
}

function UserRow({
  user,
  localAccounts,
  emailEnabled,
  onLink,
}: {
  user: AdminUser
  localAccounts: boolean
  emailEnabled: boolean
  onLink: (l: { email: string } & PasswordLink) => void
}) {
  const me = useMe()
  const qc = useQueryClient()
  const self = me.user.id === user.id
  const superadmin = me.user.globalRole === 'superadmin'
  const locked = self || (user.globalRole === 'superadmin' && !superadmin)
  const update = useMutation({
    mutationFn: (patch: Partial<Pick<User, 'globalRole' | 'status'>>) =>
      api<{ user: User }>(`/admin/users/${user.id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['admin-users'] }),
  })
  const reset = useMutation({
    mutationFn: () => api<PasswordLink>(`/admin/users/${user.id}/password-link`, { method: 'POST', body: JSON.stringify({ sendEmail: emailEnabled }) }),
    onSuccess: (l) => onLink({ ...l, email: user.email }),
  })
  const canHavePassword = user.hasPassword || user.providers.length === 0
  return (
    <tr className={user.status === 'disabled' ? 'border-t border-slate-100 text-slate-400' : 'border-t border-slate-100'}>
      <td className="px-3 py-2">
        <div className="font-medium">{user.displayName}</div>
        <div className="text-xs text-slate-500">{user.email}</div>
        {(update.error || reset.error) && <ErrorText error={update.error ?? reset.error} />}
      </td>
      <td className="px-3 py-2 text-slate-600">{signInMethods(user)}</td>
      <td className="px-3 py-2 text-slate-600">{user.lastLoginAt ? new Date(user.lastLoginAt).toLocaleDateString() : 'Never'}</td>
      <td className="px-3 py-2">
        <Select
          aria-label={`Role for ${user.email}`}
          value={user.globalRole}
          disabled={locked || update.isPending}
          onChange={(e) => update.mutate({ globalRole: e.target.value as User['globalRole'] })}
        >
          {(superadmin || user.globalRole === 'superadmin') && <option value="superadmin">Superadmin</option>}
          <option value="admin">Admin</option>
          <option value="member">Member</option>
          <option value="guest">Guest</option>
        </Select>
      </td>
      <td className="px-3 py-2">
        <Button
          type="button"
          variant="secondary"
          disabled={locked || update.isPending}
          onClick={() => update.mutate({ status: user.status === 'active' ? 'disabled' : 'active' })}
        >
          {user.status === 'active' ? 'Disable' : 'Enable'}
        </Button>
      </td>
      {localAccounts && (
        <td className="px-3 py-2 text-right">
          {canHavePassword && user.status === 'active' && !(user.globalRole === 'superadmin' && !superadmin) && (
            <Button type="button" variant="secondary" disabled={reset.isPending} onClick={() => reset.mutate()}>
              {user.hasPassword ? 'Reset password' : 'New invite link'}
            </Button>
          )}
        </td>
      )}
    </tr>
  )
}

function InviteForm({ emailEnabled, onLink }: { emailEnabled: boolean; onLink: (l: { email: string } & PasswordLink) => void }) {
  const qc = useQueryClient()
  const [email, setEmail] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [globalRole, setRole] = useState<User['globalRole']>('member')
  const superadmin = useMe().user.globalRole === 'superadmin'
  const invite = useMutation({
    mutationFn: () =>
      api<{ user: User; invite: PasswordLink }>('/admin/users', { method: 'POST', body: JSON.stringify({ email, displayName, globalRole, sendEmail: emailEnabled }) }),
    onSuccess: (r) => {
      onLink({ ...r.invite, email: r.user.email })
      setEmail('')
      setDisplayName('')
      qc.invalidateQueries({ queryKey: ['admin-users'] })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    invite.mutate()
  }
  return (
    <form onSubmit={submit} className="mt-6 rounded-lg border border-slate-200 bg-white p-4 text-sm">
      <h2 className="text-base font-semibold">Invite a user</h2>
      <p className="mt-1 text-slate-600">
        {emailEnabled
          ? 'ProWiki emails the user a link to choose a password. The link works once and expires in 7 days.'
          : 'Email is not configured, so copy the invite link and send it to the user yourself. The link works once and expires in 7 days.'}
      </p>
      <div className="mt-3 flex flex-wrap items-end gap-3">
        <label className="block">
          <span className="text-xs font-medium text-slate-600">Email</span>
          <Input type="email" required value={email} onChange={(e) => setEmail(e.target.value)} className="mt-1 block w-64" />
        </label>
        <label className="block">
          <span className="text-xs font-medium text-slate-600">Name</span>
          <Input value={displayName} onChange={(e) => setDisplayName(e.target.value)} className="mt-1 block w-48" />
        </label>
        <label className="block">
          <span className="text-xs font-medium text-slate-600">Role</span>
          <Select value={globalRole} onChange={(e) => setRole(e.target.value as User['globalRole'])} className="mt-1 block">
            <option value="member">Member</option>
            <option value="guest">Guest</option>
            <option value="admin">Admin</option>
            {superadmin && <option value="superadmin">Superadmin</option>}
          </Select>
        </label>
        <Button type="submit" disabled={invite.isPending}>
          Invite
        </Button>
      </div>
      <ErrorText error={invite.error} />
    </form>
  )
}

function LinkBox({ link, onClose }: { link: { email: string } & PasswordLink; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const what = link.purpose === 'invite' ? 'Invite link' : 'Password reset link'
  return (
    <div role="status" className="mt-4 rounded-lg border border-brand-100 bg-brand-50 p-4 text-sm">
      <p className="font-medium">
        {what} for {link.email}
        {link.emailSent ? ' (also sent by email)' : ''}
      </p>
      <p className="mt-1 text-slate-600">It works once. Anyone with the link can set the password, so send it only to {link.email}.</p>
      <div className="mt-2 flex gap-2">
        <Input readOnly value={link.link} aria-label={what} className="flex-1 font-mono text-xs" onFocus={(e) => e.target.select()} />
        <Button
          type="button"
          variant="secondary"
          onClick={() => {
            void navigator.clipboard?.writeText(link.link)
            setCopied(true)
          }}
        >
          {copied ? 'Copied' : 'Copy'}
        </Button>
        <Button type="button" variant="secondary" onClick={onClose}>
          Done
        </Button>
      </div>
    </div>
  )
}
