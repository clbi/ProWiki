import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { type FormEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import { Button, ErrorText, Input, Select } from '../components/ui'
import { BackupSettings } from './BackupSettings'
import { ScheduledTasks } from './ScheduledTasks'
import { defaultAccent, applyAccent } from '../lib/accent'
import { api } from '../lib/api'
import { defaultAppName, defaultLogo, logoTypes, maxLogoBytes, readAsDataURL } from '../lib/branding'
import { spaceTypesQuery } from '../lib/spaces'
import type {
  IdentityProvider,
  IdentityProviderInput,
  S3Settings,
  SharePointSettings,
  StorageBackend,
  StorageMigration,
  SystemSettings as Settings,
} from '../lib/api.gen'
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
      <Appearance s={s} />
      <General s={s} />
      <SignIn s={s} />
      <Email s={s} />
      <Storage s={s} />
      <BackupSettings s={s} />
      <ScheduledTasks />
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

/** The app name and logo in the top left corner, on the sign-in page and in the browser tab, and the accent colour. */
function Appearance({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const [name, setName] = useState(s.appName)
  const [accent, setAccent] = useState(s.accentColor)
  const accentLocked = Boolean(s.locked.accentColor)
  // Shows a picked colour across the app before it is saved, and the saved one again on leaving.
  const savedAccent = useRef(s.accentColor)
  useEffect(() => {
    savedAccent.current = s.accentColor
  }, [s.accentColor])
  useEffect(() => applyAccent(accent), [accent])
  useEffect(() => () => applyAccent(savedAccent.current), [])
  const [logo, setLogo] = useState<string | null>(null) // a new logo, as data URL
  const [problem, setProblem] = useState('')
  const [saved, setSaved] = useState('')
  const nameLocked = Boolean(s.locked.appName)
  const logoLocked = Boolean(s.locked.logo)
  const preview = logo ?? (s.logoUrl || defaultLogo)

  async function pick(file: File | undefined) {
    setProblem('')
    if (!file) return
    if (!logoTypes.includes(file.type)) return setProblem('Choose a PNG, JPEG, GIF, WebP or SVG image.')
    if (file.size > maxLogoBytes) return setProblem(`The logo can be at most ${maxLogoBytes / 1024} KB.`)
    setLogo(await readAsDataURL(file))
  }

  function run(patch: Patch, done: string, after?: () => void) {
    setSaved('')
    save.mutate(patch, {
      onSuccess: () => {
        setSaved(done)
        after?.()
      },
    })
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const patch: Patch = {}
    const trimmed = name.trim()
    if (!nameLocked) {
      if (trimmed === '' || trimmed === defaultAppName) patch.reset = ['appName']
      else patch.appName = trimmed
    }
    if (!logoLocked && logo) patch.logo = logo
    if (!accentLocked && accent !== s.accentColor) {
      if (accent === '') patch.reset = [...(patch.reset ?? []), 'accentColor']
      else patch.accentColor = accent
    }
    run(patch, 'Saved.', () => {
      setLogo(null)
      setName(trimmed === defaultAppName ? '' : trimmed)
    })
  }

  return (
    <form onSubmit={submit} className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="Name, logo and colour">
      <h2 className="text-lg font-semibold">Name, logo and colour</h2>
      <p className="mt-1 text-sm text-slate-600">Shown in the top left corner, on the sign-in page and in the browser tab. Leave the name empty for {defaultAppName}.</p>
      <div className="mt-4 grid gap-4 sm:grid-cols-2">
        <Field label={<>Name<Locked s={s} name="appName" /></>} help="At most 40 characters.">
          <Input value={name} maxLength={40} placeholder={defaultAppName} disabled={nameLocked} onChange={(e) => setName(e.target.value)} className="w-full" />
        </Field>
        <div>
          <span className="text-sm font-medium">
            Logo
            <Locked s={s} name="logo" />
          </span>
          <div className="mt-1 flex items-center gap-3">
            <div className="flex h-12 w-24 items-center justify-center rounded-md border border-slate-200 bg-slate-50 p-1.5">
              <img src={preview} alt="Logo preview" className="max-h-full max-w-full object-contain" />
            </div>
            {!logoLocked && (
              <div className="flex flex-col items-start gap-1 text-sm">
                <label className="cursor-pointer font-medium text-brand-600 hover:underline">
                  {s.logoUrl || logo ? 'Change image' : 'Upload image'}
                  <input type="file" accept={logoTypes.join(',')} className="sr-only" onChange={(e) => void pick(e.target.files?.[0])} />
                </label>
                {(s.logoUrl || logo) && (
                  <button
                    type="button"
                    className="text-slate-600 hover:underline"
                    onClick={() => (logo ? setLogo(null) : run({ logo: '' }, 'Logo removed.'))}
                  >
                    {logo ? 'Undo' : 'Use the default logo'}
                  </button>
                )}
              </div>
            )}
          </div>
          <span className="mt-1 block text-xs text-slate-500">PNG, SVG, JPEG, GIF or WebP, at most 512 KB. A square or wide image works best.</span>
          {problem && <span className="mt-1 block text-xs text-red-700">{problem}</span>}
        </div>
        <div>
          <span className="text-sm font-medium">
            Accent colour
            <Locked s={s} name="accentColor" />
          </span>
          <div className="mt-1 flex items-center gap-3 text-sm">
            <input
              type="color"
              aria-label="Accent colour"
              value={accent || defaultAccent}
              disabled={accentLocked}
              onChange={(e) => setAccent(e.target.value.toLowerCase())}
              className="h-9 w-14 cursor-pointer rounded-md border border-slate-300 bg-white p-0.5 disabled:cursor-not-allowed"
            />
            <span className="rounded-md bg-brand-600 px-2.5 py-1 font-medium text-white">Button</span>
            <span className="rounded-md bg-brand-50 px-2.5 py-1 font-medium text-brand-700">Selected</span>
            {!accentLocked && accent !== '' && (
              <button type="button" className="whitespace-nowrap text-slate-600 hover:underline" onClick={() => setAccent('')}>
                Use the default colour
              </button>
            )}
          </div>
          <span className="mt-1 block text-xs text-slate-500">
            Buttons, links and highlights take this colour&apos;s hue. Their lightness stays fixed so text remains easy to read.
          </span>
        </div>
      </div>
      <div className="mt-4 flex items-center gap-3">
        <Button type="submit" disabled={save.isPending || (nameLocked && logoLocked && accentLocked)}>
          Save
        </Button>
        {saved && <span className="text-sm text-green-700">{saved}</span>}
        <ErrorText error={save.error} />
      </div>
    </form>
  )
}

function General({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const qc = useQueryClient()
  const types = useQuery(spaceTypesQuery)
  const [defaultRole, setRole] = useState(s.defaultRole)
  const [members, setMembers] = useState(s.membersCanCreateSpaces)
  const [disabledTypes, setDisabledTypes] = useState(s.disabledSpaceTypes)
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
    if (!lock('disabledSpaceTypes')) patch.disabledSpaceTypes = disabledTypes
    if (!lock('sessionTtlMinutes')) patch.sessionTtlMinutes = Math.round(Number(hours) * 60)
    if (!lock('attachmentMaxMb')) patch.attachmentMaxMb = Number(maxMb)
    if (!lock('digestHour')) patch.digestHour = Number(digest)
    setSaved(false)
    save.mutate(patch, {
      onSuccess: () => {
        setSaved(true)
        qc.invalidateQueries({ queryKey: spaceTypesQuery.queryKey })
      },
    })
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
      <fieldset className="mt-4">
        <legend className="text-sm font-medium">
          Space types users can create
          <Locked s={s} name="disabledSpaceTypes" />
        </legend>
        <p className="mt-1 text-xs text-slate-500">
          Turned-off types are hidden when users create a space. Superadmins can still create them, and existing spaces keep working.
        </p>
        <div className="mt-2 grid gap-2 sm:grid-cols-2">
          {types.data?.map((t) => (
            <label key={t.key} className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={!disabledTypes.includes(t.key)}
                disabled={lock('disabledSpaceTypes')}
                onChange={(e) => setDisabledTypes((d) => (e.target.checked ? d.filter((k) => k !== t.key) : [...d, t.key]))}
              />
              {t.name}
            </label>
          ))}
        </div>
      </fieldset>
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

function SignIn({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const qc = useQueryClient()
  const [editing, setEditing] = useState<IdentityProvider | 'new'>()
  const remove = useMutation({
    mutationFn: (id: string) => api<Settings>(`/admin/system-settings/providers/${id}`, { method: 'DELETE' }),
    onSuccess: (r) => qc.setQueryData(['system-settings'], r),
  })
  const locked = Boolean(s.locked.localAccounts)
  return (
    <section className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="Sign-in settings">
      <h2 className="text-lg font-semibold">Sign-in</h2>
      <p className="mt-1 text-sm text-slate-600">
        How people sign in. Changes apply to the next sign-in; people who are signed in stay signed in.
      </p>
      <label className="mt-4 flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={save.isPending ? Boolean(save.variables?.localAccounts) : s.localAccounts}
          disabled={locked || save.isPending}
          onChange={(e) => save.mutate({ localAccounts: e.target.checked })}
        />
        <span>
          Email and password sign-in (local accounts)
          <Locked s={s} name="localAccounts" />
        </span>
      </label>
      <ErrorText error={save.error} />

      <h3 className="mt-5 text-sm font-semibold">Identity providers (OpenID Connect)</h3>
      {s.providers.length === 0 ? (
        <p className="mt-1 text-sm text-slate-500">None yet. Add Microsoft Entra ID, Keycloak or another OpenID Connect provider.</p>
      ) : (
        <ul className="mt-2 divide-y divide-slate-100 rounded-md border border-slate-200">
          {s.providers.map((p) => (
            <li key={p.id} className="flex flex-wrap items-start gap-3 px-3 py-2 text-sm">
              <div className="min-w-0 flex-1">
                <div className="font-medium">
                  {p.name}
                  <span className="ml-2 rounded bg-slate-100 px-1.5 text-xs font-normal text-slate-600">{typeLabel[p.type]}</span>
                  {p.graphSync && <span className="ml-1 rounded bg-slate-100 px-1.5 text-xs font-normal text-slate-600">Graph sync</span>}
                  {p.fromEnv && (
                    <span className="ml-1 rounded bg-slate-100 px-1.5 text-xs font-normal text-slate-600">
                      Set by <code>PROWIKI_OIDC_{p.id.toUpperCase()}_*</code>
                    </span>
                  )}
                </div>
                <div className="truncate text-xs text-slate-500">{p.issuer}</div>
                <div className="text-xs text-slate-500">
                  Redirect URI: <code className="select-all">{p.callbackUrl}</code>
                </div>
              </div>
              {!p.fromEnv && (
                <div className="flex gap-1">
                  <Button type="button" variant="secondary" onClick={() => setEditing(p)}>
                    Edit
                  </Button>
                  <Button type="button" variant="danger" disabled={remove.isPending} onClick={() => remove.mutate(p.id)}>
                    Remove
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      <ErrorText error={remove.error} />
      {editing ? (
        <ProviderForm
          key={editing === 'new' ? 'new' : editing.id}
          initial={editing === 'new' ? undefined : editing}
          secretsEnabled={s.secretsEnabled}
          taken={s.providers.map((p) => p.id)}
          onDone={() => setEditing(undefined)}
        />
      ) : (
        <Button type="button" variant="secondary" className="mt-3" onClick={() => setEditing('new')}>
          Add identity provider
        </Button>
      )}
    </section>
  )
}

const typeLabel: Record<IdentityProvider['type'], string> = { entra: 'Microsoft Entra ID', keycloak: 'Keycloak', generic: 'OpenID Connect' }

function ProviderForm({
  initial,
  secretsEnabled,
  taken,
  onDone,
}: {
  initial?: IdentityProvider
  secretsEnabled: boolean
  taken: string[]
  onDone: () => void
}) {
  const qc = useQueryClient()
  const [type, setType] = useState<IdentityProvider['type']>(initial?.type ?? 'entra')
  const freeId = (base: string) => {
    let n = 1
    while (taken.includes(n === 1 ? base : `${base}_${n}`)) n++
    return n === 1 ? base : `${base}_${n}`
  }
  const [id, setId] = useState(initial?.id ?? freeId('entra'))
  const [idEdited, setIdEdited] = useState(false)
  const [f, setF] = useState({
    name: initial?.name ?? '',
    issuer: initial?.issuer ?? '',
    tenantId: initial?.tenantId ?? '',
    clientId: initial?.clientId ?? '',
    groupsClaim: initial?.groupsClaim ?? '',
    scopes: initial?.scopes.join(' ') ?? '',
    graphSync: initial?.graphSync ?? false,
    // null follows the default for the type: trusted for Entra only.
    trustEmail: (initial?.trustEmail ?? null) as boolean | null,
  })
  const trustEmail = f.trustEmail ?? type === 'entra'
  const [secret, setSecret] = useState('')
  const save = useMutation({
    mutationFn: () => {
      const body: IdentityProviderInput = {
        type,
        name: f.name,
        issuer: type === 'entra' && f.tenantId ? '' : f.issuer,
        tenantId: type === 'entra' ? f.tenantId : '',
        clientId: f.clientId,
        clientSecret: secret || (initial ? null : ''),
        groupsClaim: f.groupsClaim,
        scopes: f.scopes.split(/[\s,]+/).filter(Boolean),
        graphSync: type === 'entra' && f.graphSync,
        trustEmail,
      }
      return api<Settings>(`/admin/system-settings/providers/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(body) })
    },
    onSuccess: (r) => {
      qc.setQueryData(['system-settings'], r)
      onDone()
    },
  })
  const issuer = type === 'entra' && f.tenantId ? `https://login.microsoftonline.com/${f.tenantId}/v2.0` : f.issuer
  const check = useMutation({
    mutationFn: () => api<{ ok: boolean; error?: string }>('/admin/system-settings/providers/check', { method: 'POST', body: JSON.stringify({ issuer }) }),
  })
  const idTaken = !initial && taken.includes(id)

  function changeType(t: IdentityProvider['type']) {
    setType(t)
    if (!initial && !idEdited) setId(freeId(t === 'generic' ? 'sso' : t))
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }

  return (
    <form onSubmit={submit} className="mt-4 rounded-md border border-slate-200 bg-slate-50 p-4" aria-label="Identity provider">
      <h4 className="text-sm font-semibold">{initial ? `Edit ${initial.name}` : 'Add identity provider'}</h4>
      <div className="mt-3 grid gap-4 sm:grid-cols-2">
        <Field label="Type">
          <Select value={type} onChange={(e) => changeType(e.target.value as IdentityProvider['type'])} className="w-full">
            <option value="entra">Microsoft Entra ID</option>
            <option value="keycloak">Keycloak</option>
            <option value="generic">Other OpenID Connect provider</option>
          </Select>
        </Field>
        <Field label="Id" help="Short name used in the redirect URI. Lowercase letters, digits and underscores.">
          <Input value={id} disabled={Boolean(initial)} onChange={(e) => {
              setIdEdited(true)
              setId(e.target.value.toLowerCase())
            }} className="w-full" required />
        </Field>
        <Field label="Button text on the login page">
          <Input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder={typeLabel[type]} className="w-full" />
        </Field>
        {type === 'entra' ? (
          <Field label="Directory (tenant) id">
            <Input value={f.tenantId} onChange={(e) => setF({ ...f, tenantId: e.target.value })} placeholder="00000000-0000-…" className="w-full" />
          </Field>
        ) : (
          <Field label="Issuer URL" help={type === 'keycloak' ? 'Such as https://keycloak.example.com/realms/company' : undefined}>
            <Input value={f.issuer} onChange={(e) => setF({ ...f, issuer: e.target.value })} placeholder="https://" className="w-full" required />
          </Field>
        )}
        <Field label="Client id">
          <Input value={f.clientId} onChange={(e) => setF({ ...f, clientId: e.target.value })} className="w-full" required />
        </Field>
        <Field label="Client secret" help={initial ? 'Leave empty to keep the saved secret.' : undefined}>
          <Input
            type="password"
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
            autoComplete="new-password"
            placeholder={initial ? '••••••••' : ''}
            disabled={!secretsEnabled}
            className="w-full"
          />
        </Field>
        <Field label="Groups claim" help="Token claim with the user's groups, for group mappings.">
          <Input
            value={f.groupsClaim}
            onChange={(e) => setF({ ...f, groupsClaim: e.target.value })}
            placeholder={type === 'keycloak' ? 'groups or realm_access.roles' : 'groups'}
            className="w-full"
          />
        </Field>
        <Field label="Scopes" help="Space separated. Defaults to openid profile email.">
          <Input value={f.scopes} onChange={(e) => setF({ ...f, scopes: e.target.value })} placeholder="openid profile email" className="w-full" />
        </Field>
      </div>
      {type === 'entra' && (
        <label className="mt-3 flex items-center gap-2 text-sm">
          <input type="checkbox" checked={f.graphSync} onChange={(e) => setF({ ...f, graphSync: e.target.checked })} />
          Sync group members from Microsoft Graph every hour (the app needs the GroupMember.Read.All application permission)
        </label>
      )}
      <label className="mt-3 flex items-start gap-2 text-sm">
        <input type="checkbox" className="mt-1" checked={trustEmail} onChange={(e) => setF({ ...f, trustEmail: e.target.checked })} />
        <span>
          Trust email addresses from this provider
          <span className="block text-xs text-slate-500">
            Counts an email as verified when the token does not say. Only a verified email can connect a first sign-in to an existing user.
            Leave it off if users can change their own email at the provider, as they can in Keycloak by default.
          </span>
        </span>
      </label>
      <p className="mt-3 text-xs text-slate-500">
        Register this redirect URI at the provider: <code className="select-all">{`${window.location.origin}/auth/callback/${id}`}</code>
      </p>
      {idTaken && <p className="mt-2 text-sm text-red-600">A provider with this id already exists.</p>}
      <div className="mt-4 flex flex-wrap items-center gap-3">
        <Button type="submit" disabled={save.isPending || idTaken}>
          Save provider
        </Button>
        <Button type="button" variant="secondary" disabled={!issuer || check.isPending} onClick={() => check.mutate()}>
          Check issuer
        </Button>
        <Button type="button" variant="secondary" onClick={onDone}>
          Cancel
        </Button>
        {check.data?.ok && <span className="text-sm text-green-700">The issuer answers with a valid OpenID configuration.</span>}
        {check.data && !check.data.ok && <span className="text-sm text-red-600">{check.data.error}</span>}
        <ErrorText error={save.error ?? check.error} />
      </div>
    </form>
  )
}

const backendLabels: Record<StorageBackend, string> = {
  db: 'Database (Postgres)',
  local: 'Folder on the server',
  s3: 'S3-compatible bucket',
  sharepoint: 'SharePoint or OneDrive',
}

/** Backend names inside a sentence. */
const backendShort: Record<StorageBackend, string> = {
  db: 'the database',
  local: 'the server folder',
  s3: 'S3',
  sharepoint: 'SharePoint',
}

const backendHelp: Record<StorageBackend, string> = {
  db: 'Kept with everything else, in the same backup. Fine for small and medium installs.',
  local: 'A disk, volume or network share mounted on the server. Every server replica must see the same folder.',
  s3: 'AWS S3, MinIO, Cloudflare R2 and other S3-compatible stores.',
  sharepoint: 'A document library in Microsoft 365, reached with an Entra app registration.',
}

const backends: StorageBackend[] = ['db', 'local', 's3', 'sharepoint']

/** Whether a backend has the settings it needs to hold files. */
function configured(s: Settings, b: StorageBackend) {
  switch (b) {
    case 'db':
      return true
    case 'local':
      return s.localStorage.dir !== ''
    case 's3':
      return s.s3.bucket !== ''
    case 'sharepoint':
      return s.sharepoint.siteUrl !== '' || s.sharepoint.driveId !== ''
  }
}

function plural(n: number, word: string) {
  return `${n} ${word}${n === 1 ? '' : 's'}`
}

function Storage({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const qc = useQueryClient()
  const locked = Boolean(s.locked.attachmentStorage)
  const target = s.storage.target
  const migration = s.storage.migration
  const running = migration?.state === 'running'
  const move = useMutation({
    mutationFn: (from: StorageBackend) =>
      api<StorageMigration>('/admin/system-settings/storage/migrate', { method: 'POST', body: JSON.stringify({ from, to: target }) }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['system-settings'] }),
  })
  const elsewhere = backends.filter((b) => b !== target && s.storage.files[b] > 0)

  return (
    <section className="mt-6 rounded-lg border border-slate-200 bg-white p-5" aria-label="Attachment storage">
      <h2 className="text-lg font-semibold">
        Attachment storage
        <Locked s={s} name="attachmentStorage" />
      </h2>
      <p className="mt-1 text-sm text-slate-600">
        Choose where files attached to pages, items and support emails are kept. A change applies to new files; existing files stay where they are and keep
        working until you move them. Set up a storage below before you choose it.
      </p>
      <fieldset disabled={locked || save.isPending} className="mt-4 space-y-2" aria-label="Where new files go">
        {backends.map((b) => (
          <label key={b} className="flex items-start gap-3 rounded-md border border-slate-200 px-3 py-2 has-[:checked]:border-brand-600 has-[:checked]:bg-brand-50">
            <input
              type="radio"
              name="attachment-storage"
              className="mt-1"
              checked={target === b}
              disabled={!configured(s, b)}
              onChange={() => save.mutate({ attachmentStorage: b })}
            />
            <span className="flex-1">
              <span className="text-sm font-medium">{backendLabels[b]}</span>
              <span className="ml-2 text-xs text-slate-500">{plural(s.storage.files[b], 'file')}</span>
              {!configured(s, b) && <span className="ml-2 text-xs text-amber-700">Set up below first</span>}
              <span className="block text-xs text-slate-500">{backendHelp[b]}</span>
            </span>
          </label>
        ))}
      </fieldset>
      <ErrorText error={save.error} />

      {(elsewhere.length > 0 || migration) && (
        <div className="mt-4 rounded-md bg-slate-50 p-3 text-sm">
          <h3 className="font-medium">Move existing files</h3>
          {elsewhere.map((b) => (
            <div key={b} className="mt-2 flex flex-wrap items-center gap-3">
              <span>
                {plural(s.storage.files[b], 'file')} in {backendShort[b]}
              </span>
              <Button type="button" variant="secondary" disabled={running || move.isPending} onClick={() => move.mutate(b)}>
                Move to {backendShort[target]}
              </Button>
            </div>
          ))}
          {migration && (
            <p className={`mt-2 ${migration.state === 'failed' ? 'text-red-600' : 'text-slate-600'}`} role="status">
              {migration.state === 'running' && `Moving files from ${backendShort[migration.from]} to ${backendShort[migration.to]}: `}
              {migration.state === 'done' && `Last move, from ${backendShort[migration.from]} to ${backendShort[migration.to]}, finished: `}
              {migration.state === 'failed' && `The move from ${backendShort[migration.from]} stopped: `}
              {plural(migration.moved, 'file')} moved
              {migration.failed > 0 && `, ${migration.failed} failed (start the move again to retry them)`}.
              {migration.lastError && <span className="block text-xs text-slate-500">Last error: {migration.lastError}</span>}
            </p>
          )}
          <ErrorText error={move.error} />
          <p className="mt-2 text-xs text-slate-500">
            Each file is copied, checked against its checksum and then removed from the old storage. Files open as usual while they move. You can also run{' '}
            <code>prowiki storage migrate --from s3 --to sharepoint</code> on the server.
          </p>
        </div>
      )}

      <LocalStorageForm s={s} />
      <S3Form s={s} />
      <SharePointForm s={s} />
    </section>
  )
}

type CheckResult = { ok: boolean; error?: string }

/** Test and save buttons with their results, shared by the storage forms. */
function StorageActions({
  locked,
  saving,
  saved,
  canCheck,
  check,
  error,
}: {
  locked: boolean
  saving: boolean
  saved: boolean
  canCheck: boolean
  check: { mutate: () => void; isPending: boolean; data?: CheckResult; error: Error | null }
  error: Error | null
}) {
  return (
    <div className="mt-4 flex flex-wrap items-center gap-3">
      {!locked && (
        <Button type="submit" disabled={saving}>
          Save
        </Button>
      )}
      <Button type="button" variant="secondary" disabled={!canCheck || check.isPending} onClick={() => check.mutate()}>
        Test connection
      </Button>
      {saved && <span className="text-sm text-green-700">Saved.</span>}
      {check.data?.ok && <span className="text-sm text-green-700">A test file was written, read and deleted.</span>}
      {check.data && !check.data.ok && <span className="text-sm text-red-600">{check.data.error}</span>}
      <ErrorText error={error ?? check.error} />
    </div>
  )
}

function StorageDetails({ s, b, name, children }: { s: Settings; b: StorageBackend; name: string; children: ReactNode }) {
  const n = s.storage.files[b]
  return (
    <details className="mt-4 rounded-md border border-slate-200 p-4" open={configured(s, b) && s.storage.target === b}>
      <summary className="cursor-pointer text-sm font-semibold">
        {backendLabels[b]}
        {configured(s, b) ? <span className="ml-2 text-xs font-normal text-green-700">Set up</span> : <span className="ml-2 text-xs font-normal text-slate-500">Not set up</span>}
        <Locked s={s} name={name} />
      </summary>
      {n > 0 && (
        <p className="mt-2 text-xs text-slate-500">
          {plural(n, 'file')} are kept here, so these settings cannot be removed until the files are moved. A changed location must hold a copy of them.
        </p>
      )}
      {children}
    </details>
  )
}

function LocalStorageForm({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const locked = Boolean(s.locked.localStorage)
  const [dir, setDir] = useState(s.localStorage.dir)
  const [saved, setSaved] = useState(false)
  const check = useMutation({
    mutationFn: () => api<CheckResult>('/admin/system-settings/local-storage/check', { method: 'POST', body: JSON.stringify({ dir }) }),
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    setSaved(false)
    save.mutate({ localStorage: { dir } }, { onSuccess: () => setSaved(true) })
  }
  return (
    <StorageDetails s={s} b="local" name="localStorage">
      <form onSubmit={submit} aria-label="Folder on the server">
        <fieldset disabled={locked} className="mt-3">
          <Field label="Folder" help="An absolute path on the server, such as /data/prowiki. ProWiki creates it if it is missing. Leave empty to remove.">
            <Input value={dir} onChange={(e) => setDir(e.target.value)} placeholder="/data/prowiki" className="w-full" />
          </Field>
        </fieldset>
        <StorageActions locked={locked} saving={save.isPending} saved={saved} canCheck={dir !== ''} check={check} error={save.error} />
      </form>
    </StorageDetails>
  )
}

function S3Form({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const locked = Boolean(s.locked.s3)
  const [m, setM] = useState({
    bucket: s.s3.bucket,
    endpoint: s.s3.endpoint,
    region: s.s3.region,
    accessKeyId: s.s3.accessKeyId,
    pathStyle: s.s3.pathStyle,
    prefix: s.s3.prefix,
  })
  const [secret, setSecret] = useState('')
  const [saved, setSaved] = useState(false)
  const body = (): S3Settings => ({ ...m, secretAccessKey: secret || null })
  const check = useMutation({
    mutationFn: () => api<CheckResult>('/admin/system-settings/s3/check', { method: 'POST', body: JSON.stringify(body()) }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    setSaved(false)
    save.mutate(
      { s3: body() },
      {
        onSuccess: () => {
          setSaved(true)
          setSecret('')
        },
      },
    )
  }

  return (
    <StorageDetails s={s} b="s3" name="s3">
      <form onSubmit={submit} aria-label="S3-compatible bucket">
        <fieldset disabled={locked} className="mt-3 grid gap-4 sm:grid-cols-2">
          <Field label="Bucket" help="Leave empty to remove.">
            <Input value={m.bucket} onChange={(e) => setM({ ...m, bucket: e.target.value })} className="w-full" />
          </Field>
          <Field label="Region">
            <Input value={m.region} onChange={(e) => setM({ ...m, region: e.target.value })} placeholder="eu-north-1" className="w-full" />
          </Field>
          <Field label="Endpoint" help="Leave empty for AWS. Set it for MinIO, R2 and other stores.">
            <Input value={m.endpoint} onChange={(e) => setM({ ...m, endpoint: e.target.value })} placeholder="https://s3.eu-north-1.amazonaws.com" className="w-full" />
          </Field>
          <Field label="Key prefix" help="Put in front of every object key, such as prowiki/.">
            <Input value={m.prefix} onChange={(e) => setM({ ...m, prefix: e.target.value })} className="w-full" />
          </Field>
          <Field label="Access key id">
            <Input value={m.accessKeyId} onChange={(e) => setM({ ...m, accessKeyId: e.target.value })} autoComplete="off" className="w-full" />
          </Field>
          <Field label="Secret access key" help={s.s3.secretSet ? 'A key is saved. Type a new one to replace it.' : undefined}>
            <Input
              type="password"
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
              autoComplete="new-password"
              placeholder={s.s3.secretSet ? '••••••••' : ''}
              disabled={!s.secretsEnabled}
              className="w-full"
            />
          </Field>
        </fieldset>
        <label className="mt-3 flex items-center gap-2 text-sm">
          <input type="checkbox" checked={m.pathStyle} disabled={locked} onChange={(e) => setM({ ...m, pathStyle: e.target.checked })} />
          Path-style addresses (endpoint/bucket/key), needed by MinIO and most self-hosted stores
        </label>
        <StorageActions locked={locked} saving={save.isPending} saved={saved} canCheck={m.bucket !== ''} check={check} error={save.error} />
      </form>
    </StorageDetails>
  )
}

function SharePointForm({ s }: { s: Settings }) {
  const save = useSaveSystemSettings()
  const locked = Boolean(s.locked.sharepoint)
  const entra = s.providers.filter((p) => p.type === 'entra')
  const [m, setM] = useState({
    siteUrl: s.sharepoint.siteUrl,
    library: s.sharepoint.library,
    driveId: s.sharepoint.driveId,
    folder: s.sharepoint.folder || 'ProWiki',
    providerId: s.sharepoint.providerId,
    tenantId: s.sharepoint.tenantId,
    clientId: s.sharepoint.clientId,
  })
  const [secret, setSecret] = useState('')
  const [saved, setSaved] = useState(false)
  const body = (): SharePointSettings => ({ ...m, clientSecret: m.providerId ? null : secret || null })
  const check = useMutation({
    mutationFn: () => api<CheckResult>('/admin/system-settings/sharepoint/check', { method: 'POST', body: JSON.stringify(body()) }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    setSaved(false)
    save.mutate(
      { sharepoint: body() },
      {
        onSuccess: () => {
          setSaved(true)
          setSecret('')
        },
      },
    )
  }

  return (
    <StorageDetails s={s} b="sharepoint" name="sharepoint">
      <form onSubmit={submit} aria-label="SharePoint or OneDrive">
        <p className="mt-2 text-xs text-slate-500">
          ProWiki signs in to Microsoft Graph as an app. In Entra ID, give the app registration the application permission <code>Sites.Selected</code> and grant
          it write access to this site (or use <code>Sites.ReadWrite.All</code>), with admin consent. Files are stored by id in the folder; people open them
          through ProWiki, which checks their access.
        </p>
        <fieldset disabled={locked} className="mt-3 grid gap-4 sm:grid-cols-2">
          <Field label="Site URL" help="Leave empty (with the drive id) to remove.">
            <Input
              value={m.siteUrl}
              onChange={(e) => setM({ ...m, siteUrl: e.target.value })}
              placeholder="https://contoso.sharepoint.com/sites/ProWiki"
              className="w-full"
            />
          </Field>
          <Field label="Document library" help="Leave empty for the site's default library (Documents).">
            <Input value={m.library} onChange={(e) => setM({ ...m, library: e.target.value })} placeholder="Documents" className="w-full" />
          </Field>
          <Field label="Folder" help="The folder in the library that holds ProWiki's files.">
            <Input value={m.folder} onChange={(e) => setM({ ...m, folder: e.target.value })} className="w-full" />
          </Field>
          <Field label="Drive id (optional)" help="Use a drive directly, such as a user's OneDrive, instead of the site and library.">
            <Input value={m.driveId} onChange={(e) => setM({ ...m, driveId: e.target.value })} className="w-full" />
          </Field>
          <Field label="App credentials">
            <Select value={m.providerId} onChange={(e) => setM({ ...m, providerId: e.target.value })} className="w-full">
              <option value="">Enter them here</option>
              {entra.map((p) => (
                <option key={p.id} value={p.id}>
                  Same as sign-in provider {p.name || p.id}
                </option>
              ))}
            </Select>
          </Field>
          {!m.providerId && (
            <>
              <Field label="Tenant id">
                <Input value={m.tenantId} onChange={(e) => setM({ ...m, tenantId: e.target.value })} autoComplete="off" className="w-full" />
              </Field>
              <Field label="Client id">
                <Input value={m.clientId} onChange={(e) => setM({ ...m, clientId: e.target.value })} autoComplete="off" className="w-full" />
              </Field>
              <Field label="Client secret" help={s.sharepoint.secretSet ? 'A secret is saved. Type a new one to replace it.' : undefined}>
                <Input
                  type="password"
                  value={secret}
                  onChange={(e) => setSecret(e.target.value)}
                  autoComplete="new-password"
                  placeholder={s.sharepoint.secretSet ? '••••••••' : ''}
                  disabled={!s.secretsEnabled}
                  className="w-full"
                />
              </Field>
            </>
          )}
        </fieldset>
        <StorageActions
          locked={locked}
          saving={save.isPending}
          saved={saved}
          canCheck={m.siteUrl !== '' || m.driveId !== ''}
          check={check}
          error={save.error}
        />
      </form>
    </StorageDetails>
  )
}
