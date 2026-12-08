import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { AlarmClock, AtSign, Bell, CircleArrowRight, DatabaseBackup, Pencil, MessageSquare, Settings, ShieldAlert, UserCheck } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { api, type AppNotification, type NotificationKind } from '../lib/api'
import { splitLink } from '../lib/security'

const inboxQuery = {
  queryKey: ['notifications'],
  queryFn: () => api<{ notifications: AppNotification[]; unread: number }>('/notifications?limit=20'),
  refetchInterval: 30_000,
}

const kindIcon: Record<NotificationKind, typeof Bell> = {
  assigned: UserCheck,
  comment: MessageSquare,
  status: CircleArrowRight,
  mention: AtSign,
  created: Bell,
  updated: Pencil,
  reminder: AlarmClock,
  security: ShieldAlert,
  backup: DatabaseBackup,
}

function timeAgo(iso: string) {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000)
  if (s < 60) return 'just now'
  if (s < 3600) return `${Math.floor(s / 60)} min ago`
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`
  return new Date(iso).toLocaleDateString()
}

/** Bell in the header with the unread count and the newest notifications. */
export function NotificationBell() {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const inbox = useQuery(inboxQuery)
  const [open, setOpen] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const read = useMutation({
    mutationFn: (body: { ids?: string[]; all?: boolean }) => api('/notifications/read', { method: 'POST', body: JSON.stringify(body) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['notifications'] }),
  })

  useEffect(() => {
    if (!open) return
    const close = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false)
    const esc = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false)
    document.addEventListener('mousedown', close)
    document.addEventListener('keydown', esc)
    return () => {
      document.removeEventListener('mousedown', close)
      document.removeEventListener('keydown', esc)
    }
  }, [open])

  const unread = inbox.data?.unread ?? 0
  return (
    <div className="relative" ref={box}>
      <button
        type="button"
        aria-label={unread ? `Notifications, ${unread} unread` : 'Notifications'}
        aria-expanded={open}
        className="relative rounded-md p-2 text-slate-500 hover:bg-slate-100"
        onClick={() => setOpen(!open)}
      >
        <Bell className="size-4" aria-hidden />
        {unread > 0 && (
          <span className="absolute -top-0.5 -right-0.5 flex min-w-4 items-center justify-center rounded-full bg-red-600 px-1 text-[10px] leading-4 font-semibold text-white">
            {unread > 99 ? '99+' : unread}
          </span>
        )}
      </button>
      {open && (
        <div className="fixed inset-x-2 top-14 z-30 overflow-hidden sm:absolute sm:inset-x-auto sm:top-full sm:right-0 sm:mt-1 sm:w-96 rounded-lg border border-slate-200 bg-white shadow-lg" role="dialog" aria-label="Notifications">
          <div className="flex items-center justify-between border-b border-slate-100 px-3 py-2">
            <span className="text-sm font-semibold">Notifications</span>
            <span className="flex items-center gap-2">
              {unread > 0 && (
                <button type="button" className="text-xs text-brand-700 hover:underline" onClick={() => read.mutate({ all: true })}>
                  Mark all read
                </button>
              )}
              <Link to="/settings/notifications" title="Notification settings" className="text-slate-400 hover:text-slate-600" onClick={() => setOpen(false)}>
                <Settings className="size-4" aria-hidden />
                <span className="sr-only">Notification settings</span>
              </Link>
            </span>
          </div>
          <ul className="max-h-[28rem] divide-y divide-slate-100 overflow-auto">
            {inbox.data?.notifications.map((n) => {
              const Icon = kindIcon[n.kind] ?? Bell
              return (
                <li key={n.id}>
                  <button
                    type="button"
                    className={clsx('flex w-full gap-3 px-3 py-2.5 text-left hover:bg-slate-50', !n.readAt && 'bg-brand-50/40')}
                    onClick={() => {
                      if (!n.readAt) read.mutate({ ids: [n.id] })
                      setOpen(false)
                      if (n.link) navigate(splitLink(n.link))
                    }}
                  >
                    <Icon className={clsx('mt-0.5 size-4 shrink-0', n.readAt ? 'text-slate-400' : 'text-brand-600')} aria-hidden />
                    <span className="min-w-0 flex-1">
                      <span className={clsx('block truncate text-sm', !n.readAt && 'font-semibold')}>{n.title}</span>
                      <span className="line-clamp-2 block text-xs text-slate-600">{n.body}</span>
                      <span className="text-xs text-slate-400">{timeAgo(n.createdAt)}</span>
                    </span>
                    {!n.readAt && <span className="mt-1.5 size-2 shrink-0 rounded-full bg-brand-600" aria-label="Unread" />}
                  </button>
                </li>
              )
            })}
            {inbox.data && inbox.data.notifications.length === 0 && (
              <li className="px-3 py-6 text-center text-sm text-slate-500">Nothing yet. You get notified about items you watch, are assigned or mentioned in.</li>
            )}
          </ul>
        </div>
      )}
    </div>
  )
}
