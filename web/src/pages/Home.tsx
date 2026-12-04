import { useQuery } from '@tanstack/react-query'
import { api, type Meta } from '../lib/api'

export function Home() {
  const meta = useQuery({ queryKey: ['meta'], queryFn: () => api<Meta>('/meta') })

  return (
    <div className="mx-auto max-w-3xl">
      <h1 className="text-2xl font-semibold tracking-tight">Welcome to ProWiki</h1>
      <p className="mt-2 text-slate-600">
        Pages, work items, risks and controls in one place. Spaces, boards and registers arrive in the next
        milestones.
      </p>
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
