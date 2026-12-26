import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useLocation, useParams } from '@tanstack/react-router'
import clsx from 'clsx'
import { BookOpen, ChartGantt, FileSignature, ChevronDown, ClipboardCheck, FileCheck2, Handshake, KanbanSquare, Lightbulb, LayoutDashboard, ListTodo, Repeat, Settings, ShieldAlert, ShieldCheck, ShieldOff, FlaskConical, Trash2, Users, Vote } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { ActivityFeed } from '../components/ActivityFeed'
import { PageTree } from '../components/PageTree'
import { ArchivedBanner } from '../components/SpaceArchive'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type DeniedGroup, type Member, type SpaceRole, type SpaceTypeInfo } from '../lib/api'
import { itemTypesQuery } from '../lib/items'
import { spaceQuery, useSpaceType } from '../lib/spaces'
import { SpaceTypeName } from '../components/SpaceTypeName'
import { userSearchQuery } from '../lib/users'
import { groupsQuery } from '../lib/groups'

const roles: SpaceRole[] = ['viewer', 'editor', 'admin']

type Section = SpaceTypeInfo['sections'][number]

/** Navigation entries for the extra sections a space type declares. */
const sectionLinks: Partial<Record<Section, readonly (readonly [string, string, typeof Settings])[]>> = {
  controls: [['/controls', 'Controls', ShieldCheck]],
  soa: [['/soa', 'Statement of Applicability', ClipboardCheck]],
  faq: [['/faq', 'FAQ', BookOpen]],
  contracts: [['/contracts', 'Contracts', FileSignature]],
  crm: [['/crm', 'Sales CRM', Handshake]],
  ideas: [['/ideas', 'Ideas', Lightbulb]],
  tests: [['/tests', 'Tests', FlaskConical]],
  polls: [['/polls', 'Polls', Vote]],
}

/** Space shell: page tree on the left, the selected page or overview on the right. */
export function SpaceLayout({ spaceKey }: { spaceKey: string }) {
  const space = useQuery(spaceQuery(spaceKey))
  const { pageId } = useParams({ strict: false })
  const path = useLocation({ select: (l) => l.pathname })
  // On small screens the page tree folds away above the content.
  const [treeOpenAt, setTreeOpenAt] = useState<string | null>(null)
  const treeOpen = treeOpenAt === path
  const typeSections = useSpaceType(space.data?.type)?.sections ?? []
  // Any space with a scored item type (an admin added discovery) shows Ideas too.
  const types = useQuery(itemTypesQuery(spaceKey))
  const sections: Section[] = typeSections.includes('ideas') || !types.data?.some((t) => t.scoring) ? typeSections : [...typeSections, 'ideas']

  if (space.isError) return <p className="text-slate-600">This space does not exist or you do not have access.</p>
  if (!space.data) return null
  const s = space.data
  return (
    <div className="-m-4 flex min-h-[calc(100%+2rem)] flex-col sm:-m-6 sm:min-h-[calc(100%+3rem)] lg:-m-8 lg:min-h-[calc(100%+4rem)] lg:flex-row">
      <aside className="shrink-0 border-b border-slate-200 bg-white p-3 lg:w-60 lg:border-r lg:border-b-0">
        <div className="mb-2 flex items-center gap-2 lg:mb-3">
          <Link to="/spaces/$key" params={{ key: s.key }} className="flex min-w-0 flex-1 items-center gap-2 rounded-md px-1 py-1 hover:bg-slate-50">
            <span className="rounded bg-brand-50 px-1.5 py-0.5 font-mono text-xs font-semibold text-brand-700">{s.key}</span>
            <span className="truncate font-medium">{s.name}</span>
          </Link>
          <button
            type="button"
            onClick={() => setTreeOpenAt(treeOpen ? null : path)}
            aria-expanded={treeOpen}
            aria-controls="space-pages"
            className="flex shrink-0 items-center gap-1 rounded-md border border-slate-200 px-2 py-1 text-sm text-slate-700 hover:bg-slate-50 lg:hidden"
          >
            Pages <ChevronDown className={clsx('size-4 transition-transform', treeOpen && 'rotate-180')} aria-hidden />
          </button>
        </div>
        <nav aria-label="Space" className="-mx-3 flex gap-1 overflow-x-auto px-3 text-sm whitespace-nowrap lg:mx-0 lg:mb-4 lg:block lg:space-y-0.5 lg:overflow-visible lg:px-0">
          {(
            [
              ['', 'Overview', LayoutDashboard],
              ['/items', 'Items', ListTodo],
              ['/board', 'Board', KanbanSquare],
              ['/timeline', 'Timeline', ChartGantt],
              ['/register', 'Page register', FileCheck2],
              ['/recurring', 'Recurring work', Repeat],
              ...sections.flatMap((x) => sectionLinks[x] ?? []),
              ...(s.myRole === 'admin' || s.canArchive || s.canDelete ? ([['/settings', 'Settings', Settings]] as const) : []),
            ] as const
          ).map(([sub, label, Icon]) => {
            const href = `/spaces/${s.key}${sub}`
            const active = sub === '' ? path === href || path === href + '/' : path.startsWith(href)
            return (
              <Link
                key={label}
                to={href}
                className={clsx('flex shrink-0 items-center gap-2 rounded-md px-2 py-1.5', active ? 'bg-brand-50 font-medium text-brand-700' : 'text-slate-700 hover:bg-slate-50')}
              >
                <Icon className="size-4" aria-hidden /> {label}
              </Link>
            )
          })}
          {sections.includes('vendor-risks') && (
            <Link
              to="/risks"
              search={{ space: s.key }}
              className="flex shrink-0 items-center gap-2 rounded-md px-2 py-1.5 text-slate-700 hover:bg-slate-50"
            >
              <ShieldAlert className="size-4" aria-hidden /> Vendor risks
            </Link>
          )}
        </nav>
        <div id="space-pages" className={clsx('mt-3 lg:mt-0 lg:block', !treeOpen && 'hidden')}>
          <PageTree spaceKey={s.key} canCreate={s.myRole === 'admin' || s.myRole === 'editor'} activeId={pageId} />
        </div>
      </aside>
      <div className="min-w-0 flex-1 p-4 sm:p-6 lg:p-8">
        <ArchivedBanner space={s} />
        <Outlet />
      </div>
    </div>
  )
}

export function SpaceOverview({ spaceKey }: { spaceKey: string }) {
  const space = useQuery(spaceQuery(spaceKey))
  if (!space.data) return null
  const s = space.data
  return (
    <div className="mx-auto max-w-4xl">
      <div className="flex items-center gap-2">
        <span className="rounded bg-brand-50 px-1.5 py-0.5 font-mono text-sm font-semibold text-brand-700">{s.key}</span>
        <h1 className="text-2xl font-semibold tracking-tight">{s.name}</h1>
      </div>
      <p className="mt-1 text-sm text-slate-500">
        <SpaceTypeName type={s.type} /> space · your role: {s.myRole}
      </p>
      {s.description && <p className="mt-4 text-slate-700">{s.description}</p>}
      {s.type === 'crm' && (
        <Link
          to="/spaces/$key/crm"
          params={{ key: s.key }}
          className="mt-6 flex items-center gap-3 rounded-lg border border-teal-200 bg-teal-50 p-4 text-teal-900 hover:bg-teal-100"
        >
          <Handshake className="size-5" aria-hidden />
          <span>
            <span className="font-medium">Open the Sales CRM</span>
            <span className="block text-sm text-teal-800">Pipeline, deals, organizations, contacts and activities. Members below reach it: viewers read, editors add and change, admins also delete and shape the pipeline.</span>
          </span>
        </Link>
      )}
      <p className="mt-6 rounded-lg border border-dashed border-slate-300 p-6 text-center text-sm text-slate-500">
        Pages are in the tree on the left. Track work under Items and Board; space admins shape item types and workflows under Settings.
      </p>
      <div className="mt-8">
        <ActivityFeed spaceKey={s.key} />
      </div>
      <Members spaceKey={s.key} canManage={s.myRole === 'admin'} />
      {s.myRole === 'admin' && <DeniedGroups spaceKey={s.key} />}
    </div>
  )
}

function Members({ spaceKey, canManage }: { spaceKey: string; canManage: boolean }) {
  const qc = useQueryClient()
  const key = ['spaces', spaceKey, 'members']
  const members = useQuery({ queryKey: key, queryFn: () => api<{ members: Member[] }>(`/spaces/${spaceKey}/members`) })
  const invalidate = () => qc.invalidateQueries({ queryKey: key })

  const setRole = useMutation({
    mutationFn: (m: { principalType: string; principalId: string; role: SpaceRole }) =>
      api(`/spaces/${spaceKey}/members`, { method: 'PUT', body: JSON.stringify(m) }),
    onSuccess: invalidate,
  })
  const remove = useMutation({
    mutationFn: (m: Member) => api(`/spaces/${spaceKey}/members/${m.principalType}/${m.principalId}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })

  return (
    <section className="mt-8">
      <h2 className="flex items-center gap-2 text-lg font-semibold">
        <Users className="size-5" aria-hidden /> Members
      </h2>
      <ErrorText error={setRole.error ?? remove.error} />
      <div className="mt-3 overflow-x-auto">
      <table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-left text-sm">
        <tbody>
          {members.data?.members.map((m) => (
            <tr key={m.principalType + m.principalId} className="border-t border-slate-100 first:border-0">
              <td className="px-4 py-2">
                <div className="font-medium">{m.name}</div>
                <div className="text-xs text-slate-500">{m.principalType === 'group' ? 'Group' : m.email}</div>
              </td>
              <td className="w-40 px-4 py-2">
                {canManage ? (
                  <Select
                    aria-label={`Role for ${m.name}`}
                    className="w-full"
                    value={m.role}
                    onChange={(e) => setRole.mutate({ ...m, role: e.target.value as SpaceRole })}
                  >
                    {roles.map((r) => (
                      <option key={r} value={r}>
                        {r}
                      </option>
                    ))}
                  </Select>
                ) : (
                  <span className="capitalize">{m.role}</span>
                )}
              </td>
              {canManage && (
                <td className="w-12 px-2 py-2 text-right">
                  <Button variant="danger" aria-label={`Remove ${m.name}`} onClick={() => remove.mutate(m)}>
                    <Trash2 className="size-4" aria-hidden />
                  </Button>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
      </div>
      {canManage && <AddMember onAdd={(m) => setRole.mutateAsync(m)} />}
    </section>
  )
}

/** Groups denied the space: their members lose access whatever they are granted. Space admins only. */
function DeniedGroups({ spaceKey }: { spaceKey: string }) {
  const qc = useQueryClient()
  const key = ['spaces', spaceKey, 'denied-groups']
  const denied = useQuery({ queryKey: key, queryFn: () => api<{ groups: DeniedGroup[] }>(`/spaces/${spaceKey}/denied-groups`) })
  const groups = useQuery(groupsQuery)
  const [selected, setSelected] = useState('')
  const invalidate = () => qc.invalidateQueries({ queryKey: key })
  const deny = useMutation({
    mutationFn: (id: string) => api(`/spaces/${spaceKey}/denied-groups/${id}`, { method: 'PUT' }),
    onSuccess: () => {
      setSelected('')
      return invalidate()
    },
  })
  const allow = useMutation({
    mutationFn: (id: string) => api(`/spaces/${spaceKey}/denied-groups/${id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
  const deniedIds = new Set(denied.data?.groups.map((g) => g.groupId))

  return (
    <section className="mt-8">
      <h2 className="flex items-center gap-2 text-lg font-semibold">
        <ShieldOff className="size-5" aria-hidden /> Denied groups
      </h2>
      <p className="mt-1 text-sm text-slate-500">
        Members of these groups cannot see or use this space, even if they are members directly or through another group. Global admins are not affected.
      </p>
      <ErrorText error={deny.error ?? allow.error} />
      {denied.data && denied.data.groups.length > 0 && (
        <ul className="mt-3 divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white text-sm">
          {denied.data.groups.map((g) => (
            <li key={g.groupId} className="flex items-center justify-between px-4 py-2">
              <span className="font-medium">{g.name}</span>
              <Button variant="danger" aria-label={`Allow ${g.name} again`} onClick={() => allow.mutate(g.groupId)}>
                <Trash2 className="size-4" aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form
        className="mt-3 flex flex-wrap items-end gap-2 rounded-lg border border-slate-200 bg-white p-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (selected) deny.mutate(selected)
        }}
      >
        <Select aria-label="Group to deny" value={selected} onChange={(e) => setSelected(e.target.value)} className="min-w-56 flex-1">
          <option value="">Choose a group…</option>
          {groups.data?.groups
            .filter((g) => !deniedIds.has(g.id))
            .map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
        </Select>
        <Button type="submit" variant="danger" disabled={!selected}>
          Deny access
        </Button>
      </form>
    </section>
  )
}

function AddMember({ onAdd }: { onAdd: (m: { principalType: string; principalId: string; role: SpaceRole }) => Promise<unknown> }) {
  const [kind, setKind] = useState<'user' | 'group'>('user')
  const [q, setQ] = useState('')
  const [selected, setSelected] = useState('')
  const [role, setRole] = useState<SpaceRole>('viewer')
  const users = useQuery({ ...userSearchQuery(q), enabled: kind === 'user' && q.length >= 2 })
  const groups = useQuery({ ...groupsQuery, enabled: kind === 'group' })

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (!selected) return
    await onAdd({ principalType: kind, principalId: selected, role })
    setSelected('')
    setQ('')
  }

  return (
    <form onSubmit={submit} className="mt-3 flex flex-wrap items-end gap-2 rounded-lg border border-slate-200 bg-white p-3">
      <Select aria-label="Member type" value={kind} onChange={(e) => { setKind(e.target.value as 'user' | 'group'); setSelected('') }} className="w-28">
        <option value="user">User</option>
        <option value="group">Group</option>
      </Select>
      {kind === 'user' ? (
        <div className="min-w-56 flex-1">
          <Input aria-label="Find user" className="w-full" placeholder="Search name or email" value={q} onChange={(e) => setQ(e.target.value)} />
          {users.data && users.data.users.length > 0 && (
            <Select aria-label="User" value={selected} onChange={(e) => setSelected(e.target.value)} className="mt-2 w-full">
              <option value="">Choose a user…</option>
              {users.data.users.map((u) => (
                <option key={u.id} value={u.id}>
                  {u.displayName} ({u.email})
                </option>
              ))}
            </Select>
          )}
        </div>
      ) : (
        <Select aria-label="Group" value={selected} onChange={(e) => setSelected(e.target.value)} className="min-w-56 flex-1">
          <option value="">Choose a group…</option>
          {groups.data?.groups.map((g) => (
            <option key={g.id} value={g.id}>
              {g.name}
            </option>
          ))}
        </Select>
      )}
      <Select aria-label="Role" value={role} onChange={(e) => setRole(e.target.value as SpaceRole)} className="w-32">
        {roles.map((r) => (
          <option key={r} value={r}>
            {r}
          </option>
        ))}
      </Select>
      <Button type="submit" disabled={!selected}>
        Add
      </Button>
    </form>
  )
}
