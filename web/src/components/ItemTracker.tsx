import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Link2Off, Send } from 'lucide-react'
import { useState } from 'react'
import { api } from '../lib/api'
import type { TrackerLink } from '../lib/api.gen'
import { providerLabel } from '../lib/trackers'
import { ErrorText } from './ui'

type Option = { id: string; name: string; provider: TrackerLink['provider'] }
type View = { link: TrackerLink | null; connections: Option[] }

/** The item's issue in GitLab, GitHub or Azure DevOps, or a button to create one. */
export function ItemTracker({ itemKey, canEdit }: { itemKey: string; canEdit: boolean }) {
  const qc = useQueryClient()
  const key = ['items', itemKey, 'tracker']
  const view = useQuery({ queryKey: key, queryFn: () => api<View>(`/items/${itemKey}/tracker`) })
  const [picking, setPicking] = useState(false)
  const send = useMutation({
    mutationFn: (connectionId: string) => api<{ link: TrackerLink }>(`/items/${itemKey}/tracker`, { method: 'POST', body: JSON.stringify({ connectionId }) }),
    onSuccess: (r) => {
      qc.setQueryData<View>(key, (v) => (v ? { ...v, link: r.link } : v))
      setPicking(false)
    },
  })
  const unlink = useMutation({
    mutationFn: () => api(`/items/${itemKey}/tracker`, { method: 'DELETE' }),
    onSuccess: () => qc.setQueryData<View>(key, (v) => (v ? { ...v, link: null } : v)),
  })
  if (!view.data) return null
  const { link, connections } = view.data
  if (link) {
    return (
      <div className="flex items-center gap-2 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-sm">
        <a href={link.url} target="_blank" rel="noreferrer" className="flex min-w-0 items-center gap-2 text-slate-700 hover:underline">
          <ExternalLink className="size-4 shrink-0" aria-hidden />
          <span className="truncate">
            {providerLabel[link.provider]} {link.externalKey}
          </span>
        </a>
        <span className={link.state === 'closed' ? 'text-xs text-emerald-700' : 'text-xs text-slate-500'}>{link.state}</span>
        {canEdit && (
          <button
            type="button"
            title="Stop syncing (the issue stays)"
            aria-label="Stop syncing"
            onClick={() => unlink.mutate()}
            className="ml-auto rounded p-0.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
          >
            <Link2Off className="size-4" aria-hidden />
          </button>
        )}
      </div>
    )
  }
  if (!canEdit || connections.length === 0) return null
  const pick = (id: string) => send.mutate(id)
  return (
    <div>
      <button
        type="button"
        disabled={send.isPending}
        onClick={() => (connections.length === 1 ? pick(connections[0].id) : setPicking(!picking))}
        className="flex w-full items-center gap-2 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-sm text-slate-700 hover:bg-slate-50 disabled:opacity-60"
      >
        <Send className="size-4" aria-hidden />
        {send.isPending
          ? 'Creating issue…'
          : connections.length === 1
            ? `Create issue in ${providerLabel[connections[0].provider]}`
            : 'Create issue in…'}
      </button>
      {picking && (
        <ul className="mt-1 rounded-md border border-slate-200 bg-white text-sm">
          {connections.map((c) => (
            <li key={c.id}>
              <button type="button" onClick={() => pick(c.id)} className="w-full px-3 py-1.5 text-left hover:bg-slate-50">
                {providerLabel[c.provider]}: {c.name}
              </button>
            </li>
          ))}
        </ul>
      )}
      <ErrorText error={send.error} />
    </div>
  )
}
