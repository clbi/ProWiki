import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { TrackerConnection, TrackerInput } from '../lib/api.gen'
import { itemTypesQuery } from '../lib/items'
import { providerLabel } from '../lib/trackers'

type Provider = TrackerInput['provider']

const hints: Record<Provider, { base: string; project: string; token: string }> = {
  gitlab: {
    base: 'https://gitlab.com, or your own GitLab server',
    project: 'group/project',
    token: 'A project or personal access token with the api scope.',
  },
  github: {
    base: 'https://api.github.com, or https://github.example.com/api/v3 for GitHub Enterprise Server',
    project: 'owner/repository',
    token: 'A fine-grained token with read and write access to issues of the repository.',
  },
  'azure-devops': {
    base: 'https://dev.azure.com/your-organization',
    project: 'Project name',
    token: 'A personal access token with Work Items (read and write).',
  },
}

/** Space admin settings for syncing items to GitLab, GitHub or Azure DevOps issues. */
export function TrackerSettings({ spaceKey }: { spaceKey: string }) {
  const key = ['spaces', spaceKey, 'trackers']
  const list = useQuery({ queryKey: key, queryFn: () => api<{ connections: TrackerConnection[]; secretKeySet: boolean }>(`/spaces/${spaceKey}/trackers`) })
  const [open, setOpen] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  return (
    <section className="space-y-3 text-sm">
      <div>
        <h2 className="text-base font-semibold">Issue sync</h2>
        <p className="mt-1 text-slate-600">
          Send stories to the issue tracker your developers use. ProWiki creates the issue, keeps its title, description and labels up to date, closes it
          when the item is done, and moves the item to done when the issue is closed there (checked every two minutes).
        </p>
      </div>
      {list.data && !list.data.secretKeySet && (
        <p role="status" className="rounded-lg border border-amber-300 bg-amber-50 p-3">
          Set the environment variable PROWIKI_SECRET_KEY on the server to store access tokens. See the deployment guide.
        </p>
      )}
      {list.data?.connections.map((c) => (
        <div key={c.id} className="rounded-lg border border-slate-200 bg-white">
          <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === c.id} onClick={() => setOpen(open === c.id ? null : c.id)}>
            <span className={clsx('size-2 shrink-0 rounded-full', c.lastError ? 'bg-red-500' : c.enabled ? 'bg-green-500' : 'bg-slate-300')} aria-hidden />
            <span className="font-medium">{c.name}</span>
            <span className="text-slate-500">{providerLabel[c.provider]}</span>
            <span className="ml-auto text-xs text-slate-500">
              {c.linked} synced {c.linked === 1 ? 'item' : 'items'}
              {c.autoTypes.length > 0 && `, new ${c.autoTypes.join(', ')} sent automatically`}
            </span>
          </button>
          {c.lastError && <p className="px-4 pb-3 text-red-700">{c.lastError}</p>}
          {open === c.id && (
            <div className="border-t border-slate-100 p-4">
              <TrackerForm spaceKey={spaceKey} initial={c} onDone={() => setOpen(null)} />
            </div>
          )}
        </div>
      ))}
      {adding ? (
        <div className="rounded-lg border border-slate-200 bg-white p-4">
          <TrackerForm spaceKey={spaceKey} onDone={() => setAdding(false)} />
        </div>
      ) : (
        <Button variant="secondary" onClick={() => setAdding(true)} disabled={list.data && !list.data.secretKeySet}>
          Connect a project
        </Button>
      )}
    </section>
  )
}

function TrackerForm({ spaceKey, initial, onDone }: { spaceKey: string; initial?: TrackerConnection; onDone: () => void }) {
  const qc = useQueryClient()
  const types = useQuery(itemTypesQuery(spaceKey))
  const [form, setForm] = useState<TrackerInput>({
    provider: initial?.provider ?? 'gitlab',
    name: initial?.name ?? '',
    baseUrl: initial?.baseUrl ?? '',
    project: initial?.project ?? '',
    workItemType: initial?.workItemType ?? '',
    token: '',
    autoTypes: initial?.autoTypes ?? [],
    enabled: initial?.enabled ?? true,
  })
  const set = (p: Partial<TrackerInput>) => setForm((f) => ({ ...f, ...p }))
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'trackers'] })
  const save = useMutation({
    mutationFn: () =>
      api(initial ? `/spaces/${spaceKey}/trackers/${initial.id}` : `/spaces/${spaceKey}/trackers`, {
        method: initial ? 'PUT' : 'POST',
        body: JSON.stringify(form),
      }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/trackers/${initial?.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const h = hints[form.provider]
  const toggleType = (k: string) => set({ autoTypes: form.autoTypes.includes(k) ? form.autoTypes.filter((t) => t !== k) : [...form.autoTypes, k] })
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
      className="grid max-w-2xl grid-cols-2 gap-3"
    >
      <label>
        <span className="font-medium">Tracker</span>
        <Select value={form.provider} disabled={!!initial} onChange={(e) => set({ provider: e.target.value as Provider })} className="mt-1 block w-full">
          <option value="gitlab">GitLab</option>
          <option value="github">GitHub</option>
          <option value="azure-devops">Azure DevOps</option>
        </Select>
      </label>
      <label>
        <span className="font-medium">Name</span>
        <Input value={form.name} onChange={(e) => set({ name: e.target.value })} placeholder="Defaults to the project" className="mt-1 block w-full" />
      </label>
      <label className="col-span-2">
        <span className="font-medium">{form.provider === 'azure-devops' ? 'Organization URL' : 'Server'}</span>
        <Input value={form.baseUrl} disabled={!!initial} required={form.provider === 'azure-devops'} onChange={(e) => set({ baseUrl: e.target.value })} placeholder={h.base} className="mt-1 block w-full" />
      </label>
      <label>
        <span className="font-medium">{form.provider === 'github' ? 'Repository' : 'Project'}</span>
        <Input value={form.project} disabled={!!initial} required onChange={(e) => set({ project: e.target.value })} placeholder={h.project} className="mt-1 block w-full" />
      </label>
      {form.provider === 'azure-devops' ? (
        <label>
          <span className="font-medium">Work item type</span>
          <Input value={form.workItemType} disabled={!!initial} onChange={(e) => set({ workItemType: e.target.value })} placeholder="User Story" className="mt-1 block w-full" />
        </label>
      ) : (
        <span />
      )}
      <div className="col-span-2">
        <label>
          <span className="font-medium">Access token</span>
          <Input
            type="password"
            autoComplete="off"
            required={!initial}
            value={form.token}
            onChange={(e) => set({ token: e.target.value })}
            placeholder={initial ? 'Leave empty to keep the current token' : ''}
            className="mt-1 block w-full"
          />
        </label>
        <span className="mt-1 block text-xs text-slate-500">{h.token} It is stored encrypted.</span>
      </div>
      <fieldset className="col-span-2">
        <legend className="font-medium">Send new items automatically</legend>
        <div className="mt-1 flex flex-wrap gap-3">
          {types.data?.map((t) => (
            <label key={t.key} className="flex items-center gap-1.5">
              <input type="checkbox" checked={form.autoTypes.includes(t.key)} onChange={() => toggleType(t.key)} />
              {t.name}
            </label>
          ))}
        </div>
        <span className="mt-1 block text-xs text-slate-500">Other items are sent from the item page with Create issue.</span>
      </fieldset>
      {initial && (
        <label className="col-span-2 flex items-center gap-2">
          <input type="checkbox" checked={form.enabled ?? true} onChange={(e) => set({ enabled: e.target.checked })} />
          Sync is on
        </label>
      )}
      <div className="col-span-2 flex items-center gap-2">
        <Button type="submit" disabled={save.isPending}>
          {save.isPending ? 'Checking…' : initial ? 'Save' : 'Connect'}
        </Button>
        <Button type="button" variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {initial && (
          <Button type="button" variant="secondary" className="ml-auto text-red-700" onClick={() => remove.mutate()}>
            Disconnect
          </Button>
        )}
      </div>
      <div className="col-span-2">
        <ErrorText error={save.error ?? remove.error} />
      </div>
    </form>
  )
}
