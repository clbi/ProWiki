import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { ControlStatusPill, CoverageBar, CoveragePill } from '../components/ControlBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Coverage, type SoARow } from '../lib/api'
import { bySection, coverageLabels, coveragePercent, frameworksQuery, soaQuery } from '../lib/controls'

/** Statement of Applicability for one framework in a space (G-06). */
export function SoA({ spaceKey, framework }: { spaceKey: string; framework: string }) {
  const navigate = useNavigate()
  const frameworks = useQuery(frameworksQuery)
  const list = frameworks.data?.frameworks ?? []
  const fw = framework || list[0]?.key || ''
  const soa = useQuery(soaQuery(spaceKey, fw))
  const [show, setShow] = useState<Coverage | ''>('')

  if (frameworks.data && list.length === 0)
    return (
      <div className="mx-auto max-w-5xl">
        <h1 className="text-2xl font-semibold tracking-tight">Statement of Applicability</h1>
        <p className="mt-4 text-sm text-slate-600">
          No frameworks are installed yet. An administrator can add them under{' '}
          <Link to="/controls" search={{ view: 'frameworks' }} className="text-brand-700 hover:underline">
            Controls → Frameworks
          </Link>
          .
        </p>
      </div>
    )

  return (
    <div className="mx-auto max-w-6xl">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-2xl font-semibold tracking-tight">Statement of Applicability</h1>
        <Select
          aria-label="Framework"
          value={fw}
          onChange={(e) => navigate({ to: '/spaces/$key/soa', params: { key: spaceKey }, search: { framework: e.target.value } })}
          className="ml-auto w-72"
        >
          {list.map((f) => (
            <option key={f.key} value={f.key}>
              {f.name}
            </option>
          ))}
        </Select>
        {fw && (
          <a href={`/api/v1/spaces/${spaceKey}/soa.csv?framework=${encodeURIComponent(fw)}`} className="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm hover:bg-slate-50">
            <Download className="size-4" aria-hidden /> Export CSV
          </a>
        )}
      </div>
      <ErrorText error={soa.error} />
      {soa.data && (
        <>
          <div className="mt-4 rounded-lg border border-slate-200 bg-white p-4">
            <div className="mb-2 flex items-baseline gap-2">
              <span className="text-2xl font-semibold tabular-nums">{coveragePercent(soa.data.summary)}%</span>
              <span className="text-sm text-slate-600">
                of {soa.data.summary.applicable} applicable requirements covered by implemented controls
              </span>
            </div>
            <CoverageBar summary={soa.data.summary} />
          </div>
          <div role="tablist" className="mt-4 flex gap-4 border-b border-slate-200 text-sm">
            {(['', 'gap', 'partial', 'covered', 'not_applicable'] as const).map((c) => (
              <button
                key={c}
                role="tab"
                aria-selected={show === c}
                className={clsx('-mb-px border-b-2 pb-2', show === c ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
                onClick={() => setShow(c)}
              >
                {c ? coverageLabels[c].label : 'All'}
              </button>
            ))}
          </div>
          {bySection(soa.data.rows.filter((r) => !show || r.coverage === show)).map(([section, rows]) => (
            <section key={section} className="mt-5">
              {section && <h2 className="mb-2 text-sm font-semibold text-slate-700">{section}</h2>}
              <div className="overflow-hidden rounded-lg border border-slate-200 bg-white">
                <table className="w-full table-fixed text-sm">
                  <colgroup>
                    <col className="w-24" />
                    <col />
                    <col className="w-36" />
                    <col className="w-64" />
                    <col className="w-28" />
                  </colgroup>
                  <tbody>
                    {rows.map((r) => (
                      <Row key={r.id} row={r} spaceKey={spaceKey} framework={fw} canEdit={soa.data.canEdit} />
                    ))}
                  </tbody>
                </table>
              </div>
            </section>
          ))}
        </>
      )}
    </div>
  )
}

function Row({ row, spaceKey, framework, canEdit }: { row: SoARow; spaceKey: string; framework: string; canEdit: boolean }) {
  const qc = useQueryClient()
  const [excluding, setExcluding] = useState(false)
  const [why, setWhy] = useState(row.justification)
  const save = useMutation({
    mutationFn: (body: { applicable: boolean; justification: string }) =>
      api(`/spaces/${spaceKey}/soa/${row.id}`, { method: 'PUT', body: JSON.stringify(body) }),
    onSuccess: () => {
      setExcluding(false)
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'soa', framework] })
      qc.invalidateQueries({ queryKey: ['compliance'] })
    },
  })
  return (
    <tr className={clsx('border-b border-slate-100 align-top last:border-0', !row.applicable && 'bg-slate-50 text-slate-500')}>
      <td className="px-3 py-2 font-medium">{row.ref}</td>
      <td className="px-3 py-2">
        {row.title}
        {!row.applicable && row.justification && <div className="mt-0.5 text-xs italic">Excluded: {row.justification}</div>}
        {excluding && (
          <form
            className="mt-2 flex gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              save.mutate({ applicable: false, justification: why })
            }}
          >
            <Input aria-label={`Why ${row.ref} does not apply`} placeholder="Why it does not apply" value={why} onChange={(e) => setWhy(e.target.value)} className="flex-1 py-1" autoFocus />
            <Button type="submit" disabled={!why.trim()}>
              Exclude
            </Button>
            <Button type="button" variant="secondary" onClick={() => setExcluding(false)}>
              Cancel
            </Button>
          </form>
        )}
        <ErrorText error={save.error} />
      </td>
      <td className="px-3 py-2">
        {canEdit ? (
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              aria-label={`${row.ref} applicable`}
              checked={row.applicable}
              onChange={(e) => (e.target.checked ? save.mutate({ applicable: true, justification: '' }) : setExcluding(true))}
            />
            Applicable
          </label>
        ) : row.applicable ? (
          'Applicable'
        ) : (
          'Not applicable'
        )}
      </td>
      <td className="px-3 py-2">
        <ul className="space-y-1">
          {row.controls.map((c) => (
            <li key={c.id} className="flex items-center gap-1.5 text-xs">
              <Link to="/spaces/$key/controls" params={{ key: spaceKey }} className="truncate hover:underline" title={c.title}>
                <span className="font-medium">{c.ref}</span> {c.title}
              </Link>
              <ControlStatusPill status={c.status} />
            </li>
          ))}
          {row.controls.length === 0 && row.applicable && <li className="text-xs text-slate-400">No control</li>}
        </ul>
      </td>
      <td className="px-3 py-2">
        <CoveragePill coverage={row.coverage} />
      </td>
    </tr>
  )
}
