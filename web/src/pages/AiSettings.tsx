import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Button, ErrorText, Input } from '../components/ui'
import { api } from '../lib/api'
import type { AISettings } from '../lib/api.gen'
import { useSaveSystemSettings, useSystemSettings } from '../lib/systemSettings'
import { groupsQuery } from '../lib/groups'

export type AiSettingsData = Omit<AISettings, 'keys'>
type Provider = AISettings['provider']
type SettingsView = AISettings & { writeTools: { name: string; title: string }[] }

const providers: { value: Provider; label: string }[] = [
  { value: 'bedrock', label: 'AWS Bedrock' },
  { value: 'anthropic', label: 'Claude API (Anthropic)' },
  { value: 'openai', label: 'OpenAI or OpenAI-compatible' },
  { value: 'azure-openai', label: 'Azure OpenAI' },
]

type Run = {
  id: string
  userName: string
  model: string
  status: string
  prompt: string
  toolCalls: { name: string; write: boolean; status: string }[]
  inputTokens: number
  outputTokens: number
  error: string
  startedAt: string
}

const statusLabel: Record<string, string> = {
  running: 'Running',
  completed: 'Completed',
  awaiting_confirmation: 'Waiting for confirmation',
  failed: 'Failed',
}

/** Admin page for the AI assistant, the MCP server and the AI run log. */
export function AiSettings() {
  const settings = useQuery({ queryKey: ['ai-settings'], queryFn: () => api<SettingsView>('/admin/ai-settings') })
  if (settings.error) return <ErrorText error={settings.error} />
  if (!settings.data) return null
  return (
    <div className="mx-auto max-w-4xl">
      <h1 className="text-2xl font-semibold tracking-tight">AI settings</h1>
      <p className="mt-2 text-slate-600">
        ProWiki sends nothing to an AI model until you turn the assistant on. The assistant and MCP clients act as the signed-in user, never see spaces
        that opted out of AI, and every change they make is recorded in the audit log.
      </p>
      <SettingsForm initial={settings.data} />
      <Runs />
    </div>
  )
}

/**
 * Fills in lists that are missing or null, as in settings saved by an older
 * version, so the form can always treat them as lists.
 */
function withLists(s: AiSettingsData): AiSettingsData {
  const entra = s.mcpEntra ?? { enabled: false, providerId: '', apiClientId: '', clientApps: [] }
  return {
    ...s,
    mcpWriteGroups: s.mcpWriteGroups ?? [],
    autoApply: s.autoApply ?? [],
    mcpClients: (s.mcpClients ?? []).map((c) => ({ ...c, clientIds: c.clientIds ?? [], redirectUris: c.redirectUris ?? [] })),
    mcpEntra: { ...entra, clientApps: entra.clientApps ?? [] },
  }
}

function SettingsForm({ initial }: { initial: SettingsView }) {
  const qc = useQueryClient()
  const { writeTools, keys, ...rest } = initial
  const [s, setS] = useState<AiSettingsData>(() => withLists(rest))
  const save = useMutation({
    mutationFn: () => api<SettingsView>('/admin/ai-settings', { method: 'PUT', body: JSON.stringify(s) }),
    onSuccess: (v) => {
      qc.setQueryData(['ai-settings'], v)
      qc.invalidateQueries({ queryKey: ['assistant'] })
      qc.invalidateQueries({ queryKey: ['mcp'] })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    save.mutate()
  }
  const toggleAuto = (name: string, on: boolean) => setS({ ...s, autoApply: on ? [...s.autoApply, name] : s.autoApply.filter((n) => n !== name) })

  return (
    <form onSubmit={submit} className="mt-6 space-y-6">
      <section className="rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <h2 className="text-base font-semibold">Assistant</h2>
        <label className="mt-3 flex items-center gap-2">
          <input type="checkbox" checked={s.assistantEnabled} onChange={(e) => setS({ ...s, assistantEnabled: e.target.checked })} />
          Assistant on
        </label>
        <label className="mt-3 block">
          <span className="font-medium">Model provider</span>
          <select
            value={s.provider}
            onChange={(e) => setS({ ...s, provider: e.target.value as Provider })}
            className="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2 py-1.5 sm:w-80"
          >
            {providers.map((p) => (
              <option key={p.value} value={p.value}>
                {p.label}
              </option>
            ))}
          </select>
        </label>
        <ProviderFields s={s} setS={setS} keys={keys} />
        <fieldset className="mt-4">
          <legend className="font-medium">Changes the assistant may make without asking</legend>
          <p className="text-xs text-slate-500">Unchecked changes are shown to the user as proposals to approve first.</p>
          <div className="mt-2 flex flex-wrap gap-4">
            {writeTools.map((t) => (
              <label key={t.name} className="flex items-center gap-2">
                <input type="checkbox" checked={s.autoApply.includes(t.name)} onChange={(e) => toggleAuto(t.name, e.target.checked)} />
                {t.title}
              </label>
            ))}
          </div>
        </fieldset>
      </section>

      <section className="rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <h2 className="text-base font-semibold">MCP server</h2>
        <p className="text-xs text-slate-500">Lets GitHub Copilot, Claude and other MCP clients use ProWiki with a personal API token.</p>
        <label className="mt-3 flex items-center gap-2">
          <input type="checkbox" checked={s.mcpEnabled} onChange={(e) => setS({ ...s, mcpEnabled: e.target.checked })} />
          MCP server on
        </label>
        <label className="mt-1 flex items-center gap-2">
          <input type="checkbox" checked={s.mcpWrite} disabled={!s.mcpEnabled} onChange={(e) => setS({ ...s, mcpWrite: e.target.checked })} />
          Allow tools that change data (items, pages, comments, links and status changes)
        </label>
        <McpWriteAccess s={s} setS={setS} />
        <McpClients s={s} setS={setS} />
        <McpEntra s={s} setS={setS} />
      </section>

      <div className="flex items-center gap-3">
        <Button type="submit" disabled={save.isPending}>
          Save
        </Button>
        {save.isSuccess && <span className="text-sm text-green-700">Saved</span>}
        <ErrorText error={save.error} />
      </div>
    </form>
  )
}

/** Who may change data through MCP: everyone, or members of chosen groups. */
function McpWriteAccess({ s, setS }: { s: AiSettingsData; setS: (s: AiSettingsData) => void }) {
  const groups = useQuery(groupsQuery)
  const off = !s.mcpEnabled || !s.mcpWrite
  const access = s.mcpWriteAccess || 'everyone'
  const selected = s.mcpWriteGroups ?? []
  const list = groups.data?.groups ?? []
  const toggle = (id: string, on: boolean) => setS({ ...s, mcpWriteGroups: on ? [...selected, id] : selected.filter((g) => g !== id) })
  return (
    <fieldset className="mt-3 ml-6" disabled={off}>
      <legend className="font-medium">Who may change data through MCP</legend>
      <p className="text-xs text-slate-500">Everyone is still limited by their own space and page permissions, and read-only tokens never get write tools.</p>
      <label className="mt-2 flex items-center gap-2">
        <input type="radio" name="mcpWriteAccess" checked={access === 'everyone'} onChange={() => setS({ ...s, mcpWriteAccess: 'everyone' })} />
        Every user
      </label>
      <label className="mt-1 flex items-center gap-2">
        <input type="radio" name="mcpWriteAccess" checked={access === 'groups'} onChange={() => setS({ ...s, mcpWriteAccess: 'groups' })} />
        Only members of these groups
      </label>
      {access === 'groups' && (
        <div className="mt-2 ml-6">
          {groups.data && list.length === 0 && (
            <p className="text-xs text-slate-500">There are no groups yet. Create one under Users, and add the people who may make changes.</p>
          )}
          <div className="flex flex-wrap gap-4">
            {list.map((g) => (
              <label key={g.id} className="flex items-center gap-2">
                <input type="checkbox" checked={selected.includes(g.id)} onChange={(e) => toggle(g.id, e.target.checked)} />
                {g.name}
              </label>
            ))}
          </div>
          {selected.length === 0 && <p className="mt-1 text-xs text-amber-700">No group is chosen, so nobody can change data through MCP.</p>}
        </div>
      )}
    </fieldset>
  )
}

type McpClient = AISettings['mcpClients'][number]

const lines = (list: string[]) => list.join('\n')
const fromLines = (text: string) => text.split('\n')

/**
 * The MCP client apps that may ask users for access. Anything else is
 * refused, so nobody can register a look-alike app that sends a user's access
 * to their own server.
 */
function McpClients({ s, setS }: { s: AiSettingsData; setS: (s: AiSettingsData) => void }) {
  const list = s.mcpClients ?? []
  const update = (i: number, c: Partial<McpClient>) => setS({ ...s, mcpClients: list.map((x, j) => (j === i ? { ...x, ...c } : x)) })
  const remove = (i: number) => setS({ ...s, mcpClients: list.filter((_, j) => j !== i) })
  const add = () => setS({ ...s, mcpClients: [...list, { name: '', clientIds: [], redirectUris: [] }] })
  const area = 'mt-1 w-full rounded-md border border-slate-300 px-2 py-1 font-mono text-xs focus:border-blue-500 focus:outline-none'
  return (
    <fieldset className="mt-4" disabled={!s.mcpEnabled}>
      <legend className="font-medium">MCP client apps</legend>
      <p className="text-xs text-slate-500">
        Only these apps can ask users for access. An app is recognised by its client ID URL, or by the addresses it receives the sign-in at when it
        registers itself. Write one address per line. A port of <code>*</code> matches any port and a path part of <code>*</code> matches any one
        part. Apps that are already connected keep working until the user disconnects them.
      </p>
      <div className="mt-2 space-y-3">
        {list.map((c, i) => (
          <div key={i} className="rounded-md border border-slate-200 p-3">
            <div className="flex items-center gap-2">
              <Input
                value={c.name}
                onChange={(e) => update(i, { name: e.target.value })}
                placeholder="App name"
                aria-label="App name"
                className="w-72"
              />
              <Button type="button" variant="secondary" onClick={() => remove(i)}>
                Remove
              </Button>
            </div>
            <div className="mt-2 grid gap-3 sm:grid-cols-2">
              <label>
                <span className="text-xs font-medium">Client ID URLs</span>
                <textarea
                  rows={Math.max(2, c.clientIds.length)}
                  value={lines(c.clientIds)}
                  onChange={(e) => update(i, { clientIds: fromLines(e.target.value) })}
                  placeholder="https://app.example/oauth/client.json"
                  aria-label={`Client ID URLs for ${c.name || 'app'}`}
                  className={area}
                />
              </label>
              <label>
                <span className="text-xs font-medium">Redirect URIs</span>
                <textarea
                  rows={Math.max(2, c.redirectUris.length)}
                  value={lines(c.redirectUris)}
                  onChange={(e) => update(i, { redirectUris: fromLines(e.target.value) })}
                  placeholder="https://app.example/oauth/callback"
                  aria-label={`Redirect URIs for ${c.name || 'app'}`}
                  className={area}
                />
              </label>
            </div>
          </div>
        ))}
        {list.length === 0 && <p className="text-xs text-amber-700">No app is allowed, so nobody can connect an MCP client with OAuth.</p>}
      </div>
      <Button type="button" variant="secondary" className="mt-2" onClick={add}>
        Add app
      </Button>
    </fieldset>
  )
}

/**
 * Microsoft Entra access tokens on the MCP server, for apps such as
 * Microsoft 365 Copilot that sign users in with Entra.
 */
function McpEntra({ s, setS }: { s: AiSettingsData; setS: (s: AiSettingsData) => void }) {
  const system = useSystemSettings()
  const e = s.mcpEntra ?? { enabled: false, providerId: '', apiClientId: '', clientApps: [] }
  const set = (c: Partial<typeof e>) => setS({ ...s, mcpEntra: { ...e, ...c } })
  const providers = (system.data?.providers ?? []).filter((p) => p.type === 'entra')
  return (
    <fieldset className="mt-4" disabled={!s.mcpEnabled}>
      <legend className="font-medium">Microsoft 365 Copilot and other Entra apps</legend>
      <p className="text-xs text-slate-500">
        Accepts access tokens from Microsoft Entra ID on the MCP server, so Microsoft 365 Copilot and Copilot Studio can connect. Only tokens for the
        ProWiki API app, from the tenant of the chosen identity provider, for people who have signed in to ProWiki with it, are accepted. Tokens
        with the MCP.Write scope may change data, as far as the settings above and the user's permissions allow.
      </p>
      <label className="mt-2 flex items-center gap-2">
        <input type="checkbox" checked={e.enabled} onChange={(ev) => set({ enabled: ev.target.checked })} />
        Accept Entra access tokens
      </label>
      {e.enabled && (
        <div className="mt-2 ml-6 grid gap-3 sm:grid-cols-2">
          <label>
            <span className="text-xs font-medium">Identity provider (tenant)</span>
            <select
              value={e.providerId}
              onChange={(ev) => set({ providerId: ev.target.value })}
              className="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2 py-1.5"
            >
              <option value="">Choose…</option>
              {providers.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.name} ({p.tenantId || 'no tenant id'})
                </option>
              ))}
            </select>
            {system.data && providers.length === 0 && (
              <span className="mt-1 block text-xs text-amber-700">Add Microsoft Entra as sign-in provider under System settings first.</span>
            )}
          </label>
          <label>
            <span className="text-xs font-medium">ProWiki API app, application (client) id</span>
            <Input
              value={e.apiClientId}
              onChange={(ev) => set({ apiClientId: ev.target.value })}
              placeholder="00000000-0000-0000-0000-000000000000"
              className="mt-1 w-full font-mono text-xs"
            />
          </label>
          <label className="sm:col-span-2">
            <span className="text-xs font-medium">Allowed client apps (optional, one application id per line)</span>
            <textarea
              rows={2}
              value={e.clientApps.join('\n')}
              onChange={(ev) => set({ clientApps: ev.target.value.split('\n') })}
              placeholder="Empty allows every app that the API app has granted its scopes to"
              aria-label="Allowed client apps"
              className="mt-1 w-full rounded-md border border-slate-300 px-2 py-1 font-mono text-xs focus:border-blue-500 focus:outline-none"
            />
          </label>
        </div>
      )}
    </fieldset>
  )
}

type FieldsProps = { s: AiSettingsData; setS: (s: AiSettingsData) => void; keys: AISettings['keys'] }

function ProviderFields({ s, setS, keys }: FieldsProps) {
  if (s.provider === 'bedrock') {
    return (
      <>
        <div className="mt-3 grid gap-3 sm:grid-cols-2">
          <label>
            <span className="font-medium">Region</span>
            <Input value={s.bedrockRegion} onChange={(e) => setS({ ...s, bedrockRegion: e.target.value })} placeholder="eu-north-1" className="mt-1 w-full" />
          </label>
          <label>
            <span className="font-medium">Model or inference profile id</span>
            <Input
              value={s.bedrockModel}
              onChange={(e) => setS({ ...s, bedrockModel: e.target.value })}
              placeholder="eu.anthropic.claude-sonnet-…"
              className="mt-1 w-full"
            />
          </label>
        </div>
        <p className="mt-2 text-xs text-slate-500">
          AWS credentials come from the server environment: the instance or task role, web identity, or AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY. The
          model must support tool use in the Converse API.
        </p>
      </>
    )
  }
  const info = {
    anthropic: {
      model: 'Model',
      modelHint: 'claude-opus-5-5',
      url: 'Gateway URL (optional)',
      urlHint: 'https://api.anthropic.com',
      keyName: 'anthropicApiKey' as const,
      hasKey: keys?.anthropic,
    },
    openai: {
      model: 'Model',
      modelHint: 'gpt-5',
      url: 'Server URL (optional, for OpenAI-compatible servers)',
      urlHint: 'https://api.openai.com/v1',
      keyName: 'openaiApiKey' as const,
      hasKey: keys?.openai,
    },
    'azure-openai': {
      model: 'Deployment name',
      modelHint: 'gpt-5-prod',
      url: 'Resource endpoint',
      urlHint: 'https://my-resource.openai.azure.com',
      keyName: 'azureOpenaiApiKey' as const,
      hasKey: keys?.azureOpenai,
    },
  }[s.provider]
  const keyOptional = s.provider === 'openai' && s.baseUrl !== ''
  return (
    <>
      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <label>
          <span className="font-medium">{info.model}</span>
          <Input value={s.model} onChange={(e) => setS({ ...s, model: e.target.value })} placeholder={info.modelHint} className="mt-1 w-full" />
        </label>
        <label>
          <span className="font-medium">{info.url}</span>
          <Input value={s.baseUrl} onChange={(e) => setS({ ...s, baseUrl: e.target.value })} placeholder={info.urlHint} className="mt-1 w-full" />
        </label>
      </div>
      <ApiKeyField name={info.keyName} hasKey={info.hasKey} keyOptional={keyOptional} />
      <p className="mt-2 text-xs text-slate-500">The model must support tool use.</p>
    </>
  )
}

/** The provider's API key, saved encrypted in the system settings unless an environment variable sets it. */
function ApiKeyField({ name, hasKey, keyOptional }: { name: 'anthropicApiKey' | 'openaiApiKey' | 'azureOpenaiApiKey'; hasKey?: boolean; keyOptional: boolean }) {
  const system = useSystemSettings()
  const save = useSaveSystemSettings()
  const qc = useQueryClient()
  const [key, setKey] = useState('')
  const env = system.data?.locked[name]
  const set = system.data ? system.data.apiKeys[name] : hasKey
  function store(value: string) {
    save.mutate(
      { [name]: value },
      {
        onSuccess: () => {
          setKey('')
          qc.invalidateQueries({ queryKey: ['ai-settings'] })
        },
      },
    )
  }
  return (
    <div className="mt-3">
      <span className="font-medium">API key</span>
      {env ? (
        <p className="mt-1 text-sm text-slate-600">
          Set by the server environment variable <code>{env}</code>.
        </p>
      ) : (
        <div className="mt-1 flex flex-wrap items-center gap-2">
          <Input
            type="password"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            placeholder={set ? '••••••••' : 'Paste the API key'}
            autoComplete="off"
            aria-label="API key"
            disabled={system.data && !system.data.secretsEnabled}
            className="w-80"
          />
          <Button type="button" variant="secondary" disabled={!key || save.isPending} onClick={() => store(key)}>
            {set ? 'Replace key' : 'Save key'}
          </Button>
          {set && (
            <Button type="button" variant="danger" disabled={save.isPending} onClick={() => store('')}>
              Remove key
            </Button>
          )}
        </div>
      )}
      <p className="mt-1 text-xs text-slate-500">
        {set ? (
          <span className="text-green-700">A key is set.</span>
        ) : keyOptional ? (
          <span>No key is set, which is fine for servers that do not need one.</span>
        ) : (
          <span className="text-amber-700">No key is set yet.</span>
        )}{' '}
        {!env && system.data?.secretsEnabled && 'Keys are stored encrypted and never shown again.'}
        {!env && system.data && !system.data.secretsEnabled && 'Set PROWIKI_SECRET_KEY on the server to save keys here.'}
      </p>
      <ErrorText error={save.error} />
    </div>
  )
}

function Runs() {
  const runs = useQuery({ queryKey: ['ai-runs'], queryFn: () => api<{ runs: Run[] }>('/admin/ai-runs') })
  if (!runs.data) return null
  return (
    <section className="mt-10">
      <h2 className="text-lg font-semibold">Recent assistant runs</h2>
      <div className="mt-3 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-left text-sm">
        <thead className="bg-slate-50 text-slate-600">
          <tr>
            <th className="px-3 py-2 font-medium">When</th>
            <th className="px-3 py-2 font-medium">User</th>
            <th className="px-3 py-2 font-medium">Question</th>
            <th className="px-3 py-2 font-medium">Tools</th>
            <th className="px-3 py-2 font-medium">Status</th>
            <th className="px-3 py-2 text-right font-medium">Tokens</th>
          </tr>
        </thead>
        <tbody>
          {runs.data.runs.map((r) => (
            <tr key={r.id} className="border-t border-slate-100 align-top">
              <td className="px-3 py-2 whitespace-nowrap text-slate-500">{new Date(r.startedAt).toLocaleString()}</td>
              <td className="px-3 py-2">{r.userName}</td>
              <td className="max-w-xs truncate px-3 py-2" title={r.prompt}>
                {r.prompt || <span className="text-slate-400">(confirmation)</span>}
              </td>
              <td className="px-3 py-2 text-xs">
                {r.toolCalls.map((c, i) => (
                  <span key={i} className={c.write ? 'mr-1 rounded bg-amber-100 px-1 text-amber-800' : 'mr-1 rounded bg-slate-100 px-1'}>
                    {c.name}
                    {c.write && ` (${c.status})`}
                  </span>
                ))}
              </td>
              <td className="px-3 py-2" title={r.error}>
                {statusLabel[r.status] ?? r.status}
              </td>
              <td className="px-3 py-2 text-right text-slate-500">{(r.inputTokens + r.outputTokens).toLocaleString()}</td>
            </tr>
          ))}
          {runs.data.runs.length === 0 && (
            <tr>
              <td colSpan={6} className="px-3 py-6 text-center text-slate-500">
                No runs yet.
              </td>
            </tr>
          )}
        </tbody>
      </table></div>
    </section>
  )
}
