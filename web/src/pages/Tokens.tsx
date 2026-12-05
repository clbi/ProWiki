import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { McpSettings } from '../components/McpSettings'
import { api, type ApiToken } from '../lib/api'

export function Tokens() {
  const qc = useQueryClient()
  const tokens = useQuery({ queryKey: ['tokens'], queryFn: () => api<{ tokens: ApiToken[] }>('/me/tokens') })
  const [name, setName] = useState('')
  const [readOnly, setReadOnly] = useState(true)
  const [secret, setSecret] = useState<string | null>(null)

  const create = useMutation({
    mutationFn: () =>
      api<{ token: ApiToken; secret: string }>('/me/tokens', {
        method: 'POST',
        body: JSON.stringify({ name, readOnly }),
      }),
    onSuccess: (res) => {
      setSecret(res.secret)
      setName('')
      qc.invalidateQueries({ queryKey: ['tokens'] })
    },
  })
  const revoke = useMutation({
    mutationFn: (id: string) => api(`/me/tokens/${id}`, { method: 'DELETE' }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['tokens'] }),
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    create.mutate()
  }

  return (
    <div className="mx-auto max-w-3xl">
      <h1 className="text-2xl font-semibold tracking-tight">API tokens</h1>
      <p className="mt-2 text-slate-600">
        Tokens let scripts, GitLab automation and AI assistants (MCP) act as you. Treat them like passwords.
      </p>

      <form onSubmit={submit} className="mt-6 flex flex-wrap items-end gap-3 rounded-lg border border-slate-200 bg-white p-4">
        <label className="min-w-48 flex-1 text-sm">
          <span className="font-medium">Name</span>
          <input
            required
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="e.g. Copilot on my laptop"
            className="mt-1 w-full rounded-md border border-slate-300 px-3 py-1.5 outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-100"
          />
        </label>
        <label className="flex items-center gap-2 pb-2 text-sm">
          <input type="checkbox" checked={readOnly} onChange={(e) => setReadOnly(e.target.checked)} />
          Read-only
        </label>
        <button
          type="submit"
          disabled={create.isPending}
          className="rounded-md bg-brand-600 px-4 py-1.5 text-sm font-medium text-white hover:bg-brand-700 disabled:opacity-50"
        >
          Create token
        </button>
      </form>

      {secret && (
        <div role="status" className="mt-4 rounded-lg border border-amber-200 bg-amber-50 p-4 text-sm">
          <div className="font-medium">Copy your token now. It will not be shown again.</div>
          <code className="mt-2 block break-all rounded bg-white px-2 py-1 font-mono text-xs">{secret}</code>
        </div>
      )}

      <div className="mt-6 overflow-x-auto"><table className="w-full overflow-hidden rounded-lg border border-slate-200 bg-white text-left text-sm">
        <thead className="bg-slate-50 text-slate-600">
          <tr>
            <th className="px-4 py-2 font-medium">Name</th>
            <th className="px-4 py-2 font-medium">Token</th>
            <th className="px-4 py-2 font-medium">Access</th>
            <th className="px-4 py-2 font-medium">Last used</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {tokens.data?.tokens.map((t) => (
            <tr key={t.id} className="border-t border-slate-100">
              <td className="px-4 py-2">{t.name}</td>
              <td className="px-4 py-2 font-mono text-xs text-slate-500">{t.prefix}…</td>
              <td className="px-4 py-2">{t.readOnly ? 'Read-only' : 'Read and write'}</td>
              <td className="px-4 py-2 text-slate-500">
                {t.lastUsedAt ? new Date(t.lastUsedAt).toLocaleString() : 'Never'}
              </td>
              <td className="px-4 py-2 text-right">
                {t.revokedAt ? (
                  <span className="text-slate-400">Revoked</span>
                ) : (
                  <button onClick={() => revoke.mutate(t.id)} className="text-red-600 hover:underline">
                    Revoke
                  </button>
                )}
              </td>
            </tr>
          ))}
          {tokens.data?.tokens.length === 0 && (
            <tr>
              <td colSpan={5} className="px-4 py-6 text-center text-slate-500">
                No tokens yet.
              </td>
            </tr>
          )}
        </tbody>
      </table></div>

      <McpSettings />
    </div>
  )
}
