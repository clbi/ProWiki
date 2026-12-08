import { useQuery } from '@tanstack/react-query'
import { ErrorText } from '../components/ui'
import { api } from '../lib/api'
import type { ScheduledTask } from '../lib/api.gen'
import { interval } from '../lib/durations'

function when(t?: string) {
  return t ? new Date(t).toLocaleString() : 'never'
}

/** Superadmin view of the periodic background work and how its last runs went. */
export function ScheduledTasks() {
  const tasks = useQuery({
    queryKey: ['scheduled-tasks'],
    queryFn: () => api<{ tasks: ScheduledTask[] }>('/admin/scheduled-tasks'),
    refetchInterval: 30_000,
  })
  const list = tasks.data?.tasks
  return (
    <section className="mt-8 rounded-lg border border-slate-200 bg-white p-5">
      <h2 className="text-lg font-semibold">Background tasks</h2>
      <p className="mt-1 text-sm text-slate-600">
        Work the server does on its own. With several servers, each task runs on one of them at a time, except those marked as running on every server.
      </p>
      {tasks.error && <ErrorText error={tasks.error} />}
      {list && list.length === 0 && <p className="mt-3 text-sm text-slate-500">No background tasks run on this server.</p>}
      {list && list.length > 0 && (
        <table className="mt-3 w-full text-sm">
          <thead className="text-left text-slate-500">
            <tr>
              <th className="py-1 font-medium">Task</th>
              <th className="py-1 font-medium">How often</th>
              <th className="py-1 font-medium">Last finished</th>
              <th className="py-1 font-medium">Result</th>
            </tr>
          </thead>
          <tbody>
            {list.map((t) => (
              <tr key={t.name} className="border-t border-slate-100 align-top">
                <td className="py-1.5">
                  {t.name}
                  {t.local && <span className="ml-1 text-xs text-slate-500">(every server)</span>}
                </td>
                <td className="py-1.5 text-slate-600">{interval(t.every)}</td>
                <td className="py-1.5 text-slate-600">{t.running ? 'running now' : when(t.finishedAt)}</td>
                <td className="py-1.5">
                  {t.lastError ? (
                    <span className="text-red-700" title={t.lastError}>
                      Failed: {t.lastError}
                    </span>
                  ) : t.runs > 0 ? (
                    <span className="text-emerald-700">OK</span>
                  ) : (
                    <span className="text-slate-500">Not run yet</span>
                  )}
                  {t.failures > 0 && <span className="ml-1 text-xs text-slate-500">({t.failures} failed of {t.runs})</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  )
}
