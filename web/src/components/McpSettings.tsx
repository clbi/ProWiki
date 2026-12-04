import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../lib/api'
import { useMe } from '../lib/session'

type McpInfo = {
  enabled: boolean
  write: boolean
  url: string
  tools: { name: string; title: string; description: string; write: boolean }[]
}
type AiSettings = { mcpEnabled: boolean; mcpWrite: boolean }

/** How to connect an MCP client such as GitHub Copilot, and the admin switches. */
export function McpSettings() {
  const me = useMe()
  const info = useQuery({ queryKey: ['mcp'], queryFn: () => api<McpInfo>('/mcp') })
  const [copied, setCopied] = useState(false)
  if (!info.data) return null
  const url = info.data.url.startsWith('http') ? info.data.url : window.location.origin + '/mcp'
  const config = JSON.stringify(
    {
      servers: {
        prowiki: { type: 'http', url, headers: { Authorization: 'Bearer ${input:prowiki-token}' } },
      },
      inputs: [{ id: 'prowiki-token', type: 'promptString', description: 'ProWiki API token', password: true }],
    },
    null,
    2,
  )

  return (
    <section className="mt-10">
      <h2 className="text-lg font-semibold">AI assistants (MCP)</h2>
      {info.data.enabled ? (
        <>
          <p className="mt-1 text-sm text-slate-600">
            Connect GitHub Copilot, Claude or another MCP client to <code className="rounded bg-slate-100 px-1 font-mono text-xs">{url}</code> with
            one of your tokens. The assistant sees and changes only what you can, and its changes are marked as MCP in the audit log.
            {!info.data.write && ' An administrator has turned off tools that change data.'}
          </p>
          <div className="mt-3 rounded-lg border border-slate-200 bg-white p-4">
            <div className="flex items-center justify-between text-sm">
              <span className="font-medium">VS Code (.vscode/mcp.json)</span>
              <button
                type="button"
                onClick={() => navigator.clipboard?.writeText(config).then(() => setCopied(true))}
                className="text-brand-600 hover:underline"
              >
                {copied ? 'Copied' : 'Copy'}
              </button>
            </div>
            <pre className="mt-2 overflow-x-auto rounded bg-slate-50 p-3 font-mono text-xs text-slate-700">{config}</pre>
          </div>
          <details className="mt-3 text-sm">
            <summary className="cursor-pointer text-slate-600">{info.data.tools.length} tools available</summary>
            <ul className="mt-2 space-y-1">
              {info.data.tools.map((t) => (
                <li key={t.name}>
                  <code className="font-mono text-xs">{t.name}</code>
                  {t.write && <span className="ml-2 rounded bg-amber-100 px-1.5 text-xs text-amber-800">writes</span>}
                  <span className="ml-2 text-slate-500">{t.description}</span>
                </li>
              ))}
            </ul>
          </details>
        </>
      ) : (
        <p className="mt-1 text-sm text-slate-600">An administrator has turned the MCP server off.</p>
      )}
      {me.user.globalRole === 'admin' && <AdminSwitches />}
    </section>
  )
}

function AdminSwitches() {
  const qc = useQueryClient()
  const settings = useQuery({ queryKey: ['ai-settings'], queryFn: () => api<AiSettings>('/admin/ai-settings') })
  const save = useMutation({
    mutationFn: (s: AiSettings) => api<AiSettings>('/admin/ai-settings', { method: 'PUT', body: JSON.stringify(s) }),
    onMutate: (s) => qc.setQueryData(['ai-settings'], s),
    onError: () => qc.invalidateQueries({ queryKey: ['ai-settings'] }),
    onSuccess: (s) => {
      qc.setQueryData(['ai-settings'], s)
      qc.invalidateQueries({ queryKey: ['mcp'] })
    },
  })
  const s = settings.data
  if (!s) return null
  return (
    <div className="mt-4 rounded-lg border border-slate-200 bg-white p-4 text-sm">
      <div className="font-medium">Administration</div>
      <label className="mt-2 flex items-center gap-2">
        <input type="checkbox" checked={s.mcpEnabled} disabled={save.isPending} onChange={(e) => save.mutate({ ...s, mcpEnabled: e.target.checked })} />
        MCP server on
      </label>
      <label className="mt-1 flex items-center gap-2">
        <input
          type="checkbox"
          checked={s.mcpWrite}
          disabled={save.isPending || !s.mcpEnabled}
          onChange={(e) => save.mutate({ ...s, mcpWrite: e.target.checked })}
        />
        Allow tools that change data (create, update, move and comment)
      </label>
    </div>
  )
}
