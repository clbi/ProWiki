import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, Outlet, useRouterState } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { AppLogo } from './AppLogo'
import {
  BookOpen,
  CalendarSync,
  Import,
  ChartGantt,
  Handshake,
  Home,
  KanbanSquare,
  KeyRound,
  LogOut,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  X,
  type LucideIcon,
  ShieldAlert,
  ShieldCheck,
  Settings2,
  Siren,
  Sparkles,
  Users,
} from 'lucide-react'
import clsx from 'clsx'
import { request } from '../lib/api'
import { Assistant } from './Assistant'
import { NotificationBell } from './Notifications'
import { ThemeToggle } from './ThemeToggle'
import { QuickSearch } from './SearchBits'
import { useMe } from '../lib/session'
import { spacesQuery } from '../lib/spaces'

type NavItem = { label: string; icon: LucideIcon; to?: string; superadmin?: boolean }

const adminNav: NavItem[] = [
  { label: 'Users', icon: Users, to: '/settings/users' },
  { label: 'Access', icon: KeyRound, to: '/settings/access' },
  { label: 'System settings', icon: Settings2, to: '/settings/system', superadmin: true },
  { label: 'AI settings', icon: Sparkles, to: '/settings/ai', superadmin: true },
  { label: 'Security', icon: ShieldAlert, to: '/settings/security', superadmin: true },
  { label: 'Import', icon: Import, to: '/settings/import' },
]

const nav: NavItem[] = [
  { label: 'Home', icon: Home, to: '/' },
  { label: 'Spaces', icon: BookOpen, to: '/spaces' },
  { label: 'Boards', icon: KanbanSquare },
  { label: 'Timeline', icon: ChartGantt, to: '/timeline' },
  { label: 'Risks', icon: ShieldAlert, to: '/risks' },
  { label: 'Controls', icon: ShieldCheck, to: '/controls' },
  { label: 'Annual wheel', icon: CalendarSync, to: '/wheel' },
]

export function Layout() {
  const me = useMe()
  // CRM spaces get their own entries under Sales.
  const crmSpaces = useQuery({ ...spacesQuery, select: (r) => r.spaces.filter((s) => s.type === 'crm') }).data ?? []
  const qc = useQueryClient()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  // The mobile drawer remembers the path it was opened on, so it closes when the user navigates.
  const [navOpenAt, setNavOpenAt] = useState<string | null>(null)
  const navOpen = navOpenAt === pathname
  const setNavOpen = (open: boolean) => setNavOpenAt(open ? pathname : null)

  // Inside a space the space has its own menu, so the main menu folds to an
  // icon rail unless the user pinned it open or closed (remembered per browser).
  const [pinned, setPinned] = useState<boolean | null>(readPinned)
  const compact = pinned ?? /^\/spaces\/[^/]+/.test(pathname)
  const toggleCompact = () => {
    const next = !compact
    setPinned(next)
    try {
      localStorage.setItem(compactKey, String(next))
    } catch {
      // Not remembered; the choice still holds for this visit.
    }
  }
  // Labels hide on wide screens only; the mobile drawer always shows them.
  const labelClass = compact ? 'lg:sr-only' : ''
  const item = clsx('flex items-center gap-2.5 rounded-xl py-2 text-sm', compact ? 'px-3 lg:justify-center lg:px-0' : 'px-3')

  useEffect(() => {
    if (!navOpen) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setNavOpenAt(null)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [navOpen])

  async function signOut() {
    await request('/auth/logout', { method: 'POST' })
    qc.clear()
    window.location.href = '/login'
  }

  return (
    <div className="flex h-full">
      {navOpen && (
        <div className="fixed inset-0 z-30 bg-slate-900/40 lg:hidden" onClick={() => setNavOpen(false)} aria-hidden />
      )}
      <aside
        id="main-nav"
        className={clsx(
          'glass fixed inset-y-0 left-0 z-40 flex w-64 shrink-0 flex-col overflow-y-auto border-r border-slate-200 bg-white transition-transform lg:static lg:z-auto lg:m-3 lg:mr-0 lg:translate-x-0 lg:rounded-2xl lg:border lg:shadow-sm lg:transition-[width]',
          compact ? 'lg:w-[4.25rem]' : 'lg:w-60',
          navOpen ? 'translate-x-0 shadow-xl' : '-translate-x-full',
        )}
      >
        <div className={clsx('flex h-16 shrink-0 items-center gap-2 font-display text-lg font-semibold', compact ? 'px-4 lg:justify-center lg:px-0' : 'px-4')}>
          <AppLogo nameClassName={labelClass} />
          <button
            onClick={() => setNavOpen(false)}
            className="ml-auto rounded-md p-2 text-slate-500 hover:bg-slate-100 lg:hidden"
            title="Close menu"
          >
            <X className="size-5" aria-hidden />
            <span className="sr-only">Close menu</span>
          </button>
        </div>
        <nav className="flex-1 space-y-0.5 px-2 py-2" aria-label="Main">
          {nav.map(({ label, icon: Icon, to }) =>
            to ? (
              <Link
                key={label}
                to={to}
                title={compact ? label : undefined}
                className={clsx(item, 'text-slate-700 hover:bg-slate-100')}
                activeOptions={{ exact: to === '/' }}
                activeProps={{ className: 'bg-brand-600 text-white! font-medium shadow-md hover:bg-brand-600!' }}
              >
                <Icon className="size-4 shrink-0" aria-hidden />
                <span className={labelClass}>{label}</span>
              </Link>
            ) : (
              <span
                key={label}
                title={compact ? `${label} (coming soon)` : 'Coming soon'}
                className={clsx(item, 'cursor-not-allowed text-slate-400')}
              >
                <Icon className="size-4 shrink-0" aria-hidden />
                <span className={labelClass}>{label}</span>
              </span>
            ),
          )}
        </nav>
        {crmSpaces.length > 0 && (
          <nav className="space-y-0.5 border-t border-slate-200 px-2 py-2" aria-label="Sales">
            {crmSpaces.map((s) => (
              <Link
                key={s.key}
                to="/spaces/$key/crm"
                params={{ key: s.key }}
                title={compact ? s.name : undefined}
                className={clsx(item, 'text-slate-700 hover:bg-teal-50')}
                activeProps={{ className: 'bg-teal-50 text-teal-800 font-medium' }}
              >
                <Handshake className="size-4 shrink-0" aria-hidden />
                <span className={clsx('truncate', labelClass)}>{s.name}</span>
              </Link>
            ))}
          </nav>
        )}
        {me.user.globalRole !== 'guest' && (
          <div className="px-2 pb-2">
            <Link
              to="/report"
              className={clsx(item, 'border border-red-200 bg-red-50 font-medium text-red-700 hover:bg-red-100')}
              activeProps={{ className: 'ring-2 ring-red-200' }}
              title="Report a security incident or another problem"
            >
              <Siren className="size-4 shrink-0" aria-hidden />
              <span className={labelClass}>Report an incident</span>
            </Link>
          </div>
        )}
        {(me.user.globalRole === 'admin' || me.user.globalRole === 'superadmin') && (
          <nav className="space-y-0.5 border-t border-slate-200 px-2 py-2" aria-label="Administration">
            <p className={clsx('px-2.5 py-1 text-xs font-medium uppercase tracking-wide text-slate-400', labelClass)}>Administration</p>
            {adminNav.filter((n) => !n.superadmin || me.user.globalRole === 'superadmin').map(({ label, icon: Icon, to }) => (
              <Link
                key={label}
                to={to}
                title={compact ? label : undefined}
                className={clsx(item, 'text-slate-700 hover:bg-slate-100')}
                activeProps={{ className: 'bg-brand-600 text-white! font-medium shadow-md hover:bg-brand-600!' }}
              >
                <Icon className="size-4 shrink-0" aria-hidden />
                <span className={labelClass}>{label}</span>
              </Link>
            ))}
          </nav>
        )}
        <div className="hidden px-2 pb-2 lg:block">
          <button
            type="button"
            onClick={toggleCompact}
            title={compact ? 'Expand menu' : 'Collapse menu'}
            className={clsx(item, 'w-full text-slate-500 hover:bg-slate-100')}
          >
            {compact ? <PanelLeftOpen className="size-4 shrink-0" aria-hidden /> : <PanelLeftClose className="size-4 shrink-0" aria-hidden />}
            <span className={labelClass}>{compact ? 'Expand menu' : 'Collapse menu'}</span>
          </button>
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="glass flex h-16 shrink-0 items-center gap-2 border-b border-slate-200/70 bg-white/80 px-2 sm:gap-4 sm:px-6 lg:border-b-0 lg:bg-transparent">
          <button
            onClick={() => setNavOpen(true)}
            className="rounded-md p-2 text-slate-600 hover:bg-slate-100 lg:hidden"
            aria-controls="main-nav"
            aria-expanded={navOpen}
            title="Menu"
          >
            <Menu className="size-5" aria-hidden />
            <span className="sr-only">Open menu</span>
          </button>
          <QuickSearch />
          <div className="ml-auto flex shrink-0 items-center gap-1 text-sm">
            <ThemeToggle />
            <NotificationBell />
            <Link to="/settings/account" title="Account" className="rounded-md px-2 py-1 text-slate-700 hover:bg-slate-100 sm:mr-2" data-testid="current-user">
              <span className="hidden sm:inline">{me.user.displayName}</span>
              <span className="inline-flex size-7 items-center justify-center rounded-full bg-brand-100 text-xs font-semibold text-brand-700 sm:hidden" aria-label={me.user.displayName}>
                {initials(me.user.displayName)}
              </span>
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
        <main className="flex-1 overflow-auto p-4 sm:p-6 lg:p-8">
          <Outlet />
        </main>
        <Assistant />
      </div>
    </div>
  )
}

const compactKey = 'prowiki-compact-nav'

/** The user's pinned menu width: true = icons only, false = full, null = automatic. */
function readPinned(): boolean | null {
  try {
    const v = localStorage.getItem(compactKey)
    return v === 'true' ? true : v === 'false' ? false : null
  } catch {
    return null
  }
}

function initials(name: string) {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase() || '?'
}
