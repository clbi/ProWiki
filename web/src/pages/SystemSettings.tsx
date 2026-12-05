import { useMutation } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { type FormEvent, type ReactNode, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { api } from '../lib/api'
import type { SystemSettings as Settings } from '../lib/api.gen'
import { type SystemSettingsPatchInput as Patch, useSaveSystemSettings, useSystemSettings } from '../lib/systemSettings'

/** Superadmin page for settings that otherwise need environment variables and a restart. */
export function SystemSettings() {
  const settings = useSystemSettings()
  if (settings.error) return <ErrorText error={settings.error} />
  if (!settings.data) return null
  const s = settings.data
  return (
    <div className="mx-auto max-w-3xl">
      <h1 className="text-2xl font-semibold tracking-tight">System settings</h1>
      <p className="mt-2 text-slate-600">
        Changes take effect at once, without a restart, and are recorded in the audit log. A setting that is fixed by an environment variable on the server
        is shown but cannot be changed here; remove the variable to manage it in ProWiki.
      </p>
      {!s.secretsEnabled && (
        <p className="mt-4 rounded-md bg-amber-50 px-3 py-2 text-sm text-amber-900">
          Set <code>PROWIKI_SECRET_KEY</code> on the server to save passwords and API keys. They are stored encrypted with that key.
        </p>
      )}
      <General s={s} />
      <Email s={s} />
      <section className="mt-8 rounded-lg border border-slate-200 bg-white p-5">
        <h2 className="text-lg font-semibold">AI</h2>
        <p className="mt-1 text-sm text-slate-600">
          The model provider, its API key, the assistant and the MCP server are set on the{' '}
          <Link to="/settings/ai" className="text-brand-600 hover:underline">
            AI settings
          </Link>{' '}
          page.
        </p>
      </section>
    </div>
  )
}

function Locked({ s, name }: { s: Settings; name: string }) {
  const env = s.locked[name]
  if (!env) return null
  return (
    <span className="ml-2 rounded bg-slate-100 px-1.5 py-0.5 text-xs font-normal text-slate-600" title="Fixed by an environment variable on the server">
      Set by <code>{env}</code>
    </span>
  )
}

function Field({ label, help, children }: { label: ReactNode; help?: string; children: ReactNode }) {
  return (
    <label className="block">
      <span className="text-sm font-medium">{label}</span>
      <div className="mt-1">{children}</div>
      {help && <span className="mt-1 block text-xs text-slate-500">{help}</span>}
    </label>
  )
}

function General({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const [defaultRole, setRole] = useState(s.defaultRole)
  const [members, setMembers] = useState(s.membersCanCreateSpaces)
  const [hours, setHours] = useState(String(Math.round((s.sessionTtlMinutes / 60) * 100) / 100))
  const [maxMb, setMaxMb] = useState(String(s.attachmentMaxMb))
  const [digest, setDigest] = useState(String(s.digestHour))
  const [saved, setSaved] = useState(false)
  const lock = (n: string) => Boolean(s.locked[n])

  function submit(e: FormEvent) {
    e.preventDefault()
    const patch: Patch = {}
    if (!lock('defaultRole')) patch.defaultRole = defaultRole
    if (!lock('membersCanCreateSpaces')) patch.membersCanCreateSpaces = members
    if (!lock('sessionTtlMinutes')) patch.sessionTtlMinutes = Math.round(Number(hours) * 60)
    if (!lock('attachmentMaxMb')) patch.attachmentMaxMb = Number(maxMb)
    if (!lock('digestHour')) patch.digestHour = Number(digest)
    setSaved(false)
    save.mutate(patch, { onSuccess: () => setSaved(true) })
  }

  return (
    <form onSubmit={submit} className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="General settings">
      <h2 className="text-lg font-semibold">General</h2>
      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Field label={<>Role of new users<Locked s={s} name="defaultRole" /></>} help="Given at first sign-in and to users created by SCIM.">
          <Select value={defaultRole} disabled={lock('defaultRole')} onChange={(e) => setRole(e.target.value as Settings['defaultRole'])} className="w-full">
            <option value="member">Member</option>
            <option value="guest">Guest</option>
          </Select>
        </Field>
        <Field label={<>Session length (hours)<Locked s={s} name="sessionTtlMinutes" /></>} help="How long a browser session lasts without activity.">
          <Input type="number" min={0.1} step="any" value={hours} disabled={lock('sessionTtlMinutes')} onChange={(e) => setHours(e.target.value)} className="w-full" />
        </Field>
        <Field label={<>Largest attachment (MB)<Locked s={s} name="attachmentMaxMb" /></>}>
          <Input type="number" min={1} max={5120} value={maxMb} disabled={lock('attachmentMaxMb')} onChange={(e) => setMaxMb(e.target.value)} className="w-full" />
        </Field>
        <Field label={<>Daily digest hour<Locked s={s} name="digestHour" /></>} help="Hour of day, in the server's time zone, for daily email digests.">
          <Input type="number" min={0} max={23} value={digest} disabled={lock('digestHour')} onChange={(e) => setDigest(e.target.value)} className="w-full" />
        </Field>
      </div>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input type="checkbox" checked={members} disabled={lock('membersCanCreateSpaces')} onChange={(e) => setMembers(e.target.checked)} />
        <span>
          Members can create spaces
          <Locked s={s} name="membersCanCreateSpaces" />
        </span>
      </label>
      <div className="mt-4 flex items-center gap-3">
        <Button type="submit" disabled={save.isPending}>
          Save
        </Button>
        {saved && <span className="text-sm text-green-700">Saved.</span>}
        <ErrorText error={save.error} />
      </div>
    </form>
  )
}

function Email({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const locked = Boolean(s.locked.smtp)
  const [m, setM] = useState({ host: s.smtp.host, port: s.smtp.host ? String(s.smtp.port) : '', username: s.smtp.username, from: s.smtp.from, tls: s.smtp.tls })
  const [password, setPassword] = useState('')
  const [clearPassword, setClearPassword] = useState(false)
  const [saved, setSaved] = useState(false)
  const [to, setTo] = useState('')
  const test = useMutation({
    mutationFn: () => api<{ to: string }>('/admin/system-settings/test-email', { method: 'POST', body: JSON.stringify({ to }) }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    setSaved(false)
    test.reset()
    save.mutate(
      {
        smtp: {
          host: m.host,
          port: Number(m.port) || 0,
          username: m.username,
          from: m.from,
          tls: m.tls,
          password: password ? password : clearPassword ? '' : null,
        },
      },
      {
        onSuccess: () => {
          setSaved(true)
          setPassword('')
          setClearPassword(false)
        },
      },
    )
  }

  return (
    <form onSubmit={submit} className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="Email settings">
      <h2 className="text-lg font-semibold">
        Email (SMTP)
        <Locked s={s} name="smtp" />
      </h2>
      <p className="mt-1 text-sm text-slate-600">
        Used for notifications, digests, invites and password resets. Leave the server empty to turn email off.
        {locked && ' The SMTP settings come from PROWIKI_SMTP_* variables on the server.'}
      </p>
      <fieldset disabled={locked} className="mt-4 grid gap-4 sm:grid-cols-2">
        <Field label="Server">
          <Input value={m.host} onChange={(e) => setM({ ...m, host: e.target.value })} placeholder="smtp.example.com" className="w-full" />
        </Field>
        <div className="grid grid-cols-2 gap-3">
          <Field label="Security">
            <Select value={m.tls} onChange={(e) => setM({ ...m, tls: e.target.value as Settings['smtp']['tls'] })} className="w-full">
              <option value="starttls">STARTTLS</option>
              <option value="tls">TLS</option>
              <option value="none">None</option>
            </Select>
          </Field>
          <Field label="Port">
            <Input
              type="number"
              value={m.port}
              onChange={(e) => setM({ ...m, port: e.target.value })}
              placeholder={m.tls === 'tls' ? '465' : '587'}
              className="w-full"
            />
          </Field>
        </div>
        <Field label="Sender address">
          <Input value={m.from} onChange={(e) => setM({ ...m, from: e.target.value })} placeholder="ProWiki <wiki@example.com>" className="w-full" />
        </Field>
        <Field label="Username">
          <Input value={m.username} onChange={(e) => setM({ ...m, username: e.target.value })} autoComplete="off" className="w-full" />
        </Field>
        <Field label="Password" help={s.smtp.passwordSet ? 'A password is saved. Type a new one to replace it.' : undefined}>
          <Input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete="new-password"
            placeholder={s.smtp.passwordSet ? '••••••••' : ''}
            disabled={!s.secretsEnabled}
            className="w-full"
          />
        </Field>
        {s.smtp.passwordSet && (
          <label className="flex items-center gap-2 self-center text-sm">
            <input type="checkbox" checked={clearPassword} onChange={(e) => setClearPassword(e.target.checked)} />
            Remove the saved password
          </label>
        )}
      </fieldset>
      {!locked && (
        <div className="mt-4 flex items-center gap-3">
          <Button type="submit" disabled={save.isPending}>
            Save
          </Button>
          {saved && <span className="text-sm text-green-700">Saved.</span>}
          <ErrorText error={save.error} />
        </div>
      )}
      {s.smtp.host && (
        <div className="mt-5 border-t border-slate-100 pt-4">
          <p className="text-sm font-medium">Send a test email</p>
          <div className="mt-2 flex flex-wrap items-center gap-3">
            <Input type="email" value={to} onChange={(e) => setTo(e.target.value)} placeholder="Your own address" className="w-72" aria-label="Test email address" />
            <Button type="button" variant="secondary" disabled={test.isPending} onClick={() => test.mutate()}>
              Send test
            </Button>
            {test.data && <span className="text-sm text-green-700">Sent to {test.data.to}.</span>}
            <ErrorText error={test.error} />
          </div>
        </div>
      )}
    </form>
  )
}
