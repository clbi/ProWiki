import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { api } from '../lib/api'
import type { OAuthGrant } from '../lib/oauth'
import { useMe } from '../lib/session'

type McpInfo = {
  enabled: boolean
  write: boolean
  url: string
  tools: { name: string; title: string; description: string; write: boolean }[]
}

/** Apps the user allowed to use MCP with OAuth, which they can disconnect. */
function ConnectedApps() {
  const qc = useQueryClient()
  const grants = useQuery({ queryKey: ['oauth-grants'], queryFn: () => api<{ grants: OAuthGrant[] }>('/me/oauth-grants') })
  const revoke = useMutation({
    mutationFn: (id: string) => api(`/me/oauth-grants/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['oauth-grants'] }),
  })
  if (!grants.data || grants.data.grants.length === 0) return null
  return (
    <div className="mt-6">
      <h3 className="font-medium">Connected apps</h3>
      <ul className="mt-2 divide-y divide-slate-100 rounded-lg border border-slate-200 bg-white text-sm">
        {grants.data.grants.map((g) => (
          <li key={g.id} className="flex items-center justify-between gap-3 px-4 py-2">
            <div>
              <div className="font-medium">{g.clientName}</div>
              <div className="text-xs text-slate-500">
                {g.scope.includes('mcp:write') ? 'Read and write' : 'Read-only'} · connected {new Date(g.createdAt).toLocaleDateString()} · last used{' '}
                {new Date(g.lastUsedAt).toLocaleString()}
              </div>
            </div>
            <button type="button" onClick={() => revoke.mutate(g.id)} className="text-red-600 hover:underline">
              Disconnect
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** How to connect an MCP client such as GitHub Copilot, and the admin switches. */
export function McpSettings() {
  const me = useMe()
  const info = useQuery({ queryKey: ['mcp'], queryFn: () => api<McpInfo>('/mcp') })
  const [copied, setCopied] = useState(false)
  if (!info.data) return null
  const url = info.data.url.startsWith('http') ? info.data.url : window.location.origin + '/mcp'
  const config = JSON.stringify({ servers: { prowiki: { type: 'http', url } } }, null, 2)

  return (
    <section className="mt-10">
      <h2 className="text-lg font-semibold">AI assistants (MCP)</h2>
      {info.data.enabled ? (
        <>
          <p className="mt-1 text-sm text-slate-600">
            Connect GitHub Copilot, Claude or another MCP client to <code className="rounded bg-slate-100 px-1 font-mono text-xs">{url}</code>. The
            client opens ProWiki in your browser so you can sign in and allow access; clients without sign-in support can use one of your tokens as a
            bearer token instead. The assistant sees and changes only what you can, and its changes are marked as MCP in the audit log.
            {!info.data.write && ' You can read through MCP; an administrator decides who may also change data.'}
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
      <ConnectedApps />
      {me.user.globalRole === 'superadmin' && (
        <p className="mt-4 text-sm">
          <Link to="/settings/ai" className="text-brand-600 hover:underline">
            AI settings
          </Link>{' '}
          <span className="text-slate-500">(superadmins): turn the MCP server and the assistant on or off, and choose who may change data through MCP.</span>
        </p>
      )}
    </section>
  )
}
