import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { Plus } from 'lucide-react'
import { useEffect, useState } from 'react'
import { CreateItem, StatusPill, TypeIcon } from '../components/ItemBits'
import { Button, Select } from '../components/ui'
import { api, type Item, type Portfolio, type PortfolioType } from '../lib/api'
import { formatValue, itemTypesQuery } from '../lib/items'
import { spaceQuery, spacesQuery } from '../lib/spaces'

export type IdeasView = 'ranked' | 'matrix' | 'funnel'

const views: [IdeasView, string][] = [
  ['ranked', 'Ranked'],
  ['matrix', 'Matrix'],
  ['funnel', 'Funnel'],
]

const portfolioQuery = (space: string) => ({
  queryKey: ['ideas', space],
  queryFn: () => api<Portfolio>(`/ideas?space=${encodeURIComponent(space)}`),
})

/** Ideas in a space (spec 5.1): scored items, ranked, on a matrix and as a funnel. */
export function Ideas({ spaceKey, view }: { spaceKey: string; view: IdeasView }) {
  const navigate = useNavigate()
  const space = useQuery(spaceQuery(spaceKey))
  const data = useQuery(portfolioQuery(spaceKey))
  const canEdit = space.data?.myRole === 'admin' || space.data?.myRole === 'editor'
  const go = (v: IdeasView) => navigate({ to: '/spaces/$key/ideas', params: { key: spaceKey }, search: { view: v === 'ranked' ? undefined : v } })

  return (
    <div className="mx-auto max-w-6xl">
      <h1 className="text-2xl font-semibold tracking-tight">Ideas</h1>
      <p className="mt-1 text-sm text-slate-500">Early-phase ideas, scored and screened before they become delivery work.</p>
      {canEdit && <NewIdea spaceKey={spaceKey} />}

      <div role="tablist" className="mt-4 mb-4 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {views.map(([v, label]) => (
          <button
            key={v}
            role="tab"
            aria-selected={view === v}
            className={clsx('-mb-px border-b-2 pb-2', view === v ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => go(v)}
          >
            {label}
          </button>
        ))}
      </div>

      {data.data &&
        (data.data.items.length === 0 ? (
          <p className="rounded-lg border border-dashed border-slate-300 bg-white p-6 text-sm text-slate-500">
            No ideas yet. {canEdit ? 'Add one with New idea.' : 'Editors of this space can add them.'}
          </p>
        ) : view === 'matrix' ? (
          <Matrix portfolio={data.data} />
        ) : view === 'funnel' ? (
          <Funnel portfolio={data.data} />
        ) : (
          <Ranked portfolio={data.data} />
        ))}
      {data.data?.truncated && <p className="mt-2 text-xs text-slate-500">Showing the first 1000 ideas.</p>}
    </div>
  )
}

/** /ideas from before ideas were a space type: opens the first ideas space. */
export function IdeasRedirect({ space }: { space?: string }) {
  const navigate = useNavigate()
  const spaces = useQuery(spacesQuery)
  const target = space ?? spaces.data?.spaces.find((s) => s.type === 'ideas' && !s.archivedAt)?.key
  useEffect(() => {
    if (target) navigate({ to: '/spaces/$key/ideas', params: { key: target }, replace: true })
    else if (spaces.data) navigate({ to: '/spaces', replace: true })
  }, [target, spaces.data, navigate])
  return null
}

function NewIdea({ spaceKey }: { spaceKey: string }) {
  const [open, setOpen] = useState(false)
  const types = useQuery(itemTypesQuery(spaceKey))
  const scored = types.data?.find((t) => t.scoring)
  if (!scored) return null
  return (
    <div className="mt-3">
      {open ? (
        <CreateItem spaceKey={spaceKey} defaultType={scored.key} onDone={() => setOpen(false)} />
      ) : (
        <Button onClick={() => setOpen(true)}>
          <Plus className="size-4" aria-hidden /> New idea
        </Button>
      )}
    </div>
  )
}

function num(v: unknown): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

function fieldName(t: PortfolioType | undefined, key: string | undefined) {
  return t?.fields.find((f) => f.key === key)?.name ?? key ?? ''
}

function ItemLink({ item }: { item: Item }) {
  return (
    <Link to="/spaces/$key/items/$itemKey" params={{ key: item.spaceKey, itemKey: item.key }} className="hover:text-brand-700 hover:underline">
      {item.title}
    </Link>
  )
}

const inputOrder: Record<string, string[]> = {
  rice: ['reach', 'impact', 'confidence', 'effort'],
  ice: ['impact', 'confidence', 'ease'],
  value_effort: ['value', 'effort'],
}

function Ranked({ portfolio }: { portfolio: Portfolio }) {
  const types = new Map(portfolio.types.map((t) => [t.id, t]))
  return (
    <div className="overflow-x-auto rounded-lg border border-slate-200 bg-white">
      <table className="w-full text-sm">
        <thead className="border-b border-slate-200 text-left text-xs text-slate-500">
          <tr>
            <th className="px-3 py-2 font-medium">#</th>
            <th className="px-3 py-2 font-medium">Key</th>
            <th className="min-w-64 px-3 py-2 font-medium">Idea</th>
            <th className="px-3 py-2 font-medium">Status</th>
            <th className="px-3 py-2 font-medium">Inputs</th>
            <th className="px-3 py-2 text-right font-medium">Score</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100">
          {portfolio.items.map((it, i) => {
            const t = types.get(it.typeId)
            const order = inputOrder[t?.scoring?.model ?? ''] ?? []
            const inputs = t?.scoring?.inputs
              ? order.filter((k) => t.scoring!.inputs![k]).map((k) => [k, t.scoring!.inputs![k]] as const)
              : (t?.scoring?.criteria ?? []).map((c) => [c.field, c.field] as const)
            return (
              <tr key={it.id}>
                <td className="px-3 py-2 text-slate-400">{it.score === null ? '' : i + 1}</td>
                <td className="px-3 py-2 font-mono text-xs whitespace-nowrap text-slate-500">
                  <span className="flex items-center gap-1.5">
                    <TypeIcon color={it.typeColor} name={it.typeName} /> {it.key}
                  </span>
                </td>
                <td className="px-3 py-2">
                  <ItemLink item={it} />
                  {it.promotedToKey && <span className="ml-2 text-xs text-slate-500">→ {it.promotedToKey}</span>}
                </td>
                <td className="px-3 py-2">
                  <StatusPill name={it.statusName} category={it.statusCategory} />
                </td>
                <td className="px-3 py-2 text-xs whitespace-nowrap text-slate-500">
                  {inputs.map(([label, key]) => `${fieldName(t, key) || label} ${formatValue(it.fields[key])}`).join(' · ')}
                </td>
                <td className="px-3 py-2 text-right font-semibold tabular-nums">{it.score === null ? '—' : it.score.toLocaleString()}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

const dotColor = { todo: 'bg-slate-400', in_progress: 'bg-blue-500', done: 'bg-green-600' } as const

function Matrix({ portfolio }: { portfolio: Portfolio }) {
  const plottable = portfolio.types.filter((t) => t.scoring?.matrixX && t.scoring.matrixY)
  const [typeId, setTypeId] = useState('')
  const type = plottable.find((t) => t.id === typeId) ?? plottable[0]
  if (!type) return <p className="text-sm text-slate-500">The scoring models in view have no matrix axes.</p>
  const xKey = type.scoring!.matrixX!
  const yKey = type.scoring!.matrixY!
  const ofType = portfolio.items.filter((it) => it.typeId === type.id)
  const points = ofType.flatMap((it) => {
    const x = num(it.fields[xKey])
    const y = num(it.fields[yKey])
    return x === null || y === null ? [] : [{ it, x, y }]
  })
  const maxScore = Math.max(0, ...points.map((p) => p.it.score ?? 0))
  const maxX = Math.max(1, ...points.map((p) => p.x)) * 1.1
  const maxY = Math.max(1, ...points.map((p) => p.y)) * 1.1
  const effortAxis = /effort|cost/i.test(xKey)
  const quadrants = effortAxis ? ['Quick wins', 'Big bets', 'Fill-ins', 'Time sinks'] : ['', '', '', '']
  return (
    <div>
      {plottable.length > 1 && (
        <Select aria-label="Idea type" value={type.id} onChange={(e) => setTypeId(e.target.value)} className="mb-3 w-64">
          {plottable.map((t) => (
            <option key={t.id} value={t.id}>
              {t.name} ({t.spaceKey})
            </option>
          ))}
        </Select>
      )}
      <div className="flex gap-2">
        <div className="flex w-6 items-center justify-center">
          <span className="-rotate-90 text-xs font-medium whitespace-nowrap text-slate-600">{fieldName(type, yKey)} ↑</span>
        </div>
        <div className="flex-1">
          <div className="relative h-[28rem] rounded-lg border border-slate-200 bg-white" role="figure" aria-label={`${fieldName(type, yKey)} against ${fieldName(type, xKey)}`}>
            <div className="absolute inset-y-0 left-1/2 border-l border-dashed border-slate-200" />
            <div className="absolute inset-x-0 top-1/2 border-t border-dashed border-slate-200" />
            {quadrants.map((q, i) =>
              q ? (
                <span
                  key={q}
                  className={clsx('absolute text-xs font-semibold tracking-wide text-slate-300 uppercase', i < 2 ? 'top-2' : 'bottom-2', i % 2 === 0 ? 'left-3' : 'right-3')}
                >
                  {q}
                </span>
              ) : null,
            )}
            {points.map(({ it, x, y }) => {
              const left = (x / maxX) * 100
              // Dot size grows with the score, so the best ideas stand out.
              const size = 10 + (maxScore > 0 && it.score ? (it.score / maxScore) * 14 : 0)
              return (
                <Link
                  key={it.id}
                  to="/spaces/$key/items/$itemKey"
                  params={{ key: it.spaceKey, itemKey: it.key }}
                  title={`${it.key} ${it.title} (score ${formatValue(it.score)})`}
                  className={clsx('group absolute flex items-center gap-1 hover:z-10', left > 70 && 'flex-row-reverse')}
                  style={{
                    [left > 70 ? 'right' : 'left']: `calc(${left > 70 ? 100 - left : left}% - ${size / 2}px)`,
                    bottom: `calc(${(y / maxY) * 100}% - ${size / 2}px)`,
                  }}
                >
                  <span className={clsx('shrink-0 rounded-full opacity-80 ring-2 ring-white', dotColor[it.statusCategory])} style={{ width: size, height: size }} />
                  <span className="max-w-36 truncate rounded bg-white/80 px-1 text-xs text-slate-700 group-hover:max-w-none group-hover:bg-white group-hover:text-brand-700 group-hover:underline">
                    {it.title}
                  </span>
                </Link>
              )
            })}
          </div>
          <div className="mt-1 text-center text-xs font-medium text-slate-600">{fieldName(type, xKey)} →</div>
        </div>
      </div>
      <p className="mt-2 flex items-center gap-4 text-xs text-slate-500">
        <span className="flex items-center gap-1">
          <span className="size-2.5 rounded-full bg-slate-400" /> To do
        </span>
        <span className="flex items-center gap-1">
          <span className="size-2.5 rounded-full bg-blue-500" /> In progress
        </span>
        <span className="flex items-center gap-1">
          <span className="size-2.5 rounded-full bg-green-600" /> Done
        </span>
        <span>Larger dots have higher scores.</span>
      </p>
      {points.length < ofType.length && (
        <p className="mt-2 text-xs text-slate-500">
          {ofType.length - points.length} of {ofType.length} ideas are missing {fieldName(type, xKey)} or {fieldName(type, yKey)} and are not shown.
        </p>
      )}
    </div>
  )
}

function Funnel({ portfolio }: { portfolio: Portfolio }) {
  const max = Math.max(1, ...portfolio.funnel.map((f) => f.count))
  return (
    <ol className="space-y-2">
      {portfolio.funnel.map((f) => (
        <li key={f.status} className="flex items-center gap-3 text-sm">
          <span className="w-28 shrink-0 text-right text-slate-600">{f.status}</span>
          <div className="flex-1">
            <div
              className={clsx('flex h-8 items-center rounded px-2 text-xs font-semibold text-white', dotColor[f.category])}
              style={{ width: `${Math.max(4, (f.count / max) * 100)}%` }}
            >
              {f.count}
            </div>
          </div>
        </li>
      ))}
    </ol>
  )
}
