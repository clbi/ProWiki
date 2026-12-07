import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { Archive, ArchiveRestore, Trash2 } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { api, type Space, type SpaceContents } from '../lib/api'
import { formatSize } from '../lib/attachments'
import { archivedSpacesQuery } from '../lib/spaces'
import { SpaceTypeName } from './SpaceTypeName'
import { Button, ErrorText, Input } from './ui'

function useArchive(space: Space) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (archive: boolean) => api<Space>(`/spaces/${space.key}/${archive ? 'archive' : 'unarchive'}`, { method: 'POST' }),
    onSuccess: (s) => {
      qc.setQueryData(['spaces', s.key], s)
      qc.invalidateQueries({ queryKey: ['spaces'] })
      qc.invalidateQueries({ queryKey: ['archived-spaces'] })
    },
  })
}

/** Shown above every screen of an archived space. */
export function ArchivedBanner({ space }: { space: Space }) {
  const restore = useArchive(space)
  if (!space.archivedAt) return null
  return (
    <div role="status" className="mb-6 flex flex-wrap items-center gap-3 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
      <Archive className="size-4 shrink-0" aria-hidden />
      <span className="flex-1">
        This space was archived on {new Date(space.archivedAt).toLocaleDateString()}. It is read-only and hidden from lists and search.
      </span>
      {space.canArchive && (
        <Button variant="secondary" onClick={() => restore.mutate(false)} disabled={restore.isPending}>
          <ArchiveRestore className="size-4" aria-hidden /> Restore
        </Button>
      )}
      <ErrorText error={restore.error} />
    </div>
  )
}

/** Archive, restore and delete controls in the space settings. */
export function SpaceLifecycle({ space }: { space: Space }) {
  const archive = useArchive(space)
  return (
    <div className="max-w-2xl space-y-6">
      {space.canArchive && (
        <section className="rounded-lg border border-slate-200 bg-white p-4 text-sm">
          {space.archivedAt ? (
            <>
              <h2 className="font-medium">Restore the space</h2>
              <p className="mt-1 text-slate-600">Members can edit again, and the space shows up in lists, search and reports.</p>
              <Button className="mt-3" onClick={() => archive.mutate(false)} disabled={archive.isPending}>
                <ArchiveRestore className="size-4" aria-hidden /> Restore space
              </Button>
            </>
          ) : (
            <>
              <h2 className="font-medium">Archive the space</h2>
              <p className="mt-1 text-slate-600">
                The space becomes read-only and is hidden from the space list, search, reports and the annual wheel. Members can still open it
                from Archived spaces, and space admins can restore it at any time. Mailboxes and incoming webhooks pause while it is archived.
              </p>
              <Button variant="secondary" className="mt-3" onClick={() => archive.mutate(true)} disabled={archive.isPending}>
                <Archive className="size-4" aria-hidden /> Archive space
              </Button>
            </>
          )}
          <ErrorText error={archive.error} />
        </section>
      )}
      {space.canDelete && <DeleteSpace space={space} />}
      {!space.canArchive && !space.canDelete && <p className="text-sm text-slate-600">Only space admins can archive this space.</p>}
    </div>
  )
}

function DeleteSpace({ space }: { space: Space }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [confirm, setConfirm] = useState('')
  const contents = useQuery({
    queryKey: ['spaces', space.key, 'contents'],
    queryFn: () => api<SpaceContents>(`/spaces/${space.key}/contents`),
    enabled: open,
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${space.key}`, { method: 'DELETE', body: JSON.stringify({ confirm }) }),
    onSuccess: () => {
      qc.removeQueries({ queryKey: ['spaces', space.key] })
      qc.invalidateQueries({ queryKey: ['spaces'] })
      qc.invalidateQueries({ queryKey: ['archived-spaces'] })
      navigate({ to: '/spaces' })
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    remove.mutate()
  }

  const c = contents.data
  return (
    <section className="rounded-lg border border-red-200 bg-white p-4 text-sm">
      <h2 className="font-medium text-red-700">Delete the space</h2>
      <p className="mt-1 text-slate-600">
        Deletes every page, item, comment, attachment, workflow, automation rule and integration in the space for good. This cannot be undone. The
        audit log keeps a record of the deletion. Consider archiving instead, or export the space first.
      </p>
      {!open ? (
        <Button variant="danger" className="mt-3 border border-red-300" onClick={() => setOpen(true)}>
          <Trash2 className="size-4" aria-hidden /> Delete space…
        </Button>
      ) : (
        <form onSubmit={submit} className="mt-3 space-y-3">
          {c && (
            <p className="text-slate-700">
              {space.key} holds {c.pages} {c.pages === 1 ? 'page' : 'pages'}, {c.items} {c.items === 1 ? 'item' : 'items'} and {c.attachments}{' '}
              {c.attachments === 1 ? 'attachment' : 'attachments'} ({formatSize(c.attachmentBytes)}).
            </p>
          )}
          <label className="block">
            <span>
              Type <strong className="font-mono">{space.key}</strong> to confirm
            </span>
            <Input
              autoFocus
              value={confirm}
              onChange={(e) => setConfirm(e.target.value.toUpperCase())}
              className="mt-1 block w-48 font-mono uppercase"
              aria-label="Space key"
            />
          </label>
          <ErrorText error={remove.error} />
          <div className="flex gap-2">
            <Button type="submit" className="bg-red-600 hover:bg-red-700" disabled={confirm !== space.key || remove.isPending}>
              Delete {space.key} for good
            </Button>
            <Button
              type="button"
              variant="secondary"
              onClick={() => {
                setOpen(false)
                setConfirm('')
              }}
            >
              Cancel
            </Button>
          </div>
        </form>
      )}
    </section>
  )
}

/** Archived spaces the user can see, to open read-only or restore. */
export function ArchivedSpaces() {
  const list = useQuery(archivedSpacesQuery)
  if (!list.data) return null
  if (list.data.length === 0) return <p className="mt-4 text-sm text-slate-600">No archived spaces.</p>
  return (
    <ul className="mt-4 divide-y divide-slate-200 rounded-lg border border-slate-200 bg-white">
      {list.data.map((s) => (
        <ArchivedRow key={s.id} space={s} />
      ))}
    </ul>
  )
}

function ArchivedRow({ space }: { space: Space }) {
  const restore = useArchive(space)
  return (
    <li className="flex flex-wrap items-center gap-3 p-3 text-sm">
      <Link to="/spaces/$key" params={{ key: space.key }} className="flex min-w-0 flex-1 items-center gap-2 hover:underline">
        <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs font-semibold text-slate-600">{space.key}</span>
        <span className="truncate font-medium">{space.name}</span>
        <span className="text-xs text-slate-500"><SpaceTypeName type={space.type} /></span>
      </Link>
      {space.archivedAt && <span className="text-xs text-slate-500">Archived {new Date(space.archivedAt).toLocaleDateString()}</span>}
      {space.canArchive && (
        <Button variant="secondary" onClick={() => restore.mutate(false)} disabled={restore.isPending}>
          <ArchiveRestore className="size-4" aria-hidden /> Restore
        </Button>
      )}
      <ErrorText error={restore.error} />
    </li>
  )
}
