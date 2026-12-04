import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { Plus, X } from 'lucide-react'
import { useState } from 'react'
import type { ControlLinkKind, ControlStatus, Coverage, RequirementRef, SoASummary } from '../lib/api'
import { coverageLabels, coveragePercent, frameworksQuery, requirementSearchQuery, statusOf } from '../lib/controls'
import { searchQuery } from '../lib/search'
import { Input, Select } from './ui'

export function ControlStatusPill({ status }: { status: ControlStatus }) {
  const s = statusOf(status)
  return <span className={clsx('inline-block rounded px-1.5 py-0.5 text-xs font-medium whitespace-nowrap', s.className)}>{s.label}</span>
}

export function CoveragePill({ coverage }: { coverage: Coverage }) {
  const c = coverageLabels[coverage]
  return <span className={clsx('inline-block rounded px-1.5 py-0.5 text-xs font-medium whitespace-nowrap', c.className)}>{c.label}</span>
}

/** A stacked bar of covered, partial, gap and not applicable requirements. */
export function CoverageBar({ summary, className }: { summary: SoASummary; className?: string }) {
  const parts: [Coverage, number][] = [
    ['covered', summary.covered],
    ['partial', summary.partial],
    ['gap', summary.gap],
    ['not_applicable', summary.notApplicable],
  ]
  return (
    <div className={className}>
      <div
        className="flex h-2.5 overflow-hidden rounded-full bg-slate-100"
        role="img"
        aria-label={`${coveragePercent(summary)}% of applicable requirements covered`}
      >
        {parts.map(([k, n]) => n > 0 && <div key={k} className={coverageLabels[k].bar} style={{ width: `${(n / Math.max(1, summary.total)) * 100}%` }} />)}
      </div>
      <div className="mt-1.5 flex flex-wrap gap-x-3 gap-y-1 text-xs text-slate-600">
        {parts.map(([k, n]) => (
          <span key={k} className="flex items-center gap-1">
            <span className={clsx('size-2 rounded-full', coverageLabels[k].bar)} aria-hidden />
            {coverageLabels[k].label} {n}
          </span>
        ))}
      </div>
    </div>
  )
}

/** Picks framework requirements for a control. */
export function RequirementPicker({ value, onChange }: { value: RequirementRef[]; onChange: (v: RequirementRef[]) => void }) {
  const [q, setQ] = useState('')
  const [framework, setFramework] = useState('')
  const frameworks = useQuery(frameworksQuery)
  const results = useQuery(requirementSearchQuery(q, framework))
  const chosen = new Set(value.map((r) => r.id))
  return (
    <div>
      <ul className="mb-2 flex flex-wrap gap-1.5">
        {value.map((r) => (
          <li key={r.id} className="flex items-center gap-1 rounded-md border border-slate-200 bg-slate-50 py-0.5 pr-1 pl-2 text-xs" title={`${r.frameworkName}: ${r.title}`}>
            <span className="font-medium">{r.ref}</span>
            <span className="max-w-48 truncate text-slate-600">{r.title}</span>
            <button type="button" aria-label={`Remove ${r.ref}`} className="rounded p-0.5 text-slate-400 hover:text-slate-700" onClick={() => onChange(value.filter((x) => x.id !== r.id))}>
              <X className="size-3" aria-hidden />
            </button>
          </li>
        ))}
        {value.length === 0 && <li className="text-xs text-slate-500">No requirements mapped.</li>}
      </ul>
      {frameworks.data?.frameworks.length === 0 ? (
        <p className="text-xs text-slate-500">Install a framework under Controls → Frameworks to map requirements.</p>
      ) : (
        <div className="flex gap-2">
          <Select aria-label="Framework" value={framework} onChange={(e) => setFramework(e.target.value)} className="w-36 shrink-0 py-1 text-sm">
            <option value="">All frameworks</option>
            {frameworks.data?.frameworks.map((f) => (
              <option key={f.key} value={f.key}>
                {f.name}
              </option>
            ))}
          </Select>
          <Input aria-label="Find requirement" placeholder="Find by ref or title, e.g. A.5.15 or backup" value={q} onChange={(e) => setQ(e.target.value)} className="min-w-0 flex-1 py-1" />
        </div>
      )}
      {q.trim() && (
        <ul className="mt-1 max-h-56 overflow-y-auto rounded-md border border-slate-200 bg-white text-sm" aria-label="Matching requirements">
          {results.data?.length === 0 && <li className="px-2 py-1.5 text-slate-500">No match.</li>}
          {results.data?.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                disabled={chosen.has(r.id)}
                className="flex w-full items-baseline gap-2 px-2 py-1.5 text-left hover:bg-slate-50 disabled:opacity-50"
                onClick={() => onChange([...value, r])}
              >
                <span className="w-24 shrink-0 font-medium">{r.ref}</span>
                <span className="flex-1">{r.title}</span>
                <span className="shrink-0 text-xs text-slate-500">{r.frameworkName}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

const linkKinds: { value: ControlLinkKind; label: string; hint: string }[] = [
  { value: 'mitigates', label: 'Mitigates risk', hint: 'Find a risk item' },
  { value: 'evidence', label: 'Evidence item', hint: 'Find an item, such as a test or audit' },
  { value: 'policy', label: 'Policy page', hint: 'Find a policy or procedure page' },
]

/** Adds a link from a control to a risk, an evidence item or a policy page. */
export function LinkAdder({ onAdd, pending }: { onAdd: (kind: ControlLinkKind, target: { item?: string; pageId?: string }) => void; pending: boolean }) {
  const [kind, setKind] = useState<ControlLinkKind>('mitigates')
  const [q, setQ] = useState('')
  const results = useQuery(searchQuery(q, { kind: kind === 'policy' ? 'page' : 'item', limit: 8 }))
  return (
    <div>
      <div className="flex gap-2">
        <Select aria-label="Link kind" value={kind} onChange={(e) => setKind(e.target.value as ControlLinkKind)} className="w-36 shrink-0 py-1 text-sm">
          {linkKinds.map((k) => (
            <option key={k.value} value={k.value}>
              {k.label}
            </option>
          ))}
        </Select>
        <Input aria-label="Find link target" placeholder={linkKinds.find((k) => k.value === kind)?.hint} value={q} onChange={(e) => setQ(e.target.value)} className="min-w-0 flex-1 py-1" />
      </div>
      {q.trim() && (
        <ul className="mt-1 max-h-48 overflow-y-auto rounded-md border border-slate-200 bg-white text-sm" aria-label="Link targets">
          {results.data?.results.length === 0 && <li className="px-2 py-1.5 text-slate-500">No match.</li>}
          {results.data?.results.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                disabled={pending}
                className="flex w-full items-baseline gap-2 px-2 py-1.5 text-left hover:bg-slate-50"
                onClick={() => {
                  onAdd(kind, r.itemKey ? { item: r.itemKey } : { pageId: r.pageId ?? r.id })
                  setQ('')
                }}
              >
                <Plus className="size-3 shrink-0 self-center text-slate-400" aria-hidden />
                {r.itemKey && <span className="shrink-0 font-medium">{r.itemKey}</span>}
                <span className="flex-1 truncate">{r.title}</span>
                <span className="shrink-0 text-xs text-slate-500">{r.spaceKey}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
