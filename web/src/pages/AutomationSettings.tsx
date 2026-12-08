import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Copy, Plus, RotateCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type AutomationAction, type AutomationRule, type AutomationRun, type GitLabIntegration, type InboundWebhook, type WebhookDelivery } from '../lib/api'
import { workflowsQuery } from '../lib/items'

const triggerLabel: Record<string, string> = {
  'item.created': 'An item is created',
  'item.transitioned': 'An item changes status',
  'gitlab.branch.created': 'GitLab: a branch is created',
  'gitlab.mr.opened': 'GitLab: a merge request is opened',
  'gitlab.mr.merged': 'GitLab: a merge request is merged',
  'gitlab.mr.closed': 'GitLab: a merge request is closed',
  'gitlab.pipeline.failed': 'GitLab: a pipeline fails',
  'gitlab.pipeline.succeeded': 'GitLab: a pipeline succeeds',
  'webhook.received': 'Webhook: a call matches an item',
}

const actionLabel: Record<AutomationAction['type'], string> = {
  transition: 'Move to status',
  assign: 'Assign',
  add_label: 'Add label',
  comment: 'Comment',
  update: 'Update fields (JSON)',
}

function describe(a: AutomationAction): string {
  switch (a.type) {
    case 'transition':
      return `move to ${a.status}`
    case 'assign':
      return a.user === 'reporter' ? 'assign to reporter' : a.user === 'none' ? 'unassign' : 'assign user'
    case 'add_label':
      return `add label ${a.label}`
    case 'comment':
      return 'comment'
    default:
      return 'update fields'
  }
}

const rulesKey = (spaceKey: string) => ['spaces', spaceKey, 'automation']

export function AutomationRules({ spaceKey }: { spaceKey: string }) {
  const rules = useQuery({
    queryKey: [...rulesKey(spaceKey), 'rules'],
    queryFn: () => api<{ rules: AutomationRule[]; triggers: string[] }>(`/spaces/${spaceKey}/automation/rules`),
  })
  const runs = useQuery({
    queryKey: [...rulesKey(spaceKey), 'runs'],
    queryFn: () => api<{ runs: AutomationRun[] }>(`/spaces/${spaceKey}/automation/runs`),
  })
  const [open, setOpen] = useState<string | null>(null)
  if (!rules.data) return null
  const blank: AutomationRule = {
    id: '',
    spaceId: '',
    name: '',
    enabled: true,
    trigger: 'item.created',
    condition: '',
    toStatus: '',
    integrationId: null,
    event: '',
    actions: [{ type: 'add_label', label: '' }],
    createdAt: '',
    updatedAt: '',
  }
  return (
    <div className="space-y-6">
      <p className="text-sm text-slate-600">
        When something happens to an item, and the item matches the condition, ProWiki runs the actions. Conditions use the same query language as the
        item list.
      </p>
      <div className="space-y-2">
        {rules.data.rules.map((r) => (
          <div key={r.id} className="rounded-lg border border-slate-200 bg-white">
            <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === r.id} onClick={() => setOpen(open === r.id ? null : r.id)}>
              <span className={clsx('size-2 shrink-0 rounded-full', r.enabled ? 'bg-green-500' : 'bg-slate-300')} aria-label={r.enabled ? 'enabled' : 'disabled'} />
              <span className="font-medium">{r.name}</span>
              <span className="ml-auto truncate text-xs text-slate-500">
                {triggerLabel[r.trigger] ?? r.trigger}
                {r.event && ` · event ${r.event}`}
                {r.condition && ` · if ${r.condition}`} · {r.actions.map(describe).join(', ')}
              </span>
            </button>
            {open === r.id && <RuleForm key={r.id} spaceKey={spaceKey} initial={r} triggers={rules.data.triggers} onDone={() => setOpen(null)} />}
          </div>
        ))}
        <div className="rounded-lg border border-dashed border-slate-300 bg-white">
          {open === 'new' ? (
            <RuleForm spaceKey={spaceKey} initial={blank} triggers={rules.data.triggers} onDone={() => setOpen(null)} />
          ) : (
            <button type="button" className="flex w-full items-center gap-2 px-4 py-3 text-sm text-slate-600" onClick={() => setOpen('new')}>
              <Plus className="size-4" aria-hidden /> New rule
            </button>
          )}
        </div>
      </div>

      <section>
        <h3 className="text-sm font-semibold">Recent runs</h3>
        <div className="mt-2 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-left text-sm">
          <tbody>
            {runs.data?.runs.map((r) => (
              <tr key={r.id} className="border-t border-slate-100 first:border-0">
                <td className="px-3 py-1.5 whitespace-nowrap text-slate-500">{new Date(r.createdAt).toLocaleString()}</td>
                <td className="px-3 py-1.5">{r.ruleName}</td>
                <td className="px-3 py-1.5 font-mono text-xs">{r.itemKey}</td>
                <td className="px-3 py-1.5">
                  <span
                    className={clsx(
                      'rounded px-1.5 py-0.5 text-xs font-semibold',
                      r.outcome === 'done' && 'bg-green-100 text-green-800',
                      r.outcome === 'skipped' && 'bg-slate-100 text-slate-600',
                      r.outcome === 'failed' && 'bg-red-100 text-red-800',
                    )}
                  >
                    {r.outcome}
                  </span>
                </td>
                <td className="px-3 py-1.5 text-slate-600">{r.message}</td>
              </tr>
            ))}
            {runs.data?.runs.length === 0 && (
              <tr>
                <td className="px-3 py-3 text-slate-500">No rule has run yet.</td>
              </tr>
            )}
          </tbody>
        </table></div>
      </section>
    </div>
  )
}

function RuleForm({ spaceKey, initial, triggers, onDone }: { spaceKey: string; initial: AutomationRule; triggers: string[]; onDone: () => void }) {
  const qc = useQueryClient()
  const workflows = useQuery(workflowsQuery(spaceKey))
  const statuses = [...new Set(workflows.data?.flatMap((w) => w.statuses.map((s) => s.name)) ?? [])]
  const inbound = useQuery({
    queryKey: ['spaces', spaceKey, 'inbound-webhooks'],
    queryFn: () => api<{ webhooks: InboundWebhook[] }>(`/spaces/${spaceKey}/integrations/webhooks`),
  })
  const [r, setR] = useState<AutomationRule>(initial)
  const [patchText, setPatchText] = useState<Record<number, string>>({})
  const isNew = initial.id === ''
  const set = (p: Partial<AutomationRule>) => setR({ ...r, ...p })
  const setAction = (i: number, p: Partial<AutomationAction>) => set({ actions: r.actions.map((a, j) => (j === i ? { ...a, ...p } : a)) })
  const invalidate = () => qc.invalidateQueries({ queryKey: rulesKey(spaceKey) })
  const save = useMutation({
    mutationFn: () => {
      const actions = r.actions.map((a, i) => (a.type === 'update' ? { ...a, patch: JSON.parse(patchText[i] ?? JSON.stringify(a.patch ?? {})) } : a))
      // The server sets id and the timestamps; a new rule has empty ones, which don't parse as times.
      const { id: _id, createdAt: _created, updatedAt: _updated, ...rule } = r
      return api(isNew ? `/spaces/${spaceKey}/automation/rules` : `/spaces/${spaceKey}/automation/rules/${initial.id}`, {
        method: isNew ? 'POST' : 'PUT',
        body: JSON.stringify({ ...rule, actions }),
      })
    },
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/automation/rules/${initial.id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
  return (
    <div className="space-y-4 border-t border-slate-100 p-4 text-sm">
      <div className="grid gap-3 md:grid-cols-2">
        <label>
          Name
          <Input className="mt-1 w-full" value={r.name} onChange={(e) => set({ name: e.target.value })} />
        </label>
        <label className="flex items-end gap-2 pb-1.5">
          <input type="checkbox" checked={r.enabled} onChange={(e) => set({ enabled: e.target.checked })} /> Enabled
        </label>
        <label>
          When
          <Select className="mt-1 w-full" value={r.trigger} onChange={(e) => set({ trigger: e.target.value as AutomationRule['trigger'], toStatus: '', integrationId: null, event: '' })}>
            {triggers.map((t) => (
              <option key={t} value={t}>
                {triggerLabel[t] ?? t}
              </option>
            ))}
          </Select>
        </label>
        {r.trigger === 'item.transitioned' && (
          <label>
            To status (optional)
            <Select className="mt-1 w-full" value={r.toStatus} onChange={(e) => set({ toStatus: e.target.value })}>
              <option value="">Any status</option>
              {statuses.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </Select>
          </label>
        )}
        {r.trigger === 'webhook.received' && (
          <>
            <label>
              From webhook
              <Select className="mt-1 w-full" value={r.integrationId ?? ''} onChange={(e) => set({ integrationId: e.target.value || null })}>
                <option value="">Any incoming webhook</option>
                {inbound.data?.webhooks.map((w) => (
                  <option key={w.id} value={w.id}>
                    {w.name}
                  </option>
                ))}
              </Select>
            </label>
            <label>
              Event (optional)
              <Input className="mt-1 w-full" placeholder="e.g. resolved" value={r.event ?? ''} onChange={(e) => set({ event: e.target.value })} />
            </label>
          </>
        )}
        <label className="md:col-span-2">
          If the item matches (optional)
          <Input className="mt-1 w-full font-mono" placeholder="e.g. type = bug AND priority >= high" value={r.condition} onChange={(e) => set({ condition: e.target.value })} />
        </label>
      </div>
      <div>
        <h3 className="font-semibold">Then</h3>
        <ul className="mt-2 space-y-2">
          {r.actions.map((a, i) => (
            <li key={i} className="flex flex-wrap items-start gap-2">
              <Select aria-label="Action" value={a.type} onChange={(e) => setAction(i, { type: e.target.value as AutomationAction['type'] })} className="w-48">
                {(Object.keys(actionLabel) as AutomationAction['type'][]).map((t) => (
                  <option key={t} value={t}>
                    {actionLabel[t]}
                  </option>
                ))}
              </Select>
              {a.type === 'transition' && (
                <Select aria-label="Status" value={a.status ?? ''} onChange={(e) => setAction(i, { status: e.target.value })} className="w-48">
                  <option value="">Choose a status…</option>
                  {statuses.map((s) => (
                    <option key={s}>{s}</option>
                  ))}
                </Select>
              )}
              {a.type === 'assign' && (
                <Select aria-label="Assignee" value={a.user ?? ''} onChange={(e) => setAction(i, { user: e.target.value })} className="w-48">
                  <option value="">Choose…</option>
                  <option value="reporter">The reporter</option>
                  <option value="none">Nobody (unassign)</option>
                </Select>
              )}
              {a.type === 'add_label' && <Input aria-label="Label" value={a.label ?? ''} onChange={(e) => setAction(i, { label: e.target.value })} className="w-48" />}
              {a.type === 'comment' && (
                <textarea
                  aria-label="Comment text"
                  className="min-h-16 flex-1 rounded-md border border-slate-300 px-3 py-1.5"
                  placeholder="Text; {{url}}, {{ref}}, {{title}} and {{user}} come from GitLab events, webhook variables by their names"
                  value={a.text ?? ''}
                  onChange={(e) => setAction(i, { text: e.target.value })}
                />
              )}
              {a.type === 'update' && (
                <Input
                  aria-label="Patch"
                  className="flex-1 font-mono"
                  placeholder='{"priority":"high"}'
                  value={patchText[i] ?? (a.patch ? JSON.stringify(a.patch) : '')}
                  onChange={(e) => setPatchText({ ...patchText, [i]: e.target.value })}
                />
              )}
              <Button variant="danger" aria-label="Remove action" onClick={() => set({ actions: r.actions.filter((_, j) => j !== i) })}>
                <Trash2 className="size-4" aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
        <Button variant="secondary" className="mt-2" onClick={() => set({ actions: [...r.actions, { type: 'comment', text: '' }] })}>
          <Plus className="size-4" aria-hidden /> Add action
        </Button>
      </div>
      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()}>{isNew ? 'Create rule' : 'Save'}</Button>
        <Button variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {!isNew && (
          <Button variant="danger" className="ml-auto" onClick={() => remove.mutate()}>
            <Trash2 className="size-4" aria-hidden /> Delete rule
          </Button>
        )}
      </div>
    </div>
  )
}

// ---- GitLab ----

export function GitLabSettings({ spaceKey }: { spaceKey: string }) {
  const qc = useQueryClient()
  const key = ['spaces', spaceKey, 'gitlab']
  const list = useQuery({ queryKey: key, queryFn: () => api<{ integrations: GitLabIntegration[] }>(`/spaces/${spaceKey}/integrations/gitlab`) })
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [created, setCreated] = useState<GitLabIntegration | null>(null)
  const create = useMutation({
    mutationFn: () => api<GitLabIntegration>(`/spaces/${spaceKey}/integrations/gitlab`, { method: 'POST', body: JSON.stringify({ name, url }) }),
    onSuccess: (g) => {
      setCreated(g)
      setName('')
      setUrl('')
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey] })
    },
  })
  const remove = useMutation({
    mutationFn: (id: string) => api(`/spaces/${spaceKey}/integrations/gitlab/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  })
  return (
    <div className="space-y-6 text-sm">
      <p className="text-slate-600">
        Connect a GitLab project or group. Mention item keys such as <code>{spaceKey}-12</code> in branch names, merge requests or commit messages, and
        ProWiki links them to the item and runs the GitLab automation rules: start work when a branch or merge request appears, finish on merge, and
        comment when a pipeline fails.
      </p>
      {created?.secret && (
        <div className="rounded-lg border border-amber-300 bg-amber-50 p-4" role="status">
          <p className="font-semibold">Add this webhook in GitLab: Settings › Webhooks.</p>
          <p className="mt-1">Tick Push events, Merge request events and Pipeline events. The secret token is shown only now.</p>
          <CopyRow label="URL" value={created.webhookUrl} />
          <CopyRow label="Secret token" value={created.secret} />
          <Button variant="secondary" className="mt-2" onClick={() => setCreated(null)}>
            Done
          </Button>
        </div>
      )}
      {list.data?.integrations.map((g) => (
        <div key={g.id} className="rounded-lg border border-slate-200 bg-white p-4">
          <div className="flex items-center gap-2">
            <span className="font-medium">{g.name}</span>
            {g.url && (
              <a href={g.url} target="_blank" rel="noreferrer noopener" className="text-brand-700 hover:underline">
                {g.url}
              </a>
            )}
            <Button variant="danger" className="ml-auto" onClick={() => window.confirm(`Disconnect ${g.name}? Links on items stay.`) && remove.mutate(g.id)}>
              <Trash2 className="size-4" aria-hidden /> Disconnect
            </Button>
          </div>
          <CopyRow label="Webhook URL" value={g.webhookUrl} />
          <Deliveries base={`/spaces/${spaceKey}/integrations/gitlab/${g.id}`} queryKey={['spaces', spaceKey, 'gitlab', g.id, 'deliveries']} />
        </div>
      ))}
      <div className="rounded-lg border border-dashed border-slate-300 bg-white p-4">
        <h3 className="font-semibold">Connect GitLab</h3>
        <div className="mt-2 flex flex-wrap gap-2">
          <Input aria-label="Name" placeholder="Name, e.g. webshop" value={name} onChange={(e) => setName(e.target.value)} className="w-56" />
          <Input aria-label="GitLab URL" placeholder="https://gitlab.example.com/group/project" value={url} onChange={(e) => setUrl(e.target.value)} className="min-w-72 flex-1" />
          <Button onClick={() => create.mutate()} disabled={create.isPending}>
            Connect
          </Button>
        </div>
        <ErrorText error={create.error ?? remove.error} />
      </div>
    </div>
  )
}

export function CopyRow({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="mt-2 flex items-center gap-2">
      <span className="w-28 shrink-0 text-slate-500">{label}</span>
      <code className="min-w-0 flex-1 truncate rounded bg-slate-100 px-2 py-1">{value}</code>
      <Button
        variant="secondary"
        aria-label={`Copy ${label}`}
        onClick={() => {
          void navigator.clipboard?.writeText(value)
          setCopied(true)
        }}
      >
        <Copy className="size-4" aria-hidden /> {copied ? 'Copied' : 'Copy'}
      </Button>
    </div>
  )
}

const deliveryClass: Record<WebhookDelivery['status'], string> = {
  pending: 'bg-blue-100 text-blue-800',
  processed: 'bg-green-100 text-green-800',
  ignored: 'bg-slate-100 text-slate-600',
  failed: 'bg-red-100 text-red-800',
}

/** The delivery log of an inbound integration at base (its API path). */
export function Deliveries({ base, queryKey: key }: { base: string; queryKey: string[] }) {
  const qc = useQueryClient()
  const list = useQuery({
    queryKey: key,
    queryFn: () => api<{ deliveries: WebhookDelivery[] }>(`${base}/deliveries`),
    refetchInterval: 10_000,
  })
  const replay = useMutation({
    mutationFn: (id: string) => api(`${base}/deliveries/${id}/replay`, { method: 'POST' }),
    onSuccess: () => setTimeout(() => qc.invalidateQueries({ queryKey: key }), 1500),
  })
  return (
    <div className="mt-4">
      <h4 className="text-xs font-semibold text-slate-500 uppercase">Recent deliveries</h4>
      <div className="mt-1 overflow-x-auto"><table className="w-full text-left">
        <tbody>
          {list.data?.deliveries.map((d) => (
            <tr key={d.id} className="border-t border-slate-100">
              <td className="py-1.5 pr-3 whitespace-nowrap text-slate-500">{new Date(d.receivedAt).toLocaleString()}</td>
              <td className="py-1.5 pr-3 whitespace-nowrap">{d.event || '—'}</td>
              <td className="py-1.5 pr-3">
                <span className={clsx('rounded px-1.5 py-0.5 text-xs font-semibold', deliveryClass[d.status])}>{d.status}</span>
              </td>
              <td className="py-1.5 pr-3 text-slate-600">{d.result}</td>
              <td className="py-1.5 text-right">
                <Button variant="secondary" aria-label="Replay delivery" onClick={() => replay.mutate(d.id)}>
                  <RotateCw className="size-3.5" aria-hidden />
                </Button>
              </td>
            </tr>
          ))}
          {list.data?.deliveries.length === 0 && (
            <tr>
              <td className="py-2 text-slate-500">Nothing received yet.</td>
            </tr>
          )}
        </tbody>
      </table></div>
    </div>
  )
}
