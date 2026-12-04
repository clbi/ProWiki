import { Link, Outlet } from '@tanstack/react-router'
import {
  BookOpen,
  CalendarSync,
  KanbanSquare,
  Lightbulb,
  type LucideIcon,
  Search,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-react'

type NavItem = { label: string; icon: LucideIcon; to?: string }

const nav: NavItem[] = [
  { label: 'Home', icon: BookOpen, to: '/' },
  { label: 'Ideas', icon: Lightbulb },
  { label: 'Boards', icon: KanbanSquare },
  { label: 'Risks', icon: ShieldAlert },
  { label: 'Controls', icon: ShieldCheck },
  { label: 'Annual wheel', icon: CalendarSync },
]

export function Layout() {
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
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center gap-4 border-b border-slate-200 bg-white px-6">
          <label className="relative w-full max-w-md">
            <span className="sr-only">Search</span>
            <Search className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-slate-400" aria-hidden />
            <input
              type="search"
              placeholder="Search pages, items, risks…"
              className="w-full rounded-md border border-slate-200 bg-slate-50 py-1.5 pr-3 pl-9 text-sm outline-none focus:border-brand-500 focus:bg-white focus:ring-2 focus:ring-brand-100"
            />
          </label>
        </header>
        <main className="flex-1 overflow-auto p-8">
          <Outlet />
        </main>
      </div>
    </div>
  )
}
