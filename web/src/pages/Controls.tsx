import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, CircleAlert, Download, Trash2, Upload } from 'lucide-react'
import { type FormEvent, useState } from 'react'
import { CoverageBar } from '../components/ControlBits'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type Framework } from '../lib/api'
import { bySection, complianceQuery, coveragePercent, frameworkQuery, frameworksQuery, libraryQuery } from '../lib/controls'

export type ControlsView = 'overview' | 'frameworks'

/** Compliance overview across spaces and the framework library. */
export function Controls({ view }: { view: ControlsView }) {
  const navigate = useNavigate()
  return (
    <div className="mx-auto max-w-6xl">
      <h1 className="text-2xl font-semibold tracking-tight">Controls and compliance</h1>
      <p className="mt-1 text-sm text-slate-500">Coverage of each framework by the controls in your management system spaces.</p>
      <div role="tablist" className="mt-4 mb-4 flex gap-4 border-b border-slate-200 text-sm overflow-x-auto whitespace-nowrap">
        {(
          [
            ['overview', 'Overview'],
            ['frameworks', 'Frameworks'],
          ] as [ControlsView, string][]
        ).map(([v, label]) => (
          <button
            key={v}
            role="tab"
            aria-selected={view === v}
            className={clsx('-mb-px border-b-2 pb-2', view === v ? 'border-brand-600 font-semibold text-brand-700' : 'border-transparent text-slate-500')}
            onClick={() => navigate({ to: '/controls', search: { view: v === 'overview' ? undefined : v } })}
          >
            {label}
          </button>
        ))}
      </div>
      {view === 'overview' ? <Overview /> : <Frameworks />}
    </div>
  )
}

function Overview() {
  const data = useQuery(complianceQuery)
  if (data.isError) return <ErrorText error={data.error} />
  if (!data.data) return null
  if (data.data.length === 0)
    return (
      <p className="text-sm text-slate-600">
        Nothing to show yet. Install a framework under Frameworks, then add controls in a space and map them to requirements, or fill in the space's Statement of
        Applicability.
      </p>
    )
  return (
    <div className="grid gap-4 md:grid-cols-2">
      {data.data.map((p) => (
        <Link
          key={`${p.spaceKey}-${p.frameworkKey}`}
          to="/spaces/$key/soa"
          params={{ key: p.spaceKey }}
          search={{ framework: p.frameworkKey }}
          className="block rounded-lg border border-slate-200 bg-white p-4 hover:border-brand-300"
        >
          <div className="flex items-start justify-between gap-2">
            <div>
              <div className="font-semibold">{p.frameworkName}</div>
              <div className="text-sm text-slate-500">
                {p.spaceName} ({p.spaceKey})
              </div>
            </div>
            <div className="text-right">
              <div className="text-2xl font-semibold tabular-nums">{coveragePercent(p.summary)}%</div>
              <div className="text-xs text-slate-500">covered</div>
            </div>
          </div>
          <CoverageBar summary={p.summary} className="mt-3" />
          <div className="mt-3 flex gap-4 text-xs text-slate-600">
            <span>{p.controls} controls</span>
            {p.testsOverdue > 0 && (
              <span className="flex items-center gap-1 font-medium text-red-700">
                <CircleAlert className="size-3.5" aria-hidden /> {p.testsOverdue} tests overdue
              </span>
            )}
            {p.evidenceOverdue > 0 && (
              <span className="flex items-center gap-1 font-medium text-red-700">
                <CircleAlert className="size-3.5" aria-hidden /> {p.evidenceOverdue} evidence overdue
              </span>
            )}
          </div>
        </Link>
      ))}
    </div>
  )
}

function Frameworks() {
  const qc = useQueryClient()
  const frameworks = useQuery(frameworksQuery)
  const library = useQuery(libraryQuery)
  const [open, setOpen] = useState<string | null>(null)
  const install = useMutation({
    mutationFn: (key: string) => api(`/framework-library/${key}`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['frameworks'] }),
  })
  const remove = useMutation({
    mutationFn: (key: string) => api(`/frameworks/${key}`, { method: 'DELETE' }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['frameworks'] })
      qc.invalidateQueries({ queryKey: ['compliance'] })
    },
  })
  if (!frameworks.data) return null
  const canManage = frameworks.data.canManage

  return (
    <div className="space-y-8">
      <section>
        <h2 className="mb-2 text-sm font-semibold text-slate-700">Installed frameworks</h2>
        {frameworks.data.frameworks.length === 0 && <p className="text-sm text-slate-500">None yet.</p>}
        <ul className="space-y-2">
          {frameworks.data.frameworks.map((f) => (
            <li key={f.id} className="rounded-lg border border-slate-200 bg-white">
              <div className="flex items-center gap-3 px-4 py-3">
                <button type="button" aria-expanded={open === f.key} className="flex flex-1 items-center gap-2 text-left" onClick={() => setOpen(open === f.key ? null : f.key)}>
                  {open === f.key ? <ChevronDown className="size-4" aria-hidden /> : <ChevronRight className="size-4" aria-hidden />}
                  <span className="font-medium">{f.name}</span>
                  <span className="text-xs text-slate-500">
                    {f.requirementCount} requirements · {f.source === 'library' ? 'shipped' : 'imported'}
                  </span>
                </button>
                {canManage && (
                  <Button
                    variant="danger"
                    aria-label={`Delete ${f.name}`}
                    onClick={() => {
                      if (window.confirm(`Delete ${f.name}? Control mappings and SoA entries for it are removed.`)) remove.mutate(f.key)
                    }}
                  >
                    <Trash2 className="size-4" aria-hidden />
                  </Button>
                )}
              </div>
              {open === f.key && <FrameworkRequirements framework={f} />}
            </li>
          ))}
        </ul>
        <ErrorText error={remove.error} />
      </section>

      <section>
        <h2 className="mb-1 text-sm font-semibold text-slate-700">Framework library</h2>
        <p className="mb-2 text-xs text-slate-500">
          Shipped with identifiers and short titles only. Add the standard text from your licensed copy by importing a file with descriptions.
        </p>
        <ul className="grid gap-2 md:grid-cols-2">
          {library.data?.map((f) => (
            <li key={f.key} className="flex items-start gap-3 rounded-lg border border-slate-200 bg-white p-3">
              <div className="flex-1">
                <div className="font-medium">{f.name}</div>
                <div className="text-xs text-slate-500">
                  {f.requirementCount} requirements. {f.description}
                </div>
              </div>
              {canManage ? (
                <Button variant={f.installed ? 'secondary' : 'primary'} disabled={install.isPending} onClick={() => install.mutate(f.key)}>
                  <Download className="size-4" aria-hidden /> {f.installed ? 'Update' : 'Install'}
                </Button>
              ) : (
                f.installed && <span className="text-xs text-green-700">Installed</span>
              )}
            </li>
          ))}
        </ul>
        <ErrorText error={install.error} />
      </section>

      {canManage && <ImportForm />}
    </div>
  )
}

function FrameworkRequirements({ framework }: { framework: Framework }) {
  const data = useQuery(frameworkQuery(framework.key))
  if (!data.data) return null
  return (
    <div className="max-h-96 overflow-y-auto border-t border-slate-200 px-4 py-3 text-sm">
      {framework.description && <p className="mb-2 text-slate-600">{framework.description}</p>}
      {bySection(data.data.requirements).map(([section, reqs]) => (
        <div key={section} className="mb-3">
          {section && <h3 className="mb-1 text-xs font-semibold text-slate-500">{section}</h3>}
          <ul>
            {reqs.map((r) => (
              <li key={r.id} className="flex gap-3 py-0.5">
                <span className="w-24 shrink-0 font-medium">{r.ref}</span>
                <span>
                  {r.title}
                  {r.description && <span className="block text-xs text-slate-500">{r.description}</span>}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ))}
    </div>
  )
}

const yamlExample = `key: internal-policy
name: Internal security policy
version: "2026"
requirements:
  - ref: P-1
    title: Passwords are at least 14 characters
    section: Access
  - ref: P-2
    title: Backups are tested every quarter
    section: Operations`

function ImportForm() {
  const qc = useQueryClient()
  const [format, setFormat] = useState<'yaml' | 'csv'>('yaml')
  const [content, setContent] = useState('')
  const [meta, setMeta] = useState({ key: '', name: '', version: '' })
  const [result, setResult] = useState<string | null>(null)
  const run = useMutation({
    mutationFn: () =>
      api<{ framework: Framework; result: { added: number; updated: number; removed: number } }>('/frameworks/import', {
        method: 'POST',
        body: JSON.stringify({ format, content, ...meta }),
      }),
    onSuccess: (r) => {
      setResult(`Imported ${r.framework.name}: ${r.result.added} added, ${r.result.updated} updated, ${r.result.removed} removed.`)
      setContent('')
      qc.invalidateQueries({ queryKey: ['frameworks'] })
    },
  })
  const submit = (e: FormEvent) => {
    e.preventDefault()
    setResult(null)
    run.mutate()
  }
  return (
    <section>
      <h2 className="mb-1 text-sm font-semibold text-slate-700">Import a framework</h2>
      <p className="mb-2 text-xs text-slate-500">
        Importing a framework with an existing key replaces it. Requirements are matched by ref, and refs missing from the file are removed with their mappings.
      </p>
      <form onSubmit={submit} className="space-y-2 rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <Select aria-label="Import format" value={format} onChange={(e) => setFormat(e.target.value as 'yaml' | 'csv')} className="w-28 py-1">
            <option value="yaml">YAML</option>
            <option value="csv">CSV</option>
          </Select>
          {format === 'csv' && (
            <>
              <Input aria-label="Framework key" placeholder="key, e.g. soc2" value={meta.key} onChange={(e) => setMeta({ ...meta, key: e.target.value })} className="w-40 py-1" />
              <Input aria-label="Framework name" placeholder="Name" value={meta.name} onChange={(e) => setMeta({ ...meta, name: e.target.value })} className="w-64 py-1" />
              <Input aria-label="Framework version" placeholder="Version" value={meta.version} onChange={(e) => setMeta({ ...meta, version: e.target.value })} className="w-28 py-1" />
            </>
          )}
          <label className="ml-auto inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-slate-300 px-3 py-1 hover:bg-slate-50">
            <Upload className="size-4" aria-hidden /> Choose file
            <input
              type="file"
              accept=".yaml,.yml,.csv,text/csv"
              className="sr-only"
              onChange={async (e) => {
                const file = e.target.files?.[0]
                if (!file) return
                setFormat(/\.csv$/i.test(file.name) ? 'csv' : 'yaml')
                setContent(await file.text())
              }}
            />
          </label>
        </div>
        <textarea
          aria-label="Framework file"
          rows={8}
          placeholder={format === 'yaml' ? yamlExample : 'ref,title,section,description\nCC6.1,Logical access security,Common criteria,'}
          value={content}
          onChange={(e) => setContent(e.target.value)}
          className="w-full rounded-md border border-slate-300 px-2 py-1 font-mono text-xs focus:border-blue-500 focus:outline-none"
        />
        <div className="flex items-center gap-3">
          <Button type="submit" disabled={!content.trim() || run.isPending}>
            Import
          </Button>
          {result && <span className="text-green-700">{result}</span>}
        </div>
        <ErrorText error={run.error} />
      </form>
    </section>
  )
}
