import { useQueryClient } from '@tanstack/react-query'
import { Link, Outlet } from '@tanstack/react-router'
import {
  BookOpen,
  CalendarSync,
  Import,
  ChartGantt,
  Home,
  KanbanSquare,
  KeyRound,
  Lightbulb,
  LogOut,
  type LucideIcon,
  ShieldAlert,
  ShieldCheck,
  Settings2,
  Siren,
  Sparkles,
  Users,
} from 'lucide-react'
import { request } from '../lib/api'
import { Assistant } from './Assistant'
import { NotificationBell } from './Notifications'
import { QuickSearch } from './SearchBits'
import { useMe } from '../lib/session'

type NavItem = { label: string; icon: LucideIcon; to?: string; superadmin?: boolean }

const adminNav: NavItem[] = [
  { label: 'Users', icon: Users, to: '/settings/users' },
  { label: 'System settings', icon: Settings2, to: '/settings/system', superadmin: true },
  { label: 'AI settings', icon: Sparkles, to: '/settings/ai', superadmin: true },
  { label: 'Import', icon: Import, to: '/settings/import' },
]

const nav: NavItem[] = [
  { label: 'Home', icon: Home, to: '/' },
  { label: 'Spaces', icon: BookOpen, to: '/spaces' },
  { label: 'Ideas', icon: Lightbulb, to: '/ideas' },
  { label: 'Boards', icon: KanbanSquare },
  { label: 'Timeline', icon: ChartGantt, to: '/timeline' },
  { label: 'Risks', icon: ShieldAlert, to: '/risks' },
  { label: 'Controls', icon: ShieldCheck, to: '/controls' },
  { label: 'Annual wheel', icon: CalendarSync, to: '/wheel' },
]

export function Layout() {
  const me = useMe()
  const qc = useQueryClient()

  async function signOut() {
    await request('/auth/logout', { method: 'POST' })
    qc.clear()
    window.location.href = '/login'
  }

  return (
    <div className="flex h-full">
      <aside className="flex w-60 shrink-0 flex-col border-r border-slate-200 bg-white">
        <div className="flex h-14 items-center gap-2 px-4 font-semibold">
          <img src="/favicon.svg" alt="" className="size-7" />
          ProWiki
        </div>
        <nav className="flex-1 space-y-0.5 px-2 py-2" aria-label="Main">
          {nav.map(({ label, icon: Icon, to }) =>
            to ? (
              <Link
                key={label}
                to={to}
                className="flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm text-slate-700 hover:bg-slate-100"
                activeOptions={{ exact: to === '/' }}
                activeProps={{ className: 'bg-brand-50 text-brand-700 font-medium' }}
              >
                <Icon className="size-4" aria-hidden />
                {label}
              </Link>
            ) : (
              <span
                key={label}
                title="Coming soon"
                className="flex cursor-not-allowed items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm text-slate-400"
              >
                <Icon className="size-4" aria-hidden />
                {label}
              </span>
            ),
          )}
        </nav>
        {me.user.globalRole !== 'guest' && (
          <div className="px-2 pb-2">
            <Link
              to="/report"
              className="flex items-center gap-2.5 rounded-md border border-red-200 bg-red-50 px-2.5 py-1.5 text-sm font-medium text-red-700 hover:bg-red-100"
              activeProps={{ className: 'ring-2 ring-red-200' }}
              title="Report a security incident or another problem"
            >
              <Siren className="size-4" aria-hidden />
              Report an incident
            </Link>
          </div>
        )}
        {(me.user.globalRole === 'admin' || me.user.globalRole === 'superadmin') && (
          <nav className="space-y-0.5 border-t border-slate-200 px-2 py-2" aria-label="Administration">
            <p className="px-2.5 py-1 text-xs font-medium uppercase tracking-wide text-slate-400">Administration</p>
            {adminNav.filter((n) => !n.superadmin || me.user.globalRole === 'superadmin').map(({ label, icon: Icon, to }) => (
              <Link
                key={label}
                to={to}
                className="flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm text-slate-700 hover:bg-slate-100"
                activeProps={{ className: 'bg-brand-50 text-brand-700 font-medium' }}
              >
                <Icon className="size-4" aria-hidden />
                {label}
              </Link>
            ))}
          </nav>
        )}
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center gap-4 border-b border-slate-200 bg-white px-6">
          <QuickSearch />
          <div className="ml-auto flex items-center gap-1 text-sm">
            <NotificationBell />
            <Link to="/settings/account" title="Account" className="mr-2 rounded-md px-2 py-1 text-slate-700 hover:bg-slate-100" data-testid="current-user">
              {me.user.displayName}
            </Link>
            <Link to="/settings/tokens" title="API tokens" className="rounded-md p-2 text-slate-500 hover:bg-slate-100">
              <KeyRound className="size-4" aria-hidden />
              <span className="sr-only">API tokens</span>
            </Link>
            <button onClick={signOut} title="Sign out" className="rounded-md p-2 text-slate-500 hover:bg-slate-100">
              <LogOut className="size-4" aria-hidden />
              <span className="sr-only">Sign out</span>
            </button>
          </div>
        </header>
        <main className="flex-1 overflow-auto p-8">
          <Outlet />
        </main>
        <Assistant />
      </div>
    </div>
  )
}
