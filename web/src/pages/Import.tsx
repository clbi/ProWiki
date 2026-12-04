import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { Import as ImportRun, ImportInput } from '../lib/api.gen'
import { spacesQuery } from '../lib/spaces'

const sourceLabel: Record<ImportInput['source'], string> = { jira: 'Jira project', confluence: 'Confluence space' }

/** Admin page that imports a Jira project or a Confluence space from Atlassian Cloud or Data Center into a space. */
export function Import() {
  const qc = useQueryClient()
  const spaces = useQuery(spacesQuery)
  const imports = useQuery({
    queryKey: ['imports'],
    queryFn: () => api<{ imports: ImportRun[] }>('/admin/imports'),
    refetchInterval: (q) => (q.state.data?.imports.some((i) => i.status === 'running') ? 2000 : false),
  })
  const [form, setForm] = useState<ImportInput>({ source: 'jira', edition: 'cloud', site: '', email: '', token: '', key: '', spaceId: '' })
  const dc = form.edition === 'datacenter'
  const set = (p: Partial<ImportInput>) => setForm((f) => ({ ...f, ...p }))
  const start = useMutation({
    mutationFn: () => api<ImportRun>('/admin/imports', { method: 'POST', body: JSON.stringify(form) }),
    onSuccess: () => {
      set({ token: '' })
      qc.invalidateQueries({ queryKey: ['imports'] })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    start.mutate()
  }
  return (
    <div className="mx-auto max-w-4xl px-8 py-10">
      <h1 className="text-2xl font-semibold tracking-tight">Import from Jira and Confluence</h1>
      <p className="mt-1 text-sm text-slate-600">
        Bring a Jira project's issues, with comments, parents and links, or a Confluence space's pages, with their hierarchy, into a ProWiki space.
        Works with Atlassian Cloud and with Data Center and Server. On Cloud, create an API token at{' '}
        <a className="text-brand-600 hover:underline" href="https://id.atlassian.com/manage-profile/security/api-tokens" target="_blank" rel="noreferrer">
          id.atlassian.com
        </a>
        ; on Data Center, create a personal access token in your profile, or use a username and password. Sign-in details are used only during the import
        and are not saved. Running the same import again adds only what is new.
      </p>
      <form onSubmit={submit} className="mt-6 grid max-w-2xl grid-cols-2 gap-4 text-sm">
        <label>
          <span className="font-medium">Import</span>
          <Select value={form.source} onChange={(e) => set({ source: e.target.value as ImportInput['source'] })} className="mt-1 block w-full">
            <option value="jira">Jira project</option>
            <option value="confluence">Confluence space</option>
          </Select>
        </label>
        <label>
          <span className="font-medium">{form.source === 'jira' ? 'Project key' : 'Space key'}</span>
          <Input required value={form.key} onChange={(e) => set({ key: e.target.value })} placeholder={form.source === 'jira' ? 'e.g. PAY' : 'e.g. DOCS'} className="mt-1 block w-full" />
        </label>
        <label>
          <span className="font-medium">Hosting</span>
          <Select value={form.edition} onChange={(e) => set({ edition: e.target.value as ImportInput['edition'] })} className="mt-1 block w-full">
            <option value="cloud">Atlassian Cloud</option>
            <option value="datacenter">Data Center or Server</option>
          </Select>
        </label>
        <label>
          <span className="font-medium">Site</span>
          <Input
            required
            value={form.site}
            onChange={(e) => set({ site: e.target.value })}
            placeholder={dc ? (form.source === 'jira' ? 'https://jira.example.com' : 'https://wiki.example.com') : 'https://acme.atlassian.net'}
            className="mt-1 block w-full"
          />
        </label>
        <label>
          <span className="font-medium">{dc ? 'Username (optional)' : 'Atlassian account email'}</span>
          <Input
            required={!dc}
            type={dc ? 'text' : 'email'}
            value={form.email}
            onChange={(e) => set({ email: e.target.value })}
            placeholder={dc ? 'Leave empty for a personal access token' : undefined}
            className="mt-1 block w-full"
          />
        </label>
        <label>
          <span className="font-medium">{dc ? (form.email ? 'Password' : 'Personal access token') : 'API token'}</span>
          <Input required type="password" autoComplete="off" value={form.token} onChange={(e) => set({ token: e.target.value })} className="mt-1 block w-full" />
        </label>
        <label className="col-span-2">
          <span className="font-medium">Into space</span>
          <Select required value={form.spaceId} onChange={(e) => set({ spaceId: e.target.value })} className="mt-1 block w-full">
            <option value="">Choose a space…</option>
            {spaces.data?.spaces.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ({s.key})
              </option>
            ))}
          </Select>
        </label>
        <div className="col-span-2">
          <Button type="submit" disabled={start.isPending}>
            {start.isPending ? 'Connecting…' : 'Start import'}
          </Button>
          <ErrorText error={start.error} />
        </div>
      </form>
      <p className="mt-4 max-w-2xl text-xs text-slate-500">
        Issue types and statuses are matched by name; a missing issue type is added to the space. People are matched by email or name; anything they did
        is kept under your name when there is no match. Images and attachments are not copied yet.
      </p>

      <h2 className="mt-10 text-xl font-semibold tracking-tight">Recent imports</h2>
      {imports.data && imports.data.imports.length === 0 && <p className="mt-2 text-sm text-slate-500">No imports yet.</p>}
      <ul className="mt-3 space-y-3">
        {imports.data?.imports.map((i) => (
          <ImportRow key={i.id} run={i} />
        ))}
      </ul>
    </div>
  )
}

function ImportRow({ run }: { run: ImportRun }) {
  const [open, setOpen] = useState(false)
  const status = run.status === 'running' ? 'Running…' : run.status === 'done' ? 'Done' : 'Failed'
  return (
    <li className="rounded-lg border border-slate-200 bg-white p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span>
          <span className="font-medium">
            {sourceLabel[run.source]} {run.externalKey}
          </span>{' '}
          <span className="text-slate-500">
            from {run.site.replace(/^https?:\/\//, '')} into {run.spaceKey}, {new Date(run.startedAt).toLocaleString()}
          </span>
        </span>
        <span className={run.status === 'failed' ? 'text-red-700' : run.status === 'done' ? 'text-emerald-700' : 'text-slate-600'}>
          {status} {run.created} added, {run.skipped} already there
        </span>
      </div>
      {run.error && <p className="mt-1 text-red-700">{run.error}</p>}
      {run.warnings.length > 0 && (
        <div className="mt-1">
          <button type="button" onClick={() => setOpen(!open)} className="text-xs text-slate-600 hover:underline">
            {open ? 'Hide' : 'Show'} {run.warnings.length} {run.warnings.length === 1 ? 'note' : 'notes'}
          </button>
          {open && (
            <ul className="mt-1 list-disc pl-5 text-xs text-slate-600">
              {run.warnings.map((w, n) => (
                <li key={n}>{w}</li>
              ))}
            </ul>
          )}
        </div>
      )}
    </li>
  )
}
