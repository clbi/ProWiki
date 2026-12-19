import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { FileText, MessageSquare, Search } from 'lucide-react'
import { useEffect, useId, useRef, useState } from 'react'
import type { SearchResult } from '../lib/api'
import { resultTarget, searchQuery, snippetParts } from '../lib/search'
import { StatusPill, TypeIcon } from './ItemBits'

export function Snippet({ text }: { text: string }) {
  return (
    <>
      {snippetParts(text).map((p, i) =>
        p.mark ? (
          <mark key={i} className="rounded-sm bg-amber-100 px-0.5 text-slate-900">
            {p.text}
          </mark>
        ) : (
          <span key={i}>{p.text}</span>
        ),
      )}
    </>
  )
}

export function ResultIcon({ r }: { r: SearchResult }) {
  if (r.kind === 'item') return <TypeIcon color={r.typeColor ?? 'slate'} name={r.typeName ?? ''} />
  if (r.kind === 'comment') return <MessageSquare className="size-4 shrink-0 text-slate-400" aria-hidden />
  return <FileText className="size-4 shrink-0 text-slate-400" aria-hidden />
}

/** One line of context under a result's title. */
export function ResultMeta({ r }: { r: SearchResult }) {
  return (
    <span className="flex min-w-0 items-center gap-2 text-xs text-slate-500">
      <span className="shrink-0">{r.spaceName}</span>
      {r.itemKey && <span className="font-mono">{r.itemKey}</span>}
      {r.kind === 'comment' && <span>Comment{r.author ? ` by ${r.author}` : ''}</span>}
      {r.kind === 'item' && r.statusName && r.statusCategory && <StatusPill name={r.statusName} category={r.statusCategory} />}
    </span>
  )
}

function useDebounced<T>(value: T, ms: number) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

/**
 * Quick search in the header: results while typing, arrow keys to choose,
 * Enter to open, Enter with nothing chosen for the full search page.
 * "/" or Ctrl/Cmd+K focuses it from anywhere.
 */
export function QuickSearch() {
  const navigate = useNavigate()
  const [text, setText] = useState('')
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const input = useRef<HTMLInputElement>(null)
  const q = useDebounced(text, 150)
  const results = useQuery(searchQuery(q, { limit: 8 }))
  const list = q.trim() ? (results.data?.results ?? []) : []
  const id = useId()

  useEffect(() => {
    function onKey(e: KeyboardEvent) {
      const typing = e.target instanceof HTMLElement && (e.target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target.tagName))
      if ((e.key === 'k' && (e.metaKey || e.ctrlKey)) || (e.key === '/' && !typing)) {
        e.preventDefault()
        input.current?.focus()
        input.current?.select()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  function go(r: SearchResult) {
    setOpen(false)
    setText('')
    input.current?.blur()
    navigate(resultTarget(r))
  }
  function all() {
    if (!text.trim()) return
    setOpen(false)
    input.current?.blur()
    navigate({ to: '/search', search: { q: text.trim() } })
  }

  const showList = open && text.trim().length > 0
  return (
    <div className="relative w-full max-w-md">
      <label>
        <span className="sr-only">Search</span>
        <Search className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-slate-400" aria-hidden />
        <input
          ref={input}
          type="search"
          role="combobox"
          aria-expanded={showList}
          aria-controls={id}
          aria-activedescendant={active >= 0 ? `${id}-${active}` : undefined}
          placeholder="Search pages, items, comments…  ( / )"
          value={text}
          onChange={(e) => {
            setText(e.target.value)
            setOpen(true)
            setActive(-1)
          }}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowDown') {
              e.preventDefault()
              setActive((a) => Math.min(a + 1, list.length - 1))
            } else if (e.key === 'ArrowUp') {
              e.preventDefault()
              setActive((a) => Math.max(a - 1, -1))
            } else if (e.key === 'Enter') {
              e.preventDefault()
              if (active >= 0 && list[active]) go(list[active])
              else all()
            } else if (e.key === 'Escape') {
              setOpen(false)
              input.current?.blur()
            }
          }}
          className="w-full rounded-xl border border-slate-200 bg-white py-2 pr-3 pl-9 shadow-sm text-sm outline-none focus:border-brand-500 focus:bg-white focus:ring-2 focus:ring-brand-100"
        />
      </label>
      {showList && (
        <div className="absolute top-full right-0 left-0 z-30 mt-1 overflow-hidden rounded-lg border border-slate-200 bg-white shadow-lg">
          <ul id={id} role="listbox" aria-label="Search results" className="max-h-[28rem] overflow-auto py-1">
            {list.map((r, i) => (
              <li
                key={r.kind + r.id}
                id={`${id}-${i}`}
                role="option"
                aria-selected={i === active}
                className={clsx('cursor-pointer px-3 py-2', i === active ? 'bg-brand-50' : 'hover:bg-slate-50')}
                onMouseDown={(e) => e.preventDefault()}
                onMouseEnter={() => setActive(i)}
                onClick={() => go(r)}
              >
                <div className="flex items-center gap-2 text-sm font-medium text-slate-900">
                  <ResultIcon r={r} />
                  <span className="truncate">{r.title}</span>
                </div>
                {r.snippet && (
                  <p className="mt-0.5 line-clamp-2 pl-6 text-xs text-slate-600">
                    <Snippet text={r.snippet} />
                  </p>
                )}
                <div className="mt-0.5 pl-6">
                  <ResultMeta r={r} />
                </div>
              </li>
            ))}
            {q.trim() && results.data && list.length === 0 && <li className="px-3 py-2 text-sm text-slate-500">No matches.</li>}
          </ul>
          <button
            type="button"
            className="block w-full border-t border-slate-100 px-3 py-2 text-left text-xs text-brand-700 hover:bg-slate-50"
            onMouseDown={(e) => e.preventDefault()}
            onClick={all}
          >
            Show all results for “{text.trim()}” ↵
          </button>
        </div>
      )}
    </div>
  )
}
