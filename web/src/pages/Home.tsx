import { useQuery } from '@tanstack/react-query'
import { api, type Meta, type PendingApproval } from '../lib/api'

export function Home() {
  const meta = useQuery({ queryKey: ['meta'], queryFn: () => api<Meta>('/meta') })
  const approvals = useQuery({ queryKey: ['approvals'], queryFn: () => api<{ approvals?: PendingApproval[] }>('/approvals') })
  const pending = approvals.data?.approvals ?? []

  return (
    <div className="mx-auto max-w-3xl">
      <h1 className="text-2xl font-semibold tracking-tight">Welcome to ProWiki</h1>
      <p className="mt-2 text-slate-600">
        Pages, work items, risks and controls in one place. Spaces, boards and registers arrive in the next
        milestones.
      </p>
      {pending.length > 0 && (
        <section className="mt-8 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm" aria-label="Waiting for your approval">
          <h2 className="font-medium">Waiting for your approval</h2>
          <ul className="mt-2 space-y-1">
            {pending.map((a) => (
              <li key={a.pageId} className="flex flex-wrap gap-x-2">
                <a href={`/spaces/${a.spaceKey}/pages/${a.pageId}`} className="font-medium text-brand-700 hover:underline">
                  {a.title}
                </a>
                <span className="text-slate-600">
                  {a.spaceKey} · changes by {a.authorName || 'someone'} · {new Date(a.submittedAt).toLocaleDateString()}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <div className="mt-8 rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <div className="font-medium">Server</div>
        <div className="mt-1 text-slate-600" data-testid="server-status">
          {meta.isPending && 'Connecting…'}
          {meta.isError && 'Server unreachable'}
          {meta.data && `${meta.data.name} ${meta.data.version}`}
        </div>
      </div>
    </div>
  )
}
