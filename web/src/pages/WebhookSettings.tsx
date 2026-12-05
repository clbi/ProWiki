import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { Plus, RotateCw, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api, type InboundWebhook, type OutboundSend, type OutboundWebhook, type WebhookMapping } from '../lib/api'
import { itemTypesQuery } from '../lib/items'
import { fieldsToText, textToFields } from '../lib/webhooks'
import { CopyRow, Deliveries } from './AutomationSettings'

/** Space admin settings for generic inbound and outbound webhooks. */
export function WebhookSettings({ spaceKey }: { spaceKey: string }) {
  return (
    <div className="space-y-10 text-sm">
      <Incoming spaceKey={spaceKey} />
      <Outgoing spaceKey={spaceKey} />
    </div>
  )
}

// ---- incoming ----

function Incoming({ spaceKey }: { spaceKey: string }) {
  const key = ['spaces', spaceKey, 'inbound-webhooks']
  const list = useQuery({ queryKey: key, queryFn: () => api<{ webhooks: InboundWebhook[] }>(`/spaces/${spaceKey}/integrations/webhooks`) })
  const [open, setOpen] = useState<string | null>(null)
  const [created, setCreated] = useState<InboundWebhook | null>(null)
  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">Incoming webhooks</h2>
        <p className="mt-1 text-slate-600">
          Let other tools tell ProWiki that something happened, for example an incident, a support ticket or a form. ProWiki finds the item from the
          payload, by an item key such as <code>{spaceKey}-12</code> or by a custom field, and runs the automation rules for{' '}
          <em>Webhook: a call matches an item</em>. It can also create the item when nothing matches.
        </p>
      </div>
      {created?.secret && (
        <div className="rounded-lg border border-amber-300 bg-amber-50 p-4" role="status">
          <p className="font-semibold">Send JSON with POST to this URL, with the secret in the X-ProWiki-Token header.</p>
          <p className="mt-1">If the sender cannot set headers, add ?token=… to the URL. The secret is shown only now.</p>
          <CopyRow label="URL" value={created.webhookUrl} />
          <CopyRow label="Secret" value={created.secret} />
          <Button variant="secondary" className="mt-2" onClick={() => setCreated(null)}>
            Done
          </Button>
        </div>
      )}
      {list.data?.webhooks.map((w) => (
        <div key={w.id} className="rounded-lg border border-slate-200 bg-white">
          <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === w.id} onClick={() => setOpen(open === w.id ? null : w.id)}>
            <span className={clsx('size-2 shrink-0 rounded-full', w.enabled ? 'bg-green-500' : 'bg-slate-300')} aria-label={w.enabled ? 'enabled' : 'disabled'} />
            <span className="font-medium">{w.name}</span>
            <span className="ml-auto truncate text-xs text-slate-500">{describeMapping(w.mapping)}</span>
          </button>
          {open === w.id && (
            <div className="border-t border-slate-100 p-4">
              <CopyRow label="Webhook URL" value={w.webhookUrl} />
              <InboundForm spaceKey={spaceKey} initial={w} onDone={() => setOpen(null)} />
              <Deliveries base={`/spaces/${spaceKey}/integrations/webhooks/${w.id}`} queryKey={[...key, w.id, 'deliveries']} />
            </div>
          )}
        </div>
      ))}
      <div className="rounded-lg border border-dashed border-slate-300 bg-white">
        {open === 'new' ? (
          <div className="p-4">
            <InboundForm
              spaceKey={spaceKey}
              onDone={(w) => {
                setOpen(null)
                if (w) setCreated(w)
              }}
            />
          </div>
        ) : (
          <button type="button" className="flex w-full items-center gap-2 px-4 py-3 text-slate-600" onClick={() => setOpen('new')}>
            <Plus className="size-4" aria-hidden /> New incoming webhook
          </button>
        )}
      </div>
    </section>
  )
}

function describeMapping(m: WebhookMapping): string {
  const parts = []
  if (m.itemKey) parts.push(`key from ${m.itemKey}`)
  if (m.matchField) parts.push(`${m.matchField} = ${m.matchPath}`)
  if (m.create) parts.push(`creates ${m.create.type}`)
  return parts.join(' · ')
}

function InboundForm({ spaceKey, initial, onDone }: { spaceKey: string; initial?: InboundWebhook; onDone: (created?: InboundWebhook) => void }) {
  const qc = useQueryClient()
  const types = useQuery(itemTypesQuery(spaceKey))
  const m = initial?.mapping ?? {}
  const [name, setName] = useState(initial?.name ?? '')
  const [enabled, setEnabled] = useState(initial?.enabled ?? true)
  const [event, setEvent] = useState(m.event ?? '')
  const [itemKey, setItemKey] = useState(m.itemKey ?? '')
  const [matchField, setMatchField] = useState(m.matchField ?? '')
  const [matchPath, setMatchPath] = useState(m.matchPath ?? '')
  const [fields, setFields] = useState(fieldsToText(m.fields))
  const [create, setCreate] = useState(!!m.create)
  const [createType, setCreateType] = useState(m.create?.type ?? '')
  const [createTitle, setCreateTitle] = useState(m.create?.title ?? '')
  const [createEvents, setCreateEvents] = useState((m.create?.events ?? []).join(', '))
  const [createField, setCreateField] = useState(m.create?.field ?? '')
  const customFields = [...new Set(types.data?.flatMap((t) => t.fields.map((f) => f.key)) ?? [])]
  const isNew = !initial
  const save = useMutation({
    mutationFn: () => {
      const mapping: WebhookMapping = {
        event,
        itemKey,
        matchField,
        matchPath,
        fields: textToFields(fields),
        create: create
          ? {
              type: createType || types.data?.[0]?.key || '',
              title: createTitle,
              events: createEvents
                .split(',')
                .map((e) => e.trim())
                .filter(Boolean),
              field: createField,
            }
          : null,
      }
      return api<InboundWebhook>(isNew ? `/spaces/${spaceKey}/integrations/webhooks` : `/spaces/${spaceKey}/integrations/webhooks/${initial.id}`, {
        method: isNew ? 'POST' : 'PUT',
        body: JSON.stringify({ name, enabled, mapping }),
      })
    },
    onSuccess: (w) => {
      qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'inbound-webhooks'] })
      onDone(isNew ? w : undefined)
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/integrations/webhooks/${initial?.id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'inbound-webhooks'] }),
  })
  return (
    <div className="mt-3 space-y-4">
      <p className="text-slate-500">
        Paths point into the JSON body with dots, and numbers for list positions: <code>issue.key</code>, <code>labels.0.name</code>.
      </p>
      <div className="grid gap-3 md:grid-cols-2">
        <label>
          Name
          <Input className="mt-1 w-full" placeholder="e.g. PagerDuty" value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="flex items-end gap-2 pb-1.5">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} /> Enabled
        </label>
        <label>
          Item key path
          <Input className="mt-1 w-full font-mono" placeholder="e.g. ticket.summary" value={itemKey} onChange={(e) => setItemKey(e.target.value)} />
          <span className="mt-1 block text-xs text-slate-500">The value may hold a key anywhere in its text, like a title that mentions {spaceKey}-12.</span>
        </label>
        <label>
          Event path (optional)
          <Input className="mt-1 w-full font-mono" placeholder="e.g. action" value={event} onChange={(e) => setEvent(e.target.value)} />
          <span className="mt-1 block text-xs text-slate-500">Rules can run on one event only, such as resolved.</span>
        </label>
        <label>
          Or match custom field
          <Select className="mt-1 w-full" value={matchField} onChange={(e) => setMatchField(e.target.value)}>
            <option value="">No field match</option>
            {customFields.map((f) => (
              <option key={f}>{f}</option>
            ))}
          </Select>
        </label>
        <label>
          …against the value at
          <Input className="mt-1 w-full font-mono" placeholder="e.g. incident.id" value={matchPath} onChange={(e) => setMatchPath(e.target.value)} disabled={!matchField} />
        </label>
        <label className="md:col-span-2">
          Variables for rules, one per line
          <textarea
            className="mt-1 min-h-20 w-full rounded-md border border-slate-300 px-3 py-1.5 font-mono"
            placeholder={'title = incident.title\nseverity = incident.severity'}
            value={fields}
            onChange={(e) => setFields(e.target.value)}
          />
          <span className="mt-1 block text-xs text-slate-500">
            Use them in rule actions as {'{{title}}'}, for example in a comment, a status or a field update.
          </span>
        </label>
      </div>
      <fieldset className="rounded-lg border border-slate-200 p-3">
        <legend className="px-1">
          <label className="flex items-center gap-2 font-medium">
            <input type="checkbox" checked={create} onChange={(e) => setCreate(e.target.checked)} /> Create an item when nothing matches
          </label>
        </legend>
        {create && (
          <div className="grid gap-3 md:grid-cols-2">
            <label>
              Type
              <Select className="mt-1 w-full" value={createType} onChange={(e) => setCreateType(e.target.value)}>
                {types.data?.map((t) => (
                  <option key={t.key} value={t.key}>
                    {t.name}
                  </option>
                ))}
              </Select>
            </label>
            <label>
              Title
              <Input className="mt-1 w-full" placeholder="e.g. Incident: {{title}}" value={createTitle} onChange={(e) => setCreateTitle(e.target.value)} />
            </label>
            <label>
              Only for events (optional)
              <Input className="mt-1 w-full" placeholder="e.g. opened, triggered" value={createEvents} onChange={(e) => setCreateEvents(e.target.value)} />
            </label>
            <label>
              Store the matched value in
              <Select className="mt-1 w-full" value={createField} onChange={(e) => setCreateField(e.target.value)} disabled={!matchField}>
                <option value="">Nothing</option>
                {customFields.map((f) => (
                  <option key={f}>{f}</option>
                ))}
              </Select>
            </label>
          </div>
        )}
      </fieldset>
      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()} disabled={save.isPending}>
          {isNew ? 'Create webhook' : 'Save'}
        </Button>
        <Button variant="secondary" onClick={() => onDone()}>
          Cancel
        </Button>
        {!isNew && (
          <Button
            variant="danger"
            className="ml-auto"
            onClick={() => window.confirm(`Delete ${initial.name}? Rules limited to it are deleted too.`) && remove.mutate()}
          >
            <Trash2 className="size-4" aria-hidden /> Delete webhook
          </Button>
        )}
      </div>
    </div>
  )
}

// ---- outgoing ----

const eventLabel: Record<string, string> = {
  'item.created': 'Item created',
  'item.updated': 'Item updated',
  'item.transitioned': 'Item changed status',
  'item.commented': 'Comment added',
  'item.deleted': 'Item deleted',
  'page.created': 'Page created',
  'page.updated': 'Page updated',
}

function Outgoing({ spaceKey }: { spaceKey: string }) {
  const key = ['spaces', spaceKey, 'outbound-webhooks']
  const list = useQuery({ queryKey: key, queryFn: () => api<{ webhooks: OutboundWebhook[]; events: string[] }>(`/spaces/${spaceKey}/webhooks`) })
  const [open, setOpen] = useState<string | null>(null)
  const events = list.data?.events ?? []
  return (
    <section className="space-y-3">
      <div>
        <h2 className="text-base font-semibold">Outgoing webhooks</h2>
        <p className="mt-1 text-slate-600">
          Send events from this space to another system. Each call is a JSON POST signed with the webhook's secret in{' '}
          <code>X-ProWiki-Signature</code> (<code>t=…,v1=…</code>, HMAC-SHA256 of <code>t.body</code>). Failed calls are retried for about 20 minutes. Pages
          with view restrictions are never sent.
        </p>
      </div>
      {list.data?.webhooks.map((w) => (
        <div key={w.id} className="rounded-lg border border-slate-200 bg-white">
          <button type="button" className="flex w-full items-center gap-3 px-4 py-3 text-left" aria-expanded={open === w.id} onClick={() => setOpen(open === w.id ? null : w.id)}>
            <span className={clsx('size-2 shrink-0 rounded-full', w.enabled ? 'bg-green-500' : 'bg-slate-300')} aria-label={w.enabled ? 'enabled' : 'disabled'} />
            <span className="font-medium">{w.name}</span>
            <span className="ml-auto truncate text-xs text-slate-500">
              {w.url} · {w.events.length} {w.events.length === 1 ? 'event' : 'events'}
            </span>
          </button>
          {open === w.id && (
            <div className="border-t border-slate-100 p-4">
              <CopyRow label="Signing secret" value={w.secret} />
              <OutboundForm spaceKey={spaceKey} events={events} initial={w} onDone={() => setOpen(null)} />
              <Sends spaceKey={spaceKey} webhook={w} />
            </div>
          )}
        </div>
      ))}
      <div className="rounded-lg border border-dashed border-slate-300 bg-white">
        {open === 'new' ? (
          <div className="p-4">
            <OutboundForm spaceKey={spaceKey} events={events} onDone={(id) => setOpen(id ?? null)} />
          </div>
        ) : (
          <button type="button" className="flex w-full items-center gap-2 px-4 py-3 text-slate-600" onClick={() => setOpen('new')}>
            <Plus className="size-4" aria-hidden /> New outgoing webhook
          </button>
        )}
      </div>
    </section>
  )
}

function OutboundForm({ spaceKey, events, initial, onDone }: { spaceKey: string; events: string[]; initial?: OutboundWebhook; onDone: (id?: string) => void }) {
  const qc = useQueryClient()
  const [name, setName] = useState(initial?.name ?? '')
  const [url, setUrl] = useState(initial?.url ?? '')
  const [chosen, setChosen] = useState<string[]>(initial?.events ?? ['item.created', 'item.transitioned'])
  const [enabled, setEnabled] = useState(initial?.enabled ?? true)
  const isNew = !initial
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'outbound-webhooks'] })
  const save = useMutation({
    mutationFn: () =>
      api<OutboundWebhook>(isNew ? `/spaces/${spaceKey}/webhooks` : `/spaces/${spaceKey}/webhooks/${initial.id}`, {
        method: isNew ? 'POST' : 'PUT',
        body: JSON.stringify({ name, url, events: chosen, enabled }),
      }),
    onSuccess: (w) => {
      invalidate()
      onDone(isNew ? w.id : undefined)
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/webhooks/${initial?.id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
  return (
    <div className="mt-3 space-y-4">
      <div className="grid gap-3 md:grid-cols-2">
        <label>
          Name
          <Input className="mt-1 w-full" placeholder="e.g. Data warehouse" value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="flex items-end gap-2 pb-1.5">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} /> Enabled
        </label>
        <label className="md:col-span-2">
          URL
          <Input className="mt-1 w-full" placeholder="https://example.com/hooks/prowiki" value={url} onChange={(e) => setUrl(e.target.value)} />
        </label>
      </div>
      <fieldset>
        <legend className="font-medium">Events</legend>
        <div className="mt-1 grid gap-1 sm:grid-cols-2 md:grid-cols-4">
          {events.map((e) => (
            <label key={e} className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={chosen.includes(e)}
                onChange={(ev) => setChosen(ev.target.checked ? [...chosen, e] : chosen.filter((x) => x !== e))}
              />
              {eventLabel[e] ?? e}
            </label>
          ))}
        </div>
      </fieldset>
      <ErrorText error={save.error ?? remove.error} />
      <div className="flex gap-2">
        <Button onClick={() => save.mutate()} disabled={save.isPending}>
          {isNew ? 'Create webhook' : 'Save'}
        </Button>
        <Button variant="secondary" onClick={() => onDone()}>
          Cancel
        </Button>
        {!isNew && (
          <Button variant="danger" className="ml-auto" onClick={() => window.confirm(`Delete ${initial.name}?`) && remove.mutate()}>
            <Trash2 className="size-4" aria-hidden /> Delete webhook
          </Button>
        )}
      </div>
    </div>
  )
}

const sendClass: Record<OutboundSend['status'], string> = {
  pending: 'bg-blue-100 text-blue-800',
  retrying: 'bg-amber-100 text-amber-800',
  sent: 'bg-green-100 text-green-800',
  failed: 'bg-red-100 text-red-800',
}

function Sends({ spaceKey, webhook }: { spaceKey: string; webhook: OutboundWebhook }) {
  const qc = useQueryClient()
  const key = ['spaces', spaceKey, 'outbound-webhooks', webhook.id, 'sends']
  const base = `/spaces/${spaceKey}/webhooks/${webhook.id}`
  const list = useQuery({ queryKey: key, queryFn: () => api<{ sends: OutboundSend[] }>(`${base}/sends`), refetchInterval: 5_000 })
  const [shown, setShown] = useState<string | null>(null)
  const refresh = () => setTimeout(() => qc.invalidateQueries({ queryKey: key }), 1500)
  const ping = useMutation({ mutationFn: () => api(`${base}/ping`, { method: 'POST' }), onSuccess: refresh })
  const retry = useMutation({ mutationFn: (id: string) => api(`${base}/sends/${id}/retry`, { method: 'POST' }), onSuccess: refresh })
  return (
    <div className="mt-4">
      <div className="flex items-center">
        <h4 className="text-xs font-semibold text-slate-500 uppercase">Recent events</h4>
        <Button variant="secondary" className="ml-auto" onClick={() => ping.mutate()} disabled={ping.isPending}>
          <Send className="size-3.5" aria-hidden /> Send test event
        </Button>
      </div>
      <ErrorText error={ping.error ?? retry.error} />
      <div className="mt-1 overflow-x-auto"><table className="w-full text-left">
        <tbody>
          {list.data?.sends.map((s) => (
            <tr key={s.id} className="border-t border-slate-100 align-top">
              <td className="py-1.5 pr-3 whitespace-nowrap text-slate-500">{new Date(s.createdAt).toLocaleString()}</td>
              <td className="py-1.5 pr-3 whitespace-nowrap">
                <button type="button" className="text-brand-700 hover:underline" onClick={() => setShown(shown === s.id ? null : s.id)}>
                  {s.event}
                </button>
                {shown === s.id && <pre className="mt-1 max-h-64 max-w-xl overflow-auto rounded bg-slate-50 p-2 text-xs">{JSON.stringify(s.payload, null, 2)}</pre>}
              </td>
              <td className="py-1.5 pr-3">
                <span className={clsx('rounded px-1.5 py-0.5 text-xs font-semibold', sendClass[s.status])}>{s.status}</span>
              </td>
              <td className="py-1.5 pr-3 text-slate-600">
                {s.responseCode && <span className="font-mono">{s.responseCode} </span>}
                {s.lastError}
                {s.attempts > 1 && <span className="text-slate-400"> · {s.attempts} tries</span>}
              </td>
              <td className="py-1.5 text-right">
                {s.status === 'failed' && (
                  <Button variant="secondary" aria-label="Retry" onClick={() => retry.mutate(s.id)}>
                    <RotateCw className="size-3.5" aria-hidden />
                  </Button>
                )}
              </td>
            </tr>
          ))}
          {list.data?.sends.length === 0 && (
            <tr>
              <td className="py-2 text-slate-500">Nothing sent yet.</td>
            </tr>
          )}
        </tbody>
      </table></div>
    </div>
  )
}
