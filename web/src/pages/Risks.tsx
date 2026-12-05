import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { CircleAlert, Hourglass, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { LevelBadge, RiskGrid } from '../components/RiskBits'
import { Avatar, StatusPill } from '../components/ItemBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type RiskMatrix, type RiskRow } from '../lib/api'
import { matrixProblem, resizeMatrix, riskMatrixSettingsQuery, riskRegisterQuery, treatmentLabel } from '../lib/risks'
import { spacesQuery } from '../lib/spaces'
import { ExportLinks } from '../components/ExportLinks'

export type RisksView = 'register' | 'matrix'

/** Risk register (spec G-02): risks across visible spaces with inherent and residual heat maps. */
export function Risks({ space, open, view }: { space: string; open: boolean; view: RisksView }) {
  const navigate = useNavigate()
  const spaces = useQuery(spacesQuery)
  const go = (s: { space?: string; open?: boolean; view?: RisksView }) => {
    const v = s.view ?? view
    navigate({
      to: '/risks',
      search: { space: (s.space ?? space) || undefined, all: (s.open ?? open) ? undefined : true, view: v === 'register' ? undefined : v },
    })
  }

  return (
    <div className="mx-auto max-w-6xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Risks</h1>
        {view === 'register' && (
          <>
            <label className="ml-auto flex items-center gap-2 text-sm text-slate-600">
              <input type="checkbox" checked={!open} onChange={(e) => go({ open: !e.target.checked })} />
              Include closed
            </label>
            <Select aria-label="Space" value={space} onChange={(e) => go({ space: e.target.value })} className="w-56">
              <option value="">All spaces</option>
              {spaces.data?.spaces.map((s) => (
                <option key={s.key} value={s.key}>
                  {s.name} ({s.key})
                </option>
              ))}
            </Select>
            <ExportLinks path="/exports/risks" params={{ space, open: open ? '' : 'false' }} />
          </>
        )}
      </div>
      <p className="mt-1 text-sm text-slate-500">Risks from every space you can see, scored on one matrix. Create risks as items of a risk type in a space.</p>

      <div role="tablist" className="mt-4 mb-4 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {(
          [
            ['register', 'Register'],
            ['matrix', 'Risk matrix'],
          ] as [RisksView, string][]
        ).map(([v, label]) => (
          <button
            key={v}
            role="tab"
            aria-selected={view === v}
            className={clsx('-mb-px border-b-2 pb-2', view === v ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => go({ view: v })}
          >
            {label}
          </button>
        ))}
      </div>
      {view === 'register' ? <Register space={space} open={open} /> : <MatrixSettings />}
    </div>
  )
}

function Register({ space, open }: { space: string; open: boolean }) {
  const reg = useQuery(riskRegisterQuery(space, open))
  const [cell, setCell] = useState<{ kind: 'inherent' | 'residual'; l: number; i: number } | null>(null)
  if (reg.isError) return <ErrorText error={reg.error} />
  if (!reg.data) return null
  const { matrix, risks, heat } = reg.data
  const shown = cell
    ? risks.filter((r) => (cell.kind === 'inherent' ? r.likelihood === cell.l && r.impact === cell.i : r.residualLikelihood === cell.l && r.residualImpact === cell.i))
    : risks
  const pick = (kind: 'inherent' | 'residual') => (l: number, i: number) =>
    setCell(cell && cell.kind === kind && cell.l === l && cell.i === i ? null : { kind, l, i })
  const pending = risks.filter((r) => r.acceptance.status === 'pending').length
  const above = risks.filter((r) => r.aboveAppetite).length
  const due = risks.filter((r) => r.reviewDue).length

  return (
    <div>
      <div className="mb-4 flex flex-wrap gap-3 text-sm">
        <Stat label="Risks" value={risks.length} />
        <Stat label="Above appetite" value={above} warn={above > 0} />
        <Stat label="Awaiting acceptance" value={pending} warn={pending > 0} />
        <Stat label="Review due" value={due} warn={due > 0} />
      </div>
      <div className="grid gap-6 rounded-lg border border-slate-200 bg-white p-4 md:grid-cols-2">
        <RiskGrid
          matrix={matrix}
          label="Inherent risk"
          onCell={pick('inherent')}
          selected={cell?.kind === 'inherent' ? [cell.l, cell.i] : null}
          cell={(l, i) => heat.inherent[l - 1]?.[i - 1] || ''}
        />
        <RiskGrid
          matrix={matrix}
          label="Residual risk"
          onCell={pick('residual')}
          selected={cell?.kind === 'residual' ? [cell.l, cell.i] : null}
          cell={(l, i) => heat.residual[l - 1]?.[i - 1] || ''}
        />
      </div>
      {cell && (
        <p className="mt-3 text-sm text-slate-600">
          Showing {shown.length} {cell.kind} risk{shown.length === 1 ? '' : 's'} at {matrix.likelihood[cell.l - 1]} × {matrix.impact[cell.i - 1]}.{' '}
          <button type="button" className="text-brand-700 hover:underline" onClick={() => setCell(null)}>
            Show all
          </button>
        </p>
      )}
      <RiskTable risks={shown} appetite={matrix.appetite} />
    </div>
  )
}

function Stat({ label, value, warn }: { label: string; value: number; warn?: boolean }) {
  return (
    <div className={clsx('rounded-lg border px-3 py-2', warn ? 'border-amber-300 bg-amber-50' : 'border-slate-200 bg-white')}>
      <div className="text-xs text-slate-500">{label}</div>
      <div className="text-lg font-semibold tabular-nums">{value}</div>
    </div>
  )
}

function RiskTable({ risks, appetite }: { risks: RiskRow[]; appetite: number }) {
  if (!risks.length) return <p className="mt-6 text-sm text-slate-500">No risks here yet.</p>
  return (
    <div className="mt-4 overflow-x-auto rounded-lg border border-slate-200 bg-white">
      <table className="w-full text-sm">
        <thead className="border-b border-slate-200 text-left text-xs text-slate-500">
          <tr>
            <th className="px-3 py-2 font-medium">Risk</th>
            <th className="px-3 py-2 font-medium">Owner</th>
            <th className="px-3 py-2 font-medium">Inherent</th>
            <th className="px-3 py-2 font-medium">Treatment</th>
            <th className="px-3 py-2 font-medium">Residual</th>
            <th className="px-3 py-2 font-medium">Status</th>
            <th className="px-3 py-2 font-medium">Review</th>
          </tr>
        </thead>
        <tbody>
          {risks.map((r) => (
            <tr key={r.itemId} className="border-b border-slate-100 last:border-0">
              <td className="px-3 py-2">
                <Link to="/spaces/$key/items/$itemKey" params={{ key: r.spaceKey, itemKey: r.key }} className="font-medium text-brand-700 hover:underline">
                  {r.key}
                </Link>{' '}
                {r.title}
                {r.category && <div className="text-xs text-slate-500">{r.category}</div>}
              </td>
              <td className="px-3 py-2">
                {r.owner ? (
                  <span className="flex items-center gap-1.5 whitespace-nowrap">
                    <Avatar user={r.owner} /> {r.owner.displayName}
                  </span>
                ) : (
                  <span className="text-slate-400">—</span>
                )}
              </td>
              <td className="px-3 py-2">
                <LevelBadge score={r.inherentScore} level={r.inherentLevel} />
              </td>
              <td className="px-3 py-2 whitespace-nowrap">
                {treatmentLabel(r.treatment)}
                {r.acceptance.status === 'pending' && (
                  <span className="ml-1 inline-flex items-center gap-0.5 text-xs text-amber-700" title="Awaiting acceptance">
                    <Hourglass className="size-3" aria-hidden /> pending
                  </span>
                )}
                {r.acceptance.status === 'approved' && <span className="ml-1 text-xs text-green-700">approved</span>}
                {r.acceptance.status === 'rejected' && <span className="ml-1 text-xs text-red-700">rejected</span>}
              </td>
              <td className="px-3 py-2 whitespace-nowrap">
                <LevelBadge score={r.residualScore} level={r.residualLevel} />
                {r.aboveAppetite && (
                  <span title={`${r.residualScore ? 'Residual' : 'Inherent'} score is above the risk appetite (${appetite})`}>
                    <CircleAlert className="ml-1 inline size-3.5 text-red-600" aria-label="Above appetite" />
                  </span>
                )}
              </td>
              <td className="px-3 py-2">
                <StatusPill name={r.status} category={r.statusCategory} />
              </td>
              <td className={clsx('px-3 py-2 whitespace-nowrap', r.reviewDue && 'font-medium text-amber-700')}>{r.reviewDate ?? '—'}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function MatrixSettings() {
  const settings = useQuery(riskMatrixSettingsQuery)
  if (!settings.data) return null
  return <MatrixForm initial={settings.data.matrix} canEdit={settings.data.canEdit} />
}

function MatrixForm({ initial, canEdit }: { initial: RiskMatrix; canEdit: boolean }) {
  const qc = useQueryClient()
  const [m, setM] = useState(initial)
  const [saved, setSaved] = useState(false)
  const save = useMutation({
    mutationFn: () => api<{ matrix: RiskMatrix; canEdit: boolean }>('/risk-matrix', { method: 'PUT', body: JSON.stringify(m) }),
    onSuccess: (r) => {
      qc.setQueryData(riskMatrixSettingsQuery.queryKey, r)
      qc.invalidateQueries({ queryKey: ['risks'] })
      qc.invalidateQueries({ queryKey: ['items'] })
      setSaved(true)
    },
  })
  const n = m.likelihood.length
  const problem = matrixProblem(m)
  const change = (next: RiskMatrix) => {
    setM(next)
    setSaved(false)
  }
  const setLabel = (axis: 'likelihood' | 'impact', i: number, v: string) => change({ ...m, [axis]: m[axis].map((x, j) => (j === i ? v : x)) })
  const setLevel = (i: number, patch: Partial<RiskMatrix['levels'][number]>) => change({ ...m, levels: m.levels.map((l, j) => (j === i ? { ...l, ...patch } : l)) })

  return (
    <div className="grid gap-6 lg:grid-cols-[1fr_22rem]">
      <div className="space-y-6">
        {!canEdit && <p className="text-sm text-slate-600">Only administrators can change the risk matrix.</p>}
        <fieldset disabled={!canEdit} className="space-y-6">
          <div>
            <label className="text-sm font-semibold">
              Size{' '}
              <Select aria-label="Matrix size" value={n} onChange={(e) => change(resizeMatrix(m, Number(e.target.value)))} className="ml-2 w-28 py-1">
                {[3, 4, 5, 6].map((k) => (
                  <option key={k} value={k}>
                    {k} × {k}
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <div className="grid gap-6 md:grid-cols-2">
            {(['likelihood', 'impact'] as const).map((axis) => (
              <div key={axis}>
                <h3 className="mb-2 text-sm font-semibold">{axis === 'likelihood' ? 'Likelihood steps' : 'Impact steps'}</h3>
                <ol className="space-y-1">
                  {m[axis].map((label, i) => (
                    <li key={i} className="flex items-center gap-2 text-sm">
                      <span className="w-4 text-right text-slate-500 tabular-nums">{i + 1}</span>
                      <Input aria-label={`${axis} ${i + 1}`} value={label} onChange={(e) => setLabel(axis, i, e.target.value)} className="flex-1 py-1" />
                    </li>
                  ))}
                </ol>
              </div>
            ))}
          </div>
          <div>
            <h3 className="mb-2 text-sm font-semibold">Levels</h3>
            <p className="mb-2 text-xs text-slate-500">A score (likelihood × impact) gets the highest level whose start it reaches.</p>
            <table className="text-sm">
              <thead className="text-left text-xs text-slate-500">
                <tr>
                  <th className="pr-2 font-medium">Name</th>
                  <th className="pr-2 font-medium">Colour</th>
                  <th className="pr-2 font-medium">From score</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {m.levels.map((l, i) => (
                  <tr key={i}>
                    <td className="py-1 pr-2">
                      <Input aria-label={`Level ${i + 1} name`} value={l.name} onChange={(e) => setLevel(i, { name: e.target.value })} className="w-36 py-1" />
                    </td>
                    <td className="py-1 pr-2">
                      <input type="color" aria-label={`Level ${i + 1} colour`} value={l.color} onChange={(e) => setLevel(i, { color: e.target.value })} className="h-8 w-12" />
                    </td>
                    <td className="py-1 pr-2">
                      <Input
                        aria-label={`Level ${i + 1} from score`}
                        type="number"
                        min={1}
                        max={n * n}
                        value={l.min}
                        disabled={i === 0}
                        onChange={(e) => setLevel(i, { min: Number(e.target.value) })}
                        className="w-20 py-1"
                      />
                    </td>
                    <td className="py-1">
                      {m.levels.length > 2 && i > 0 && (
                        <Button variant="danger" aria-label={`Remove level ${l.name}`} onClick={() => change({ ...m, levels: m.levels.filter((_, j) => j !== i) })}>
                          <Trash2 className="size-4" aria-hidden />
                        </Button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {m.levels.length < 6 && (
              <Button
                variant="secondary"
                className="mt-2"
                onClick={() => change({ ...m, levels: [...m.levels, { name: '', color: '#7c3aed', min: Math.min(n * n, (m.levels.at(-1)?.min ?? 0) + 1) }] })}
              >
                <Plus className="size-4" aria-hidden /> Add level
              </Button>
            )}
          </div>
          <div className="grid gap-4 md:grid-cols-2">
            <label className="block text-sm">
              <span className="font-semibold">Risk appetite</span>
              <span className="block text-xs text-slate-500">Highest residual score a space admin may accept.</span>
              <Input aria-label="Risk appetite" type="number" min={1} max={n * n} value={m.appetite} onChange={(e) => change({ ...m, appetite: Number(e.target.value) })} className="mt-1 w-24 py-1" />
            </label>
            <label className="block text-sm">
              <span className="font-semibold">Who approves accepted risks</span>
              <span className="block text-xs text-slate-500">Risks above the appetite always need an administrator.</span>
              <Select aria-label="Approver" value={m.approver} onChange={(e) => change({ ...m, approver: e.target.value as RiskMatrix['approver'] })} className="mt-1 w-56 py-1">
                <option value="space_admin">Space admins</option>
                <option value="admin">Administrators only</option>
              </Select>
            </label>
          </div>
        </fieldset>
        {canEdit && (
          <div className="flex items-center gap-3">
            <Button onClick={() => save.mutate()} disabled={!!problem || save.isPending}>
              Save matrix
            </Button>
            {problem && <span className="text-sm text-red-700">{problem}</span>}
            {saved && <span className="text-sm text-green-700">Saved.</span>}
          </div>
        )}
        <ErrorText error={save.error} />
      </div>
      <div className="rounded-lg border border-slate-200 bg-white p-4">
        <RiskGrid matrix={m} label="Preview" cell={(l, i) => (l * i <= m.appetite ? l * i : <strong>{l * i}</strong>)} />
        <p className="mt-2 text-xs text-slate-500">Bold scores are above the risk appetite.</p>
      </div>
    </div>
  )
}
