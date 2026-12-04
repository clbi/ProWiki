import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { ErrorText } from '../components/ui'
import { api, type NotificationSettings as Settings } from '../lib/api'

const modes: { value: Settings['email']; label: string; help: string }[] = [
  { value: 'instant', label: 'Each notification', help: 'An email a minute after something happens, unless you already read it in ProWiki.' },
  { value: 'daily', label: 'Daily digest', help: 'One email a day with everything you have not read.' },
  { value: 'off', label: 'No email', help: 'Only the bell in ProWiki.' },
]

export function NotificationSettings() {
  const qc = useQueryClient()
  const settings = useQuery({ queryKey: ['notification-settings'], queryFn: () => api<Settings>('/me/notification-settings') })
  const save = useMutation({
    mutationFn: (email: Settings['email']) => api<Settings>('/me/notification-settings', { method: 'PUT', body: JSON.stringify({ email }) }),
    onSuccess: (s) => qc.setQueryData(['notification-settings'], s),
  })
  // Show the choice at once, before the save finishes.
  const current = save.isPending ? save.variables : settings.data?.email
  if (!settings.data) return null
  return (
    <div className="mx-auto max-w-2xl">
      <h1 className="text-2xl font-semibold tracking-tight">Notifications</h1>
      <p className="mt-1 text-sm text-slate-600">
        You are notified about items you watch: items you created, are assigned to or commented on, and items you chose to watch. You are also notified when someone
        @mentions you.
      </p>
      <fieldset className="mt-6 space-y-2">
        <legend className="mb-2 text-sm font-semibold">Email</legend>
        {!settings.data.emailEnabled && (
          <p className="mb-2 rounded-md bg-amber-50 px-3 py-2 text-sm text-amber-900">Email is not set up on this server yet, so notifications only show in ProWiki.</p>
        )}
        {modes.map((m) => (
          <label
            key={m.value}
            className={clsx(
              'flex cursor-pointer gap-3 rounded-lg border bg-white p-3',
              current === m.value ? 'border-brand-500 ring-2 ring-brand-100' : 'border-slate-200',
            )}
          >
            <input type="radio" name="email" className="mt-1" checked={current === m.value} onChange={() => save.mutate(m.value)} />
            <span>
              <span className="block text-sm font-medium">{m.label}</span>
              <span className="block text-xs text-slate-500">{m.help}</span>
            </span>
          </label>
        ))}
      </fieldset>
      <ErrorText error={save.error} />
    </div>
  )
}
