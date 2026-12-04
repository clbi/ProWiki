import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { Button, ErrorText, Input } from '../components/ui'
import { api } from '../lib/api'

export type AiSettingsData = {
  mcpEnabled: boolean
  mcpWrite: boolean
  assistantEnabled: boolean
  provider: string
  bedrockRegion: string
  bedrockModel: string
  autoApply: string[]
}
type SettingsView = AiSettingsData & { writeTools: { name: string; title: string }[] }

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

function SettingsForm({ initial }: { initial: SettingsView }) {
  const qc = useQueryClient()
  const { writeTools, ...rest } = initial
  const [s, setS] = useState<AiSettingsData>(rest)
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
        <h2 className="text-base font-semibold">Assistant (AWS Bedrock)</h2>
        <label className="mt-3 flex items-center gap-2">
          <input type="checkbox" checked={s.assistantEnabled} onChange={(e) => setS({ ...s, assistantEnabled: e.target.checked })} />
          Assistant on
        </label>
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
          Allow tools that change data (create, update, move and comment)
        </label>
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

function Runs() {
  const runs = useQuery({ queryKey: ['ai-runs'], queryFn: () => api<{ runs: Run[] }>('/admin/ai-runs') })
  if (!runs.data) return null
  return (
    <section className="mt-10">
      <h2 className="text-lg font-semibold">Recent assistant runs</h2>
      <table className="mt-3 w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-left text-sm">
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
      </table>
    </section>
  )
}
