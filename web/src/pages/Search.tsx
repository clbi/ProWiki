import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { useState } from 'react'
import { ResultIcon, ResultMeta, Snippet } from '../components/SearchBits'
import { Button, Input, Select } from '../components/ui'
import type { SearchKind } from '../lib/api'
import { resultTarget, searchQuery } from '../lib/search'
import { spacesQuery } from '../lib/spaces'

const kinds: [SearchKind | undefined, string][] = [
  [undefined, 'All'],
  ['page', 'Pages'],
  ['item', 'Items'],
  ['comment', 'Comments'],
]

/** Full search page: /search?q=&kind=&space= */
export function SearchPage({ q, kind, space }: { q: string; kind?: SearchKind; space?: string }) {
  const navigate = useNavigate()
  const spaces = useQuery(spacesQuery)
  const results = useQuery(searchQuery(q, { kind, space, limit: 50 }))
  const [text, setText] = useState(q)
  const go = (s: { q?: string; kind?: SearchKind; space?: string }) =>
    navigate({ to: '/search', search: { q: s.q ?? q, kind: 'kind' in s ? s.kind : kind, space: ('space' in s ? s.space : space) || undefined } })

  return (
    <div className="mx-auto max-w-4xl">
      <h1 className="text-2xl font-semibold tracking-tight">Search</h1>
      <form
        className="mt-4 flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          go({ q: text.trim() })
        }}
      >
        <Input aria-label="Search text" className="flex-1" value={text} onChange={(e) => setText(e.target.value)} placeholder="Words to find" />
        <Select aria-label="Space" value={space ?? ''} onChange={(e) => go({ space: e.target.value })} className="w-56">
          <option value="">All spaces</option>
          {spaces.data?.spaces.map((s) => (
            <option key={s.key} value={s.key}>
              {s.name}
            </option>
          ))}
        </Select>
        <Button type="submit">Search</Button>
      </form>
      <div role="tablist" className="mt-4 mb-4 flex gap-4 border-b border-slate-200 text-sm">
        {kinds.map(([k, label]) => (
          <button
            key={label}
            role="tab"
            aria-selected={kind === k}
            className={clsx('-mb-px border-b-2 pb-2', kind === k ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => go({ kind: k })}
          >
            {label}
          </button>
        ))}
      </div>
      {!q.trim() ? (
        <p className="text-sm text-slate-500">Type words to search pages, items and comments. Every word matches the start of a word, so “pay sw” finds “Pay with Swish”.</p>
      ) : results.data && results.data.results.length === 0 ? (
        <p className="text-sm text-slate-500">No matches for “{q}”.</p>
      ) : (
        <ol className="space-y-2">
          {results.data?.results.map((r) => (
            <li key={r.kind + r.id}>
              <Link {...resultTarget(r)} className="block rounded-lg border border-slate-200 bg-white p-3 hover:border-brand-300 hover:shadow-sm">
                <div className="flex items-center gap-2 font-medium text-slate-900">
                  <ResultIcon r={r} />
                  <span className="truncate">{r.title}</span>
                  <span className="ml-auto shrink-0 text-xs font-normal text-slate-400">{new Date(r.updatedAt).toLocaleDateString()}</span>
                </div>
                {r.snippet && (
                  <p className="mt-1 pl-6 text-sm text-slate-600">
                    <Snippet text={r.snippet} />
                  </p>
                )}
                <div className="mt-1 pl-6">
                  <ResultMeta r={r} />
                </div>
              </Link>
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}
