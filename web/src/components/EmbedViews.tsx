import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { NodeViewWrapper, type ReactNodeViewProps } from '@tiptap/react'
import clsx from 'clsx'
import { ChartBar, Columns3, ExternalLink, List, Pencil, SquareStack } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { ApiRequestError, type Item } from '../lib/api'
import { boardColumns, groupByColumn, itemQuery, itemsQuery, workflowsQuery, itemTypesQuery } from '../lib/items'
import { embedItemsQuery, type EmbedKind, embedSummary, type ListColumn, listColumns, normalizeKey, parseColumns } from '../lib/embeds'
import { Avatar, PriorityIcon, StatusPill, TypeIcon } from './ItemBits'
import { Button, Input, Select } from './ui'
import { ItemChart } from './ChartViews'
import { type ChartAttrs, type ChartKind, chartKinds, dimensionLabel, dimensions, type Interval, intervals, type Measure } from '../lib/charts'

export const ItemEmbedView = (p: ReactNodeViewProps) => <EmbedShell {...p} kind="itemEmbed" />
export const ItemListView = (p: ReactNodeViewProps) => <EmbedShell {...p} kind="itemList" />
export const BoardEmbedView = (p: ReactNodeViewProps) => <EmbedShell {...p} kind="boardEmbed" />
export const ItemChartView = (p: ReactNodeViewProps) => <EmbedShell {...p} kind="itemChart" />

/**
 * Embeds of live ProWiki data in pages (backlog P-21): one item, a list of
 * items from a query, a board, or a chart of the items a query matches. They are atom nodes that store only their
 * settings; the data is fetched when the page is shown, with the reader's
 * own permissions, so an embed never shows what the reader cannot see.
 */

const kindIcon = { itemEmbed: SquareStack, itemList: List, boardEmbed: Columns3, itemChart: ChartBar }
const kindLabel = { itemEmbed: 'Item', itemList: 'Item list', boardEmbed: 'Board', itemChart: 'Chart' }

type Attrs = ChartAttrs & { key?: string; limit?: number; columns?: string }

function EmbedShell({ node, updateAttributes, editor, selected, kind }: ReactNodeViewProps & { kind: EmbedKind }) {
  const attrs = node.attrs as Attrs
  const empty = kind === 'itemEmbed' ? !attrs.key : !attrs.space && !attrs.query && !attrs.title
  const [editing, setEditing] = useState(empty && editor.isEditable)
  const Icon = kindIcon[kind]
  return (
    <NodeViewWrapper
      className={clsx('not-prose my-4 rounded-lg border bg-white', selected && editor.isEditable ? 'border-brand-500 ring-2 ring-brand-200' : 'border-slate-200')}
      data-testid={`embed-${kind}`}
      contentEditable={false}
    >
      {kind !== 'itemEmbed' && (
        <div className="flex items-center gap-2 border-b border-slate-100 px-3 py-2 text-xs text-slate-500">
          <Icon className="size-3.5" aria-hidden />
          {attrs.title ? (
            <span className="truncate">
              <span className="font-medium text-slate-800">{attrs.title}</span>
              <span className="ml-2 font-mono">{embedSummary(kind, attrs)}</span>
            </span>
          ) : (
            <span className="truncate font-mono">{kind === 'itemChart' ? chartSummary(attrs) : embedSummary(kind, attrs)}</span>
          )}
          {attrs.space && (
            <Link
              to={kind === 'boardEmbed' ? '/spaces/$key/board' : '/spaces/$key/items'}
              params={{ key: attrs.space }}
              search={kind !== 'boardEmbed' && attrs.query ? { q: attrs.query } : undefined}
              className="ml-auto inline-flex items-center gap-1 hover:text-brand-700"
            >
              Open <ExternalLink className="size-3" aria-hidden />
            </Link>
          )}
          {editor.isEditable && (
            <button type="button" className={clsx('rounded p-1 hover:bg-slate-100', !attrs.space && 'ml-auto')} aria-label={`Edit ${kindLabel[kind].toLowerCase()}`} onClick={() => setEditing(!editing)}>
              <Pencil className="size-3.5" aria-hidden />
            </button>
          )}
        </div>
      )}
      {editing ? (
        <EmbedForm
          kind={kind}
          attrs={attrs}
          onSave={(a) => {
            updateAttributes(a)
            setEditing(false)
          }}
          onCancel={() => setEditing(false)}
        />
      ) : kind === 'itemEmbed' ? (
        <ItemCard itemKey={attrs.key ?? ''} onEdit={editor.isEditable ? () => setEditing(true) : undefined} />
      ) : kind === 'itemList' ? (
        <ItemTable space={attrs.space ?? ''} query={attrs.query ?? ''} limit={attrs.limit ?? 20} columns={parseColumns(attrs.columns)} />
      ) : kind === 'itemChart' ? (
        <ItemChart attrs={attrs} problem={(error) => <Problem error={error} what={attrs.space ? `Space ${attrs.space}` : 'The chart'} />} />
      ) : (
        <MiniBoard space={attrs.space ?? ''} query={attrs.query ?? ''} />
      )}
    </NodeViewWrapper>
  )
}

function chartSummary(a: Attrs): string {
  const kind = chartKinds.find((k) => k.value === (a.chart ?? 'bar'))?.label ?? 'Chart'
  const by = a.chart === 'number' || a.chart === 'trend' ? '' : ` by ${dimensionLabel(a.by ?? 'status').toLowerCase()}`
  const split = a.split && (a.chart === 'bar' || a.chart === 'table') ? ` and ${dimensionLabel(a.split).toLowerCase()}` : ''
  return `${kind}${by}${split} · ${embedSummary('itemList', a)}`
}

function EmbedForm({ kind, attrs, onSave, onCancel }: { kind: EmbedKind; attrs: Attrs; onSave: (a: Attrs) => void; onCancel: () => void }) {
  if (kind === 'itemChart') return <ChartForm attrs={attrs} onSave={onSave} onCancel={onCancel} />
  return <BasicForm kind={kind} attrs={attrs} onSave={onSave} onCancel={onCancel} />
}

function BasicForm({ kind, attrs, onSave, onCancel }: { kind: EmbedKind; attrs: Attrs; onSave: (a: Attrs) => void; onCancel: () => void }) {
  const [columns, setColumns] = useState<ListColumn[]>(parseColumns(attrs.columns))
  const [key, setKey] = useState(attrs.key ?? '')
  const [space, setSpace] = useState(attrs.space ?? '')
  const [query, setQuery] = useState(attrs.query ?? '')
  const [limit, setLimit] = useState(String(attrs.limit ?? 20))
  function submit(e: FormEvent) {
    e.preventDefault()
    if (kind === 'itemEmbed') onSave({ key: normalizeKey(key) })
    else
      onSave({
        space: space.trim().toUpperCase(),
        query: query.trim(),
        ...(kind === 'itemList' ? { limit: Math.min(Math.max(Number(limit) || 20, 1), 100), columns: columns.join(',') } : {}),
      })
  }
  // A form inside the editor: keep key presses away from ProseMirror.
  return (
    <form onSubmit={submit} onKeyDown={(e) => e.stopPropagation()} className="flex flex-wrap items-end gap-2 p-3 text-sm">
      {kind === 'itemEmbed' ? (
        <label className="flex-1">
          Item key
          <Input autoFocus className="mt-1 w-full font-mono" placeholder="e.g. PROD-12" value={key} onChange={(e) => setKey(e.target.value)} />
        </label>
      ) : (
        <>
          <label className="w-32">
            Space {kind === 'itemList' && <span className="text-slate-400">(optional)</span>}
            <Input autoFocus className="mt-1 w-full font-mono uppercase" placeholder="PROD" value={space} onChange={(e) => setSpace(e.target.value)} />
          </label>
          <label className="min-w-64 flex-1">
            Query {kind === 'boardEmbed' && <span className="text-slate-400">(optional)</span>}
            <Input className="mt-1 w-full font-mono" placeholder="e.g. type = story AND category != done" value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
          {kind === 'itemList' && (
            <label className="w-20">
              Show
              <Input className="mt-1 w-full" type="number" min={1} max={100} value={limit} onChange={(e) => setLimit(e.target.value)} />
            </label>
          )}
          {kind === 'itemList' && (
            <fieldset className="flex w-full flex-wrap gap-x-4 gap-y-1">
              <legend className="mb-1">Columns</legend>
              {listColumns.map((c) => (
                <label key={c.key} className="flex items-center gap-1.5 text-slate-700">
                  <input
                    type="checkbox"
                    disabled={c.key === 'title'}
                    checked={columns.includes(c.key)}
                    onChange={(e) => {
                      const next = new Set(columns)
                      if (e.target.checked) next.add(c.key)
                      else next.delete(c.key)
                      setColumns(listColumns.map((x) => x.key).filter((x) => next.has(x)))
                    }}
                  />
                  {c.label}
                </label>
              ))}
            </fieldset>
          )}
        </>
      )}
      <Button type="submit">Show</Button>
      <Button type="button" variant="secondary" onClick={onCancel}>
        Cancel
      </Button>
    </form>
  )
}

function ChartForm({ attrs, onSave, onCancel }: { attrs: Attrs; onSave: (a: Attrs) => void; onCancel: () => void }) {
  const [title, setTitle] = useState(attrs.title ?? '')
  const [space, setSpace] = useState(attrs.space ?? '')
  const [query, setQuery] = useState(attrs.query ?? '')
  const [chart, setChart] = useState<ChartKind>(attrs.chart ?? 'bar')
  const known = dimensions.some((d) => d.value === (attrs.by ?? 'status'))
  const [by, setBy] = useState(known ? (attrs.by ?? 'status') : 'field')
  const [field, setField] = useState(attrs.by?.startsWith('field:') ? attrs.by.slice(6) : '')
  const [split, setSplit] = useState(attrs.split ?? '')
  const fieldMeasure = attrs.measure?.startsWith('field:')
  const [measure, setMeasure] = useState<Measure>(fieldMeasure ? 'field' : (attrs.measure ?? 'count'))
  const [measureField, setMeasureField] = useState(fieldMeasure ? (attrs.measure ?? '').slice(6) : '')
  const [interval, setInterval] = useState<Interval>(attrs.interval ?? 'week')
  const [periods, setPeriods] = useState(String(attrs.periods ?? 12))
  const grouped = chart === 'bar' || chart === 'pie' || chart === 'table'
  const canSplit = chart === 'bar' || chart === 'table'
  function submit(e: FormEvent) {
    e.preventDefault()
    const dim = by === 'field' ? `field:${field.trim().toLowerCase()}` : by
    onSave({
      title: title.trim(),
      space: space.trim().toUpperCase(),
      query: query.trim(),
      chart,
      by: dim,
      split: canSplit && split !== dim ? split : '',
      measure: measure === 'field' ? `field:${measureField.trim().toLowerCase()}` : measure,
      interval,
      periods: Math.min(Math.max(Number(periods) || 12, 2), 60),
    })
  }
  return (
    <form onSubmit={submit} onKeyDown={(e) => e.stopPropagation()} className="grid grid-cols-2 gap-x-3 gap-y-2 p-3 text-sm sm:grid-cols-4">
      <label className="col-span-2">
        Title <span className="text-slate-400">(optional)</span>
        <Input autoFocus className="mt-1 w-full" placeholder="e.g. Open bugs by priority" value={title} onChange={(e) => setTitle(e.target.value)} />
      </label>
      <label>
        Chart
        <Select className="mt-1 w-full" value={chart} onChange={(e) => setChart(e.target.value as ChartKind)} aria-label="Chart type">
          {chartKinds.map((k) => (
            <option key={k.value} value={k.value}>
              {k.label}
            </option>
          ))}
        </Select>
      </label>
      <label>
        Measure
        <Select className="mt-1 w-full" value={measure} onChange={(e) => setMeasure(e.target.value as Measure)}>
          <option value="count">Number of items</option>
          <option value="estimate">Sum of estimates</option>
          <option value="field">Sum of a number field…</option>
        </Select>
      </label>
      {measure === 'field' && (
        <label>
          Number field key
          <Input className="mt-1 w-full font-mono" placeholder="story_points" value={measureField} onChange={(e) => setMeasureField(e.target.value)} required />
        </label>
      )}
      <label>
        Space <span className="text-slate-400">(optional)</span>
        <Input className="mt-1 w-full font-mono uppercase" placeholder="PROD" value={space} onChange={(e) => setSpace(e.target.value)} />
      </label>
      <label className="col-span-1 sm:col-span-3">
        Query <span className="text-slate-400">(optional)</span>
        <Input className="mt-1 w-full font-mono" placeholder="e.g. type = bug AND statusCategory != done" value={query} onChange={(e) => setQuery(e.target.value)} />
      </label>
      {grouped && (
        <label>
          Group by
          <Select className="mt-1 w-full" value={by} onChange={(e) => setBy(e.target.value)} aria-label="Group by">
            {dimensions.map((d) => (
              <option key={d.value} value={d.value}>
                {d.label}
              </option>
            ))}
            <option value="field">Custom field…</option>
          </Select>
        </label>
      )}
      {grouped && by === 'field' && (
        <label>
          Field key
          <Input className="mt-1 w-full font-mono" placeholder="severity" value={field} onChange={(e) => setField(e.target.value)} required />
        </label>
      )}
      {canSplit && (
        <label>
          Split by <span className="text-slate-400">(optional)</span>
          <Select className="mt-1 w-full" value={split} onChange={(e) => setSplit(e.target.value)} aria-label="Split by">
            <option value="">Nothing</option>
            {dimensions.map((d) => (
              <option key={d.value} value={d.value}>
                {d.label}
              </option>
            ))}
          </Select>
        </label>
      )}
      {chart === 'trend' && (
        <>
          <label>
            Per
            <Select className="mt-1 w-full" value={interval} onChange={(e) => setInterval(e.target.value as Interval)}>
              {intervals.map((i) => (
                <option key={i} value={i}>
                  {i}
                </option>
              ))}
            </Select>
          </label>
          <label>
            Periods
            <Input className="mt-1 w-full" type="number" min={2} max={60} value={periods} onChange={(e) => setPeriods(e.target.value)} />
          </label>
        </>
      )}
      <div className="col-span-2 flex items-end gap-2 sm:col-span-4">
        <Button type="submit">Show</Button>
        <Button type="button" variant="secondary" onClick={onCancel}>
          Cancel
        </Button>
      </div>
    </form>
  )
}

function Problem({ error, what }: { error: unknown; what: string }) {
  const hidden = error instanceof ApiRequestError && (error.status === 404 || error.status === 403)
  return (
    <p className="px-3 py-2 text-sm text-slate-500">
      {hidden ? `${what} was not found, or you do not have access to it.` : error instanceof Error ? error.message : `Could not load ${what}.`}
    </p>
  )
}

function ItemCard({ itemKey, onEdit }: { itemKey: string; onEdit?: () => void }) {
  const q = useQuery({ ...itemQuery(itemKey), enabled: !!itemKey, retry: false })
  if (!itemKey) return <p className="px-3 py-2 text-sm text-slate-500">No item chosen.</p>
  if (q.error) return <Problem error={q.error} what={itemKey} />
  const it = q.data?.item
  return (
    <div className="flex items-center gap-3 px-3 py-2.5 text-sm">
      {it ? (
        <>
          <TypeIcon color={it.typeColor} name={it.typeName} />
          <Link to="/spaces/$key/items/$itemKey" params={{ key: it.spaceKey, itemKey: it.key }} className="font-mono text-xs text-slate-500 hover:text-brand-700">
            {it.key}
          </Link>
          <Link to="/spaces/$key/items/$itemKey" params={{ key: it.spaceKey, itemKey: it.key }} className="min-w-0 flex-1 truncate font-medium text-slate-900 hover:text-brand-700">
            {it.title}
          </Link>
          <PriorityIcon priority={it.priority} />
          <StatusPill name={it.statusName} category={it.statusCategory} />
          <Avatar user={it.assignee} />
        </>
      ) : (
        <span className="text-slate-400">Loading {itemKey}…</span>
      )}
      {onEdit && (
        <button type="button" className="rounded p-1 text-slate-500 hover:bg-slate-100" aria-label="Edit item embed" onClick={onEdit}>
          <Pencil className="size-3.5" aria-hidden />
        </button>
      )}
    </div>
  )
}

function ItemTable({ space, query, limit, columns }: { space: string; query: string; limit: number; columns: ListColumn[] }) {
  const show = new Set(columns)
  const q = useQuery({ ...embedItemsQuery(space, query, limit), retry: false })
  if (q.error) return <Problem error={q.error} what={space ? `Space ${space}` : 'The list'} />
  if (!q.data) return <p className="px-3 py-2 text-sm text-slate-400">Loading…</p>
  if (q.data.items.length === 0) return <p className="px-3 py-2 text-sm text-slate-500">No items match.</p>
  return (
    <div className="overflow-x-auto"><table className="w-full table-auto border-collapse text-left text-sm">
      <tbody>
        {q.data.items.map((it) => (
          <tr key={it.id} className="border-t border-slate-100 first:border-0">
            {show.has('type') && (
              <td className="w-8 py-1.5 pl-3">
                <TypeIcon color={it.typeColor} name={it.typeName} />
              </td>
            )}
            {show.has('key') && <td className="w-24 py-1.5 pl-3 font-mono text-xs whitespace-nowrap text-slate-500">{it.key}</td>}
            <td className="py-1.5 pr-3 pl-3">
              <Link to="/spaces/$key/items/$itemKey" params={{ key: it.spaceKey, itemKey: it.key }} className="text-slate-900 hover:text-brand-700">
                {it.title}
              </Link>
            </td>
            {show.has('status') && (
              <td className="w-36 py-1.5 pr-3">
                <StatusPill name={it.statusName} category={it.statusCategory} />
              </td>
            )}
            {show.has('priority') && (
              <td className="w-10 py-1.5 pr-3">
                <PriorityIcon priority={it.priority} />
              </td>
            )}
            {show.has('assignee') && (
              <td className="w-10 py-1.5 pr-3">
                <Avatar user={it.assignee} />
              </td>
            )}
            {show.has('due') && <td className="w-24 py-1.5 pr-3 text-xs whitespace-nowrap text-slate-600 tabular-nums">{it.dueDate ?? ''}</td>}
            {show.has('labels') && <td className="py-1.5 pr-3 text-xs text-slate-600">{it.labels.join(', ')}</td>}
            {show.has('estimate') && <td className="w-14 py-1.5 pr-3 text-right text-xs text-slate-600 tabular-nums">{it.estimate ?? ''}</td>}
            {show.has('updated') && <td className="w-24 py-1.5 pr-3 text-xs whitespace-nowrap text-slate-600 tabular-nums">{it.updatedAt.slice(0, 10)}</td>}
          </tr>
        ))}
        {q.data.truncated && (
          <tr className="border-t border-slate-100">
            <td colSpan={columns.length} className="px-3 py-1.5 text-xs text-slate-500">
              Showing the first {q.data.items.length}.
            </td>
          </tr>
        )}
      </tbody>
    </table></div>
  )
}

function MiniBoard({ space, query }: { space: string; query: string }) {
  const types = useQuery({ ...itemTypesQuery(space), enabled: !!space, retry: false })
  const workflows = useQuery({ ...workflowsQuery(space), enabled: !!space, retry: false })
  const items = useQuery({ ...itemsQuery(space, query, 300), enabled: !!space })
  if (!space) return <p className="px-3 py-2 text-sm text-slate-500">No space chosen.</p>
  const error = types.error ?? workflows.error ?? items.error
  if (error) return <Problem error={error} what={`Space ${space}`} />
  if (!types.data || !workflows.data || !items.data) return <p className="px-3 py-2 text-sm text-slate-400">Loading…</p>
  const list = items.data.items
  const used = new Set(list.map((i) => types.data.find((t) => t.id === i.typeId)?.workflowId))
  const columns = boardColumns(workflows.data.filter((w) => used.size === 0 || used.has(w.id)))
  const grouped = groupByColumn(columns, list)
  return (
    <div className="flex gap-3 overflow-x-auto p-3">
      {columns.map((c, i) => (
        <div key={c.name} className="w-56 shrink-0 rounded-md bg-slate-50 p-2">
          <div className="mb-2 flex items-center justify-between text-xs font-semibold tracking-wide text-slate-500 uppercase">
            <span>{c.name}</span>
            <span>{grouped[i].length}</span>
          </div>
          <div className="space-y-1.5">
            {grouped[i].slice(0, 20).map((it: Item) => (
              <Link
                key={it.id}
                to="/spaces/$key/items/$itemKey"
                params={{ key: it.spaceKey, itemKey: it.key }}
                className="block rounded border border-slate-200 bg-white p-2 text-sm text-slate-900 shadow-xs hover:border-brand-300"
              >
                <span className="line-clamp-2">{it.title}</span>
                <span className="mt-1 flex items-center gap-1.5 text-xs text-slate-500">
                  <TypeIcon color={it.typeColor} name={it.typeName} />
                  <span className="font-mono">{it.key}</span>
                  <span className="ml-auto">
                    <Avatar user={it.assignee} />
                  </span>
                </span>
              </Link>
            ))}
            {grouped[i].length > 20 && <p className="text-xs text-slate-500">+{grouped[i].length - 20} more</p>}
          </div>
        </div>
      ))}
    </div>
  )
}
