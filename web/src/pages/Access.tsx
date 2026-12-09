import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Ban, ChevronDown, ChevronRight, Eye, EyeOff, KeyRound, Lock, Pencil, User as UserIcon, Users as UsersIcon } from 'lucide-react'
import clsx from 'clsx'
import { useState } from 'react'
import { ErrorText, Input } from '../components/ui'
import { SpaceTypeName } from '../components/SpaceTypeName'
import type { AccessGrant, AccessPrincipal, AccessSpace, UserAccess } from '../lib/api.gen'
import {
  accessRestrictionsQuery,
  accessSpacesQuery,
  blockedSummary,
  grantSource,
  grantsByRole,
  principalName,
  restrictionSummary,
  roleLabel,
  roleReason,
  roles,
  spaceMatches,
  userAccessQuery,
} from '../lib/access'
import { useAdminUsers } from '../lib/directory'
import { useMe } from '../lib/session'

const roleStyle: Record<string, string> = {
  admin: 'bg-brand-50 text-brand-700 ring-brand-200',
  editor: 'bg-emerald-50 text-emerald-700 ring-emerald-200',
  viewer: 'bg-slate-100 text-slate-700 ring-slate-200',
  none: 'bg-red-50 text-red-700 ring-red-200',
}

function RoleBadge({ role }: { role: string }) {
  return (
    <span className={clsx('inline-flex rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset', roleStyle[role])}>
      {roleLabel[role as keyof typeof roleLabel] ?? role}
    </span>
  )
}

/** A user or group. Users open their own access view when onUser is given. */
function Chip({ p, denied, onUser }: { p: AccessPrincipal; denied?: boolean; onUser?: (id: string) => void }) {
  const Icon = p.type === 'group' ? UsersIcon : UserIcon
  const title = p.type === 'group' ? `Group, ${p.members ?? 0} ${p.members === 1 ? 'member' : 'members'}` : p.email
  const cls = clsx(
    'inline-flex max-w-full items-center gap-1 rounded-md px-1.5 py-0.5 text-xs',
    denied ? 'bg-red-50 text-red-700' : 'bg-slate-100 text-slate-700',
    p.missing && 'italic opacity-70',
  )
  const body = (
    <>
      <Icon className="size-3 shrink-0" aria-hidden />
      <span className="truncate">{principalName(p)}</span>
      {p.type === 'group' && <span className="text-slate-400">{p.members ?? 0}</span>}
    </>
  )
  if (onUser && p.type === 'user' && !p.missing)
    return (
      <button type="button" title={title} className={clsx(cls, 'hover:bg-brand-50 hover:text-brand-700')} onClick={() => onUser(p.id)}>
        {body}
      </button>
    )
  return (
    <span title={title} className={cls}>
      {body}
    </span>
  )
}

function Chips({ list, denied, onUser }: { list: AccessPrincipal[]; denied?: boolean; onUser?: (id: string) => void }) {
  if (!list.length) return <span className="text-xs text-slate-400">–</span>
  return (
    <div className="flex flex-wrap gap-1">
      {list.map((p) => (
        <Chip key={p.type + p.id} p={p} denied={denied} onUser={onUser} />
      ))}
    </div>
  )
}

/** Global admins see who has access to what: per space, and per user. */
export function Access({ initialUser }: { initialUser?: string }) {
  const me = useMe()
  const [tab, setTab] = useState<'spaces' | 'user'>(initialUser ? 'user' : 'spaces')
  const [userId, setUserId] = useState(initialUser ?? '')
  const admin = me.user.globalRole === 'admin' || me.user.globalRole === 'superadmin'
  if (!admin) return <p className="text-slate-600">Only admins see the access overview.</p>
  const openUser = (id: string) => {
    setUserId(id)
    setTab('user')
  }

  return (
    <div className="max-w-7xl">
      <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
        <KeyRound className="size-6 text-brand-600" aria-hidden /> Access
      </h1>
      <p className="mt-1 max-w-3xl text-sm text-slate-600">
        Who has access to what. A space role comes from the highest grant to the user or one of their groups. A denied group wins over
        every grant. Page, item and field restrictions narrow access inside a space; space admins and global admins pass them. Admins and
        superadmins are admins in every space.
      </p>
      <div role="tablist" className="mt-4 flex gap-1 border-b border-slate-200">
        {(
          [
            ['spaces', 'By space'],
            ['user', 'By user'],
          ] as const
        ).map(([value, label]) => (
          <button
            key={value}
            role="tab"
            type="button"
            aria-selected={tab === value}
            onClick={() => setTab(value)}
            className={clsx(
              '-mb-px border-b-2 px-3 py-2 text-sm font-medium',
              tab === value ? 'border-brand-600 text-brand-700' : 'border-transparent text-slate-500 hover:text-slate-700',
            )}
          >
            {label}
          </button>
        ))}
      </div>
      {tab === 'spaces' ? <BySpace onUser={openUser} /> : <ByUser userId={userId} onUser={setUserId} />}
    </div>
  )
}

function BySpace({ onUser }: { onUser: (id: string) => void }) {
  const list = useQuery(accessSpacesQuery)
  const [q, setQ] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const spaces = (list.data?.spaces ?? []).filter((s) => spaceMatches(s, q))
  return (
    <div className="mt-4">
      <Input
        type="search"
        placeholder="Filter by space, user, email or group"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        className="w-80"
        aria-label="Filter spaces"
      />
      <ErrorText error={list.error} />
      {list.data && (
        <div className="mt-3 overflow-x-auto">
          <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
            <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-3 py-2">Space</th>
                {roles.map((r) => (
                  <th key={r} className="px-3 py-2">
                    {roleLabel[r]}s
                  </th>
                ))}
                <th className="px-3 py-2">Denied</th>
                <th className="px-3 py-2">Restrictions</th>
              </tr>
            </thead>
            <tbody>
              {spaces.map((s) => (
                <SpaceRow key={s.id} space={s} open={open === s.key} onToggle={() => setOpen(open === s.key ? null : s.key)} onUser={onUser} />
              ))}
              {spaces.length === 0 && (
                <tr>
                  <td colSpan={6} className="px-3 py-6 text-center text-slate-500">
                    No spaces match.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function SpaceRow({ space: s, open, onToggle, onUser }: { space: AccessSpace; open: boolean; onToggle: () => void; onUser: (id: string) => void }) {
  const byRole = grantsByRole(s.grants)
  const summary = restrictionSummary(s)
  return (
    <>
      <tr className="border-t border-slate-100 align-top">
        <td className="px-3 py-2">
          <Link to="/spaces/$key" params={{ key: s.key }} className="font-medium text-slate-900 hover:text-brand-700">
            {s.name}
          </Link>
          <div className="text-xs text-slate-500">
            {s.key} · <SpaceTypeName type={s.type} />
            {s.archived && <span className="ml-1 rounded bg-amber-50 px-1 text-amber-800">archived</span>}
            {!s.aiEnabled && <span className="ml-1 rounded bg-slate-100 px-1">AI off</span>}
          </div>
        </td>
        {roles.map((r) => (
          <td key={r} className="max-w-56 px-3 py-2">
            <Chips list={byRole[r]} onUser={onUser} />
          </td>
        ))}
        <td className="max-w-48 px-3 py-2">
          <Chips list={s.denied} denied />
        </td>
        <td className="px-3 py-2">
          {summary ? (
            <button type="button" onClick={onToggle} aria-expanded={open} className="inline-flex items-center gap-1 text-left text-xs text-brand-700 hover:underline">
              {open ? <ChevronDown className="size-3.5" aria-hidden /> : <ChevronRight className="size-3.5" aria-hidden />}
              <Lock className="size-3.5" aria-hidden /> {summary}
            </button>
          ) : (
            <span className="text-xs text-slate-400">None</span>
          )}
        </td>
      </tr>
      {open && (
        <tr className="bg-slate-50/60">
          <td colSpan={6} className="px-3 py-3">
            <SpaceRestrictions spaceKey={s.key} onUser={onUser} />
          </td>
        </tr>
      )}
    </>
  )
}

function SpaceRestrictions({ spaceKey, onUser }: { spaceKey: string; onUser: (id: string) => void }) {
  const r = useQuery(accessRestrictionsQuery(spaceKey))
  if (r.error) return <ErrorText error={r.error} />
  if (!r.data) return <p className="text-xs text-slate-500">Loading…</p>
  const { pages, items, types, fields } = r.data
  const cell = 'px-2 py-1.5 align-top'
  return (
    <div className="grid gap-4 lg:grid-cols-2">
      {pages.length > 0 && (
        <section>
          <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">Pages (and their subpages)</h3>
          <table className="mt-1 w-full text-xs">
            <thead className="text-left text-slate-500">
              <tr>
                <th className={cell}>Page</th>
                <th className={cell}>Only these view</th>
                <th className={cell}>Only these edit</th>
              </tr>
            </thead>
            <tbody>
              {pages.map((p) => (
                <tr key={p.pageId} className="border-t border-slate-200">
                  <td className={cell}>
                    <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: p.pageId }} search={{}} className="text-brand-700 hover:underline">
                      {p.title}
                    </Link>
                  </td>
                  <td className={cell}>{p.view.length ? <Chips list={p.view} onUser={onUser} /> : <span className="text-slate-400">Everyone in the space</span>}</td>
                  <td className={cell}>{p.edit.length ? <Chips list={p.edit} onUser={onUser} /> : <span className="text-slate-400">All editors</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {(items.length > 0 || types.length > 0) && (
        <section>
          <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">Items and item types</h3>
          <table className="mt-1 w-full text-xs">
            <thead className="text-left text-slate-500">
              <tr>
                <th className={cell}>Item</th>
                <th className={cell}>Only these see it</th>
              </tr>
            </thead>
            <tbody>
              {types.map((t) => (
                <tr key={t.id} className="border-t border-slate-200">
                  <td className={cell}>
                    Every {t.title} <span className="text-slate-400">({t.items ?? 0})</span>
                  </td>
                  <td className={cell}>
                    <Chips list={t.allowed} onUser={onUser} />
                  </td>
                </tr>
              ))}
              {items.map((i) => (
                <tr key={i.id} className="border-t border-slate-200">
                  <td className={cell}>
                    <Link to="/spaces/$key/items/$itemKey" params={{ key: spaceKey, itemKey: i.key }} className="text-brand-700 hover:underline">
                      {i.key}
                    </Link>{' '}
                    {i.title}
                  </td>
                  <td className={cell}>
                    <Chips list={i.allowed} onUser={onUser} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {fields.length > 0 && (
        <section>
          <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">Fields</h3>
          <table className="mt-1 w-full text-xs">
            <thead className="text-left text-slate-500">
              <tr>
                <th className={cell}>Field</th>
                <th className={cell}>Only these groups see it</th>
              </tr>
            </thead>
            <tbody>
              {fields.map((f) => (
                <tr key={f.type + f.field} className="border-t border-slate-200">
                  <td className={cell}>
                    {f.type}: {f.field}
                  </td>
                  <td className={cell}>
                    <Chips list={f.groups} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  )
}

function ByUser({ userId, onUser }: { userId: string; onUser: (id: string) => void }) {
  const [q, setQ] = useState('')
  const users = useAdminUsers(q)
  const found = users.data?.users.slice(0, 8) ?? []
  return (
    <div className="mt-4 grid gap-6 lg:grid-cols-[18rem_1fr]">
      <div>
        <Input type="search" placeholder="Search name or email" value={q} onChange={(e) => setQ(e.target.value)} className="w-full" aria-label="Search users" />
        <ErrorText error={users.error} />
        <ul className="mt-2 divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
          {found.map((u) => (
            <li key={u.id}>
              <button
                type="button"
                onClick={() => onUser(u.id)}
                className={clsx('block w-full px-3 py-2 text-left text-sm hover:bg-slate-50', u.id === userId && 'bg-brand-50')}
              >
                <span className="block font-medium text-slate-900">{u.displayName}</span>
                <span className="block truncate text-xs text-slate-500">{u.email}</span>
              </button>
            </li>
          ))}
          {users.data && found.length === 0 && <li className="px-3 py-2 text-sm text-slate-500">No users match.</li>}
        </ul>
      </div>
      <div>{userId ? <UserAccessView id={userId} /> : <p className="text-sm text-slate-500">Pick a user to see everything they can reach and why.</p>}</div>
    </div>
  )
}

function UserAccessView({ id }: { id: string }) {
  const a = useQuery(userAccessQuery(id))
  if (a.error) return <ErrorText error={a.error} />
  if (!a.data) return <p className="text-sm text-slate-500">Loading…</p>
  const { user, groups, globalAdmin, spaces } = a.data
  const reachable = spaces.filter((s) => s.role !== 'none').length
  return (
    <div>
      <div className="rounded-lg border border-slate-200 bg-white p-4">
        <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h2 className="text-lg font-semibold">{user.displayName}</h2>
          <span className="text-sm text-slate-500">{user.email}</span>
          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-xs capitalize text-slate-700">{user.globalRole}</span>
          {user.status === 'disabled' && <span className="rounded bg-red-50 px-1.5 py-0.5 text-xs text-red-700">Disabled: cannot sign in</span>}
        </div>
        <div className="mt-2 flex flex-wrap items-center gap-2 text-sm text-slate-600">
          <span>Groups:</span>
          {groups.length ? <Chips list={groups} /> : <span className="text-slate-400">none</span>}
        </div>
        <p className="mt-2 text-sm text-slate-600">
          {globalAdmin
            ? 'Global admin: admin in every space and not limited by restrictions.'
            : `Access to ${reachable} ${reachable === 1 ? 'space' : 'spaces'}${spaces.length > reachable ? `, denied ${spaces.length - reachable}` : ''}.`}
        </p>
      </div>
      {spaces.length === 0 ? (
        <p className="mt-4 text-sm text-slate-500">Not a member of any space, directly or through a group.</p>
      ) : (
        <div className="mt-4 overflow-x-auto">
          <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-sm">
            <thead className="bg-slate-50 text-left text-xs uppercase tracking-wide text-slate-500">
              <tr>
                <th className="px-3 py-2">Space</th>
                <th className="px-3 py-2">Role</th>
                <th className="px-3 py-2">Granted through</th>
                <th className="px-3 py-2">Inside the space</th>
              </tr>
            </thead>
            <tbody>
              {spaces.map((s) => (
                <UserSpaceRow key={s.id} s={s} globalAdmin={globalAdmin} />
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function UserSpaceRow({ s, globalAdmin }: { s: UserAccess['spaces'][number]; globalAdmin: boolean }) {
  const [open, setOpen] = useState(false)
  const reason = roleReason(s, globalAdmin)
  const blocked = blockedSummary(s)
  const restricted = s.pages.length + s.items.length + s.types.length + s.hiddenFields.length > 0
  return (
    <>
      <tr className="border-t border-slate-100 align-top">
        <td className="px-3 py-2">
          <Link to="/spaces/$key" params={{ key: s.key }} className="font-medium text-slate-900 hover:text-brand-700">
            {s.name}
          </Link>
          <div className="text-xs text-slate-500">
            {s.key} · <SpaceTypeName type={s.type} />
            {s.archived && <span className="ml-1 rounded bg-amber-50 px-1 text-amber-800">archived</span>}
          </div>
        </td>
        <td className="px-3 py-2">
          <RoleBadge role={s.role} />
          {reason && <p className="mt-1 max-w-56 text-xs text-slate-500">{reason}</p>}
        </td>
        <td className="px-3 py-2">
          <ul className="space-y-1">
            {s.grants.map((g: AccessGrant) => (
              <li key={g.type + g.id} className="flex items-center gap-2 text-xs">
                <RoleBadge role={g.role} /> <span className="text-slate-600">{grantSource(g)}</span>
              </li>
            ))}
            {s.deniedBy.map((d) => (
              <li key={d.id} className="flex items-center gap-1 text-xs text-red-700">
                <Ban className="size-3.5" aria-hidden /> Denied: group {principalName(d)}
              </li>
            ))}
            {!s.grants.length && !s.deniedBy.length && globalAdmin && <li className="text-xs text-slate-500">Global role</li>}
          </ul>
        </td>
        <td className="px-3 py-2 text-xs">
          {s.role === 'none' ? (
            <span className="text-slate-400">Nothing</span>
          ) : s.bypassesRestrictions ? (
            <span className="text-slate-600">Everything; admins pass restrictions</span>
          ) : !restricted ? (
            <span className="text-slate-600">Everything; no restrictions</span>
          ) : (
            <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="inline-flex items-center gap-1 text-left text-brand-700 hover:underline">
              {open ? <ChevronDown className="size-3.5" aria-hidden /> : <ChevronRight className="size-3.5" aria-hidden />}
              {blocked || 'Passes every restriction'}
            </button>
          )}
        </td>
      </tr>
      {open && (
        <tr className="bg-slate-50/60">
          <td colSpan={4} className="px-3 py-3">
            <ul className="grid gap-1 text-xs sm:grid-cols-2">
              {s.pages.map((p) => (
                <li key={p.pageId} className="flex items-center gap-1.5">
                  {p.canEdit ? <Pencil className="size-3.5 text-emerald-600" aria-label="Can edit" /> : p.canView ? <Eye className="size-3.5 text-slate-500" aria-label="Can view" /> : <EyeOff className="size-3.5 text-red-600" aria-label="Hidden" />}
                  <Link to="/spaces/$key/pages/$pageId" params={{ key: s.key, pageId: p.pageId }} search={{}} className="hover:underline">
                    {p.title}
                  </Link>
                  <span className="text-slate-400">{p.canEdit ? 'edit' : p.canView ? 'view only' : 'hidden'}</span>
                </li>
              ))}
              {s.types.map((t) => (
                <li key={t.id} className="flex items-center gap-1.5">
                  {t.canView ? <Eye className="size-3.5 text-slate-500" aria-label="Sees" /> : <EyeOff className="size-3.5 text-red-600" aria-label="Hidden" />}
                  Every {t.title} <span className="text-slate-400">{t.canView ? 'visible' : 'hidden'}</span>
                </li>
              ))}
              {s.items.map((i) => (
                <li key={i.id} className="flex items-center gap-1.5">
                  {i.canView ? <Eye className="size-3.5 text-slate-500" aria-label="Sees" /> : <EyeOff className="size-3.5 text-red-600" aria-label="Hidden" />}
                  <Link to="/spaces/$key/items/$itemKey" params={{ key: s.key, itemKey: i.key }} className="hover:underline">
                    {i.key}
                  </Link>{' '}
                  {i.title} <span className="text-slate-400">{i.canView ? 'visible' : 'hidden'}</span>
                </li>
              ))}
              {s.hiddenFields.map((f) => (
                <li key={f} className="flex items-center gap-1.5">
                  <EyeOff className="size-3.5 text-red-600" aria-label="Hidden" /> Field {f} <span className="text-slate-400">hidden</span>
                </li>
              ))}
            </ul>
          </td>
        </tr>
      )}
    </>
  )
}
