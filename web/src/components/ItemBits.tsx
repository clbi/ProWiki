import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronDown, ChevronsDown, ChevronsUp, ChevronUp, Equal, X } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { api, type Item, type Priority, type StatusCategory, type User, type UserRef } from '../lib/api'
import { categoryClass, itemTypesQuery, typeColorClass } from '../lib/items'
import { Button, ErrorText, Input, Select } from './ui'

export function TypeIcon({ color, name }: { color: string; name: string }) {
  return (
    <span
      title={name}
      aria-label={name}
      className={clsx('inline-flex size-4 shrink-0 items-center justify-center rounded text-[10px] font-bold text-white', typeColorClass[color] ?? 'bg-slate-500')}
    >
      {name.charAt(0).toUpperCase()}
    </span>
  )
}

const priorityIcon: Record<Priority, { icon: typeof ChevronUp; className: string }> = {
  highest: { icon: ChevronsUp, className: 'text-red-600' },
  high: { icon: ChevronUp, className: 'text-orange-500' },
  medium: { icon: Equal, className: 'text-amber-500' },
  low: { icon: ChevronDown, className: 'text-sky-500' },
  lowest: { icon: ChevronsDown, className: 'text-sky-400' },
}

export function PriorityIcon({ priority }: { priority: Priority }) {
  const { icon: Icon, className } = priorityIcon[priority]
  return <Icon className={clsx('size-4 shrink-0', className)} aria-label={`Priority ${priority}`} role="img" />
}

export function StatusPill({ name, category }: { name: string; category: StatusCategory }) {
  return <span className={clsx('inline-block rounded px-1.5 py-0.5 text-xs font-semibold uppercase tracking-wide', categoryClass[category])}>{name}</span>
}

export function Avatar({ user, size = 'sm' }: { user: UserRef | null; size?: 'sm' | 'md' }) {
  if (!user) return null
  const initials = user.displayName
    .split(/\s+/)
    .map((w) => w.charAt(0))
    .slice(0, 2)
    .join('')
    .toUpperCase()
  return (
    <span
      title={user.displayName}
      className={clsx(
        'inline-flex shrink-0 items-center justify-center rounded-full bg-brand-100 font-semibold text-brand-700',
        size === 'sm' ? 'size-6 text-[10px]' : 'size-8 text-xs',
      )}
    >
      {initials}
    </span>
  )
}

/** Search-as-you-type user picker. */
export function UserPicker({ value, onChange, label, emptyText = 'Unassigned' }: { value: UserRef | null; onChange: (u: UserRef | null) => void; label: string; emptyText?: string }) {
  const [q, setQ] = useState('')
  const [open, setOpen] = useState(false)
  const users = useQuery({
    queryKey: ['users', q],
    queryFn: () => api<{ users: User[] }>(`/users?q=${encodeURIComponent(q)}`),
    enabled: open && q.length >= 2,
  })
  if (value && !open) {
    return (
      <div className="flex items-center gap-2">
        <Avatar user={value} />
        <button type="button" className="text-sm hover:underline" onClick={() => setOpen(true)} aria-label={`Change ${label}`}>
          {value.displayName}
        </button>
        <button type="button" aria-label={`Clear ${label}`} className="text-slate-400 hover:text-slate-700" onClick={() => onChange(null)}>
          <X className="size-3.5" />
        </button>
      </div>
    )
  }
  if (!open) {
    return (
      <button type="button" className="text-sm text-slate-500 hover:underline" onClick={() => setOpen(true)} aria-label={`Set ${label}`}>
        {emptyText}
      </button>
    )
  }
  return (
    <div className="relative">
      <Input
        autoFocus
        aria-label={label}
        className="w-full"
        placeholder="Search name or email"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        onBlur={() => setTimeout(() => setOpen(false), 150)}
        onKeyDown={(e) => e.key === 'Escape' && setOpen(false)}
      />
      {users.data && users.data.users.length > 0 && (
        <ul className="absolute z-20 mt-1 max-h-60 w-full overflow-auto rounded-md border border-slate-200 bg-white py-1 shadow-lg">
          {users.data.users.map((u) => (
            <li key={u.id}>
              <button
                type="button"
                className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-sm hover:bg-slate-50"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  onChange({ id: u.id, displayName: u.displayName, email: u.email })
                  setOpen(false)
                  setQ('')
                }}
              >
                <Avatar user={u} />
                <span>
                  {u.displayName} <span className="text-slate-500">{u.email}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** Inline form to create an item; opens the new item when done unless onCreated is given. */
export function CreateItem({
  spaceKey,
  status,
  parent,
  defaultType,
  onDone,
  onCreated,
}: {
  spaceKey: string
  status?: string
  parent?: string
  defaultType?: string
  onDone: () => void
  onCreated?: (it: Item) => void
}) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const types = useQuery(itemTypesQuery(spaceKey))
  const [type, setType] = useState(defaultType ?? '')
  const [title, setTitle] = useState('')
  const chosen = type || types.data?.find((t) => t.level === 0 || t.level === 1)?.key || types.data?.[0]?.key || ''
  const create = useMutation({
    mutationFn: () =>
      api<Item>(`/spaces/${spaceKey}/items`, {
        method: 'POST',
        body: JSON.stringify({ type: chosen, title, status, parent }),
      }),
    onSuccess: (it) => {
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'items'] })
      if (parent) qc.invalidateQueries({ queryKey: ['items', parent] })
      setTitle('')
      if (onCreated) onCreated(it)
      else navigate({ to: '/spaces/$key/items/$itemKey', params: { key: spaceKey, itemKey: it.key } })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    if (title.trim()) create.mutate()
  }
  return (
    <form onSubmit={submit} className="flex flex-wrap items-center gap-2 rounded-lg border border-slate-200 bg-white p-2 shadow-sm">
      <Select aria-label="Item type" value={chosen} onChange={(e) => setType(e.target.value)} className="w-36">
        {types.data?.map((t) => (
          <option key={t.key} value={t.key}>
            {t.name}
          </option>
        ))}
      </Select>
      <Input
        autoFocus
        aria-label="Title"
        className="min-w-48 flex-1"
        placeholder="What needs to be done?"
        value={title}
        onChange={(e) => setTitle(e.target.value)}
        onKeyDown={(e) => e.key === 'Escape' && onDone()}
      />
      <Button type="submit" disabled={!title.trim() || create.isPending}>
        Create
      </Button>
      <Button type="button" variant="secondary" onClick={onDone}>
        Cancel
      </Button>
      <div className="basis-full">
        <ErrorText error={create.error} />
      </div>
    </form>
  )
}
