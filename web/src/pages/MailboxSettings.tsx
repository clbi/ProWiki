import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import clsx from 'clsx'
import { useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { Mailbox, MailboxConfig, MailboxInput } from '../lib/api.gen'
import { itemTypesQuery } from '../lib/items'

const kindLabel: Record<Mailbox['kind'], string> = { imap: 'IMAP and SMTP', graph: 'Exchange Online (Microsoft Graph)' }

const emptyConfig: MailboxConfig = {
  imapHost: '',
  imapPort: 0,
  imapTls: '',
  username: '',
  folder: '',
  smtpHost: '',
  smtpPort: 0,
  smtpTls: '',
  smtpUsername: '',
  tenantId: '',
  clientId: '',
}

/** Space admin settings for the mailboxes support tickets come from. */
export function MailboxSettings({ spaceKey }: { spaceKey: string }) {
  const qc = useQueryClient()
  const key = ['spaces', spaceKey, 'mailboxes']
  const list = useQuery({ queryKey: key, queryFn: () => api<{ mailboxes: Mailbox[]; secretKeySet: boolean }>(`/spaces/${spaceKey}/mailboxes`) })
  const [open, setOpen] = useState<string | null>(null)
  const [adding, setAdding] = useState(false)
  const poll = useMutation({
    mutationFn: (id: string) => api<{ received: number; mailbox: Mailbox }>(`/spaces/${spaceKey}/mailboxes/${id}/poll`, { method: 'POST' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  })
  return (
    <section className="space-y-3 text-sm">
      <div>
        <h2 className="text-base font-semibold">Mailboxes</h2>
        <p className="mt-1 text-slate-600">
          Email to a connected mailbox becomes a ticket, checked every minute. When the customer answers, the email joins the ticket's conversation, and replies
          written on the ticket are sent from the mailbox. Only mail that arrives after you connect becomes tickets.
        </p>
      </div>
      {list.data && !list.data.secretKeySet && (
        <p role="status" className="rounded-lg border border-amber-300 bg-amber-50 p-3">
          Set the environment variable PROWIKI_SECRET_KEY on the server to store mailbox passwords. See the deployment guide.
        </p>
      )}
      {list.data?.mailboxes.map((m) => (
        <div key={m.id} className="rounded-lg border border-slate-200 bg-white">
          <button
            type="button"
            className="flex w-full items-center gap-3 px-4 py-3 text-left"
            aria-expanded={open === m.id}
            onClick={() => setOpen(open === m.id ? null : m.id)}
          >
            <span className={clsx('size-2 shrink-0 rounded-full', m.lastError ? 'bg-red-500' : m.enabled ? 'bg-green-500' : 'bg-slate-300')} aria-hidden />
            <span className="font-medium">{m.address}</span>
            <span className="text-slate-500">{kindLabel[m.kind]}</span>
            <span className="ml-auto text-xs text-slate-500">
              {m.tickets} {m.tickets === 1 ? 'ticket' : 'tickets'}
              {m.lastPolledAt && `, checked ${new Date(m.lastPolledAt).toLocaleTimeString()}`}
            </span>
          </button>
          {m.lastError && <p className="px-4 pb-3 text-red-700">{m.lastError}</p>}
          {open === m.id && (
            <div className="border-t border-slate-100 p-4">
              <div className="mb-3 flex items-center gap-2">
                <Button variant="secondary" onClick={() => poll.mutate(m.id)} disabled={poll.isPending}>
                  {poll.isPending ? 'Checking…' : 'Check for mail now'}
                </Button>
                {poll.data && poll.variables === m.id && (
                  <span className="text-slate-600">
                    {poll.data.mailbox.lastError
                      ? 'Could not read the mailbox.'
                      : `${poll.data.received} new ${poll.data.received === 1 ? 'email' : 'emails'}.`}
                  </span>
                )}
                <ErrorText error={poll.error} />
              </div>
              <MailboxForm spaceKey={spaceKey} initial={m} onDone={() => setOpen(null)} />
            </div>
          )}
        </div>
      ))}
      {adding ? (
        <div className="rounded-lg border border-slate-200 bg-white p-4">
          <MailboxForm spaceKey={spaceKey} onDone={() => setAdding(false)} />
        </div>
      ) : (
        <Button variant="secondary" onClick={() => setAdding(true)} disabled={list.data && !list.data.secretKeySet}>
          Connect a mailbox
        </Button>
      )}
    </section>
  )
}

function MailboxForm({ spaceKey, initial, onDone }: { spaceKey: string; initial?: Mailbox; onDone: () => void }) {
  const qc = useQueryClient()
  const types = useQuery(itemTypesQuery(spaceKey))
  const [form, setForm] = useState<MailboxInput>({
    kind: initial?.kind ?? 'imap',
    name: initial?.name ?? '',
    address: initial?.address ?? '',
    config: initial?.config ?? emptyConfig,
    password: '',
    smtpPassword: '',
    clientSecret: '',
    itemType: initial?.itemType ?? 'ticket',
    signature: initial?.signature ?? '',
    enabled: initial?.enabled ?? true,
  })
  const set = (p: Partial<MailboxInput>) => setForm((f) => ({ ...f, ...p }))
  const setC = (p: Partial<MailboxConfig>) => setForm((f) => ({ ...f, config: { ...f.config, ...p } }))
  const invalidate = () => qc.invalidateQueries({ queryKey: ['spaces', spaceKey, 'mailboxes'] })
  const save = useMutation({
    mutationFn: () =>
      api(initial ? `/spaces/${spaceKey}/mailboxes/${initial.id}` : `/spaces/${spaceKey}/mailboxes`, {
        method: initial ? 'PUT' : 'POST',
        body: JSON.stringify(form),
      }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const remove = useMutation({
    mutationFn: () => api(`/spaces/${spaceKey}/mailboxes/${initial?.id}`, { method: 'DELETE' }),
    onSuccess: () => {
      invalidate()
      onDone()
    },
  })
  const keep = initial ? 'Leave empty to keep the current one' : ''
  const c = form.config
  const port = (v: string) => (v === '' ? 0 : Number(v))
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
      className="grid max-w-2xl grid-cols-2 gap-3"
    >
      <label>
        <span className="font-medium">Connection</span>
        <Select value={form.kind} disabled={!!initial} onChange={(e) => set({ kind: e.target.value as Mailbox['kind'] })} className="mt-1 block w-full">
          <option value="imap">{kindLabel.imap}</option>
          <option value="graph">{kindLabel.graph}</option>
        </Select>
      </label>
      <label>
        <span className="font-medium">Email address</span>
        <Input
          type="email"
          required
          value={form.address}
          onChange={(e) => set({ address: e.target.value })}
          placeholder="support@example.com"
          className="mt-1 block w-full"
        />
      </label>
      <label>
        <span className="font-medium">Sender name</span>
        <Input value={form.name} onChange={(e) => set({ name: e.target.value })} placeholder="Example Support" className="mt-1 block w-full" />
      </label>
      <label>
        <span className="font-medium">New tickets are</span>
        <Select value={form.itemType} onChange={(e) => set({ itemType: e.target.value })} className="mt-1 block w-full">
          {types.data?.map((t) => (
            <option key={t.key} value={t.key}>
              {t.name}
            </option>
          ))}
        </Select>
      </label>

      {form.kind === 'imap' ? (
        <>
          <label>
            <span className="font-medium">IMAP server</span>
            <Input
              required
              value={c.imapHost}
              onChange={(e) => setC({ imapHost: e.target.value })}
              placeholder="imap.example.com"
              className="mt-1 block w-full"
            />
          </label>
          <div className="grid grid-cols-2 gap-2">
            <label>
              <span className="font-medium">Port</span>
              <Input
                type="number"
                value={c.imapPort || ''}
                onChange={(e) => setC({ imapPort: port(e.target.value) })}
                placeholder="993"
                className="mt-1 block w-full"
              />
            </label>
            <label>
              <span className="font-medium">Encryption</span>
              <Select value={c.imapTls || 'tls'} onChange={(e) => setC({ imapTls: e.target.value as MailboxConfig['imapTls'] })} className="mt-1 block w-full">
                <option value="tls">TLS</option>
                <option value="starttls">STARTTLS</option>
                {c.imapTls === 'none' && <option value="none">None (test servers)</option>}
              </Select>
            </label>
          </div>
          <label>
            <span className="font-medium">User name</span>
            <Input value={c.username} onChange={(e) => setC({ username: e.target.value })} placeholder="The email address" className="mt-1 block w-full" />
          </label>
          <label>
            <span className="font-medium">Password</span>
            <Input
              type="password"
              autoComplete="off"
              required={!initial}
              value={form.password}
              onChange={(e) => set({ password: e.target.value })}
              placeholder={keep}
              className="mt-1 block w-full"
            />
          </label>
          <label>
            <span className="font-medium">Folder</span>
            <Input value={c.folder} onChange={(e) => setC({ folder: e.target.value })} placeholder="INBOX" className="mt-1 block w-full" />
          </label>
          <span />
          <label>
            <span className="font-medium">SMTP server</span>
            <Input
              required
              value={c.smtpHost}
              onChange={(e) => setC({ smtpHost: e.target.value })}
              placeholder="smtp.example.com"
              className="mt-1 block w-full"
            />
          </label>
          <div className="grid grid-cols-2 gap-2">
            <label>
              <span className="font-medium">Port</span>
              <Input
                type="number"
                value={c.smtpPort || ''}
                onChange={(e) => setC({ smtpPort: port(e.target.value) })}
                placeholder="587"
                className="mt-1 block w-full"
              />
            </label>
            <label>
              <span className="font-medium">Encryption</span>
              <Select
                value={c.smtpTls || 'starttls'}
                onChange={(e) => setC({ smtpTls: e.target.value as MailboxConfig['smtpTls'] })}
                className="mt-1 block w-full"
              >
                <option value="starttls">STARTTLS</option>
                <option value="tls">TLS</option>
                {c.smtpTls === 'none' && <option value="none">None (test servers)</option>}
              </Select>
            </label>
          </div>
          <label>
            <span className="font-medium">SMTP user name</span>
            <Input value={c.smtpUsername} onChange={(e) => setC({ smtpUsername: e.target.value })} placeholder="Same as IMAP" className="mt-1 block w-full" />
          </label>
          <label>
            <span className="font-medium">SMTP password</span>
            <Input
              type="password"
              autoComplete="off"
              value={form.smtpPassword}
              onChange={(e) => set({ smtpPassword: e.target.value })}
              placeholder="Same as IMAP"
              className="mt-1 block w-full"
            />
          </label>
          <p className="col-span-2 text-xs text-slate-500">
            For Gmail and Microsoft 365 accounts with two-step sign-in, use an app password. Passwords are stored encrypted.
          </p>
        </>
      ) : (
        <>
          <label>
            <span className="font-medium">Directory (tenant) id</span>
            <Input required value={c.tenantId} onChange={(e) => setC({ tenantId: e.target.value })} className="mt-1 block w-full" />
          </label>
          <label>
            <span className="font-medium">Application (client) id</span>
            <Input required value={c.clientId} onChange={(e) => setC({ clientId: e.target.value })} className="mt-1 block w-full" />
          </label>
          <label className="col-span-2">
            <span className="font-medium">Client secret</span>
            <Input
              type="password"
              autoComplete="off"
              required={!initial}
              value={form.clientSecret}
              onChange={(e) => set({ clientSecret: e.target.value })}
              placeholder={keep}
              className="mt-1 block w-full"
            />
          </label>
          <p className="col-span-2 text-xs text-slate-500">
            Register an app in Entra ID and give it the application permissions Mail.ReadWrite and Mail.Send (with admin consent). Limit it to the support
            mailbox with an application access policy in Exchange Online. The secret is stored encrypted.
          </p>
        </>
      )}

      <label className="col-span-2">
        <span className="font-medium">Signature</span>
        <textarea
          value={form.signature}
          onChange={(e) => set({ signature: e.target.value })}
          rows={3}
          placeholder={'Best regards,\nExample Support'}
          className="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 focus:border-brand-500 focus:ring-1 focus:ring-brand-500 focus:outline-none"
        />
        <span className="mt-1 block text-xs text-slate-500">Added below every reply.</span>
      </label>
      {initial && (
        <label className="col-span-2 flex items-center gap-2">
          <input type="checkbox" checked={form.enabled ?? true} onChange={(e) => set({ enabled: e.target.checked })} />
          Read and send mail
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
