import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { type AdminUser, api, type PasswordLink, type User } from '../lib/api'
import { useMe } from '../lib/session'

type UsersView = { users: AdminUser[]; localAccounts: boolean; emailEnabled: boolean }

const providerName: Record<string, string> = { dev: 'Dev sign-in' }

/** Admin page: list users, change role and status, invite local accounts. */
export function Users() {
  const [q, setQ] = useState('')
  const users = useQuery({ queryKey: ['admin-users', q], queryFn: () => api<UsersView>(`/admin/users?q=${encodeURIComponent(q)}`) })
  const [link, setLink] = useState<{ email: string } & PasswordLink>()

  return (
    <div className="mx-auto max-w-5xl">
      <h1 className="text-2xl font-semibold tracking-tight">Users</h1>
      <p className="mt-2 text-slate-600">
        Admins manage every space and the settings of ProWiki. Members can create spaces. Guests only see spaces they are added to. Disabling a user signs
        them out at once.
      </p>
      {users.data?.localAccounts && <InviteForm emailEnabled={users.data.emailEnabled} onLink={setLink} />}
      {link && <LinkBox link={link} onClose={() => setLink(undefined)} />}
      <div className="mt-6 flex items-center gap-3">
        <Input type="search" placeholder="Filter by name or email" value={q} onChange={(e) => setQ(e.target.value)} className="w-72" aria-label="Filter users" />
      </div>
      <ErrorText error={users.error} />
      {users.data && (
        <table className="mt-3 w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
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
        </table>
      )}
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
          disabled={self || update.isPending}
          onChange={(e) => update.mutate({ globalRole: e.target.value as User['globalRole'] })}
        >
          <option value="admin">Admin</option>
          <option value="member">Member</option>
          <option value="guest">Guest</option>
        </Select>
      </td>
      <td className="px-3 py-2">
        <Button
          type="button"
          variant="secondary"
          disabled={self || update.isPending}
          onClick={() => update.mutate({ status: user.status === 'active' ? 'disabled' : 'active' })}
        >
          {user.status === 'active' ? 'Disable' : 'Enable'}
        </Button>
      </td>
      {localAccounts && (
        <td className="px-3 py-2 text-right">
          {canHavePassword && user.status === 'active' && (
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
