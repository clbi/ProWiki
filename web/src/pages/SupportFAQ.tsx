import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { BookOpen, Search } from 'lucide-react'
import { useState } from 'react'
import { Input } from '../components/ui'
import { searchQuery, snippetParts } from '../lib/search'

/** The FAQ of a support space: pages labeled faq, searchable. */
export function SupportFAQ({ spaceKey }: { spaceKey: string }) {
  const [q, setQ] = useState('')
  const res = useQuery(searchQuery(q, { kind: 'page', space: spaceKey, label: 'faq', limit: 100 }))
  const list = res.data?.results ?? []
  return (
    <div className="mx-auto max-w-3xl">
      <h1 className="flex items-center gap-2 text-2xl font-semibold tracking-tight">
        <BookOpen className="size-6" aria-hidden /> FAQ
      </h1>
      <p className="mt-1 text-sm text-slate-600">
        Answers to common questions. They show up next to tickets, and AI uses them to draft replies. An article is any page in this space with the label faq;
        on an answered ticket, Save as FAQ makes one.
      </p>
      <label className="relative mt-4 block">
        <span className="sr-only">Search the FAQ</span>
        <Search className="pointer-events-none absolute top-2.5 left-3 size-4 text-slate-400" aria-hidden />
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search the FAQ" className="w-full pl-9" />
      </label>
      <ul className="mt-4 divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white">
        {list.map((r) => (
          <li key={r.id} className="px-4 py-3">
            <Link to="/spaces/$key/pages/$pageId" params={{ key: spaceKey, pageId: r.pageId ?? r.id }} className="font-medium text-brand-700 hover:underline">
              {r.title}
            </Link>
            {r.snippet && (
              <p className="mt-0.5 line-clamp-2 text-sm text-slate-600">
                {snippetParts(r.snippet).map((p, i) => (p.mark ? <mark key={i}>{p.text}</mark> : <span key={i}>{p.text}</span>))}
              </p>
            )}
          </li>
        ))}
        {res.isSuccess && list.length === 0 && <li className="px-4 py-3 text-sm text-slate-500">{q ? 'No article matches.' : 'No FAQ articles yet.'}</li>}
      </ul>
    </div>
  )
}
