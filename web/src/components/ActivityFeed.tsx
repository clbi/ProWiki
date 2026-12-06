import { useInfiniteQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { FileText, FolderKanban, History, SquareCheck } from 'lucide-react'
import { activityVerb, timeAgo, type ActivityPage } from '../lib/activity'
import { api, type ActivityEntry } from '../lib/api'

const icons = { page: FileText, item: SquareCheck, space: FolderKanban }

/** Latest changes to pages, items and spaces the user can see, newest
 * first, with "Show more" for older ones. spaceKey limits it to one space. */
export function ActivityFeed({ spaceKey, pageSize = 10 }: { spaceKey?: string; pageSize?: number }) {
  const feed = useInfiniteQuery({
    queryKey: ['activity', spaceKey ?? '', pageSize],
    queryFn: ({ pageParam }) => {
      const q = new URLSearchParams({ limit: String(pageSize) })
      if (spaceKey) q.set('space', spaceKey)
      if (pageParam) q.set('before', pageParam)
      return api<ActivityPage>(`/activity?${q}`)
    },
    initialPageParam: '',
    getNextPageParam: (last) => last.next || undefined,
  })
  const entries = feed.data?.pages.flatMap((p) => p.entries) ?? []

  return (
    <section className="rounded-lg border border-slate-200 bg-white" aria-label="Latest activity">
      <h2 className="flex items-center gap-2 border-b border-slate-200 px-4 py-3 font-medium">
        <History className="size-4 text-brand-600" aria-hidden /> Latest activity
      </h2>
      {feed.isError && <p className="px-4 py-6 text-sm text-red-600">Could not load the activity.</p>}
      {feed.isSuccess && entries.length === 0 && <p className="px-4 py-6 text-sm text-slate-500">No changes yet.</p>}
      <ul className="divide-y divide-slate-100">
        {entries.map((e) => (
          <ActivityRow key={e.id} entry={e} showSpace={!spaceKey} />
        ))}
      </ul>
      {feed.hasNextPage && (
        <button
          type="button"
          onClick={() => feed.fetchNextPage()}
          disabled={feed.isFetchingNextPage}
          className="block w-full border-t border-slate-200 px-4 py-2 text-left text-sm text-brand-700 hover:underline disabled:opacity-50"
        >
          {feed.isFetchingNextPage ? 'Loading…' : 'Show more'}
        </button>
      )}
    </section>
  )
}

function ActivityRow({ entry: e, showSpace }: { entry: ActivityEntry; showSpace: boolean }) {
  const Icon = icons[e.objectType] ?? FileText
  const who = e.actor?.displayName || 'ProWiki'
  return (
    <li className="flex items-start gap-3 px-4 py-2.5 text-sm">
      <Icon className="mt-0.5 size-4 shrink-0 text-slate-400" aria-hidden />
      <div className="min-w-0 flex-1">
        <p className="min-w-0">
          <span className="font-medium">{who}</span> {activityVerb(e.action)}{' '}
          {e.itemKey && <span className="font-mono text-xs text-slate-500">{e.itemKey} </span>}
          <Link to={e.link} className="font-medium text-brand-700 hover:underline">
            {e.title}
          </Link>
          {e.count > 1 && <span className="text-slate-500"> ({e.count} changes)</span>}
        </p>
        <p className="text-xs text-slate-500">
          {showSpace && `${e.spaceKey} · `}
          {e.detail && e.action !== 'comment.create' && `${e.detail} · `}
          <time dateTime={e.at} title={new Date(e.at).toLocaleString()}>
            {timeAgo(e.at)}
          </time>
        </p>
      </div>
    </li>
  )
}
