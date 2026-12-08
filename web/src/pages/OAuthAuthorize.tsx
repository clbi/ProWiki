import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { AppLogo } from '../components/AppLogo'
import { Button, ErrorText } from '../components/ui'
import { useBranding } from '../lib/branding'
import { api } from '../lib/api'
import { type AuthorizeInfo, authorizeParams } from '../lib/oauth'
import { useMe } from '../lib/session'

/** Consent page for an MCP client that asks to act as the signed-in user (OAuth authorization endpoint). */
export function OAuthAuthorize() {
  const me = useMe()
  const { name: appName } = useBranding()
  const [params] = useState(() => authorizeParams(window.location.search))
  const info = useQuery({
    queryKey: ['oauth-authorize', params],
    queryFn: () => api<AuthorizeInfo>('/oauth/authorize?' + new URLSearchParams(params).toString()),
    retry: false,
  })
  const decide = useMutation({
    mutationFn: (approve: boolean) => api<{ redirect: string }>('/oauth/authorize', { method: 'POST', body: JSON.stringify({ ...params, approve }) }),
    onSuccess: (r) => window.location.assign(r.redirect),
  })

  return (
    <div className="flex min-h-screen items-start justify-center bg-slate-50 px-4 pt-24">
      <div className="w-full max-w-md rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
        <AppLogo size="sm" className="text-sm text-brand-700" />
        {info.error && (
          <>
            <h1 className="mt-2 text-xl font-semibold">This app cannot connect</h1>
            <div className="mt-3">
              <ErrorText error={info.error} />
            </div>
          </>
        )}
        {info.data && info.data.error && (
          <>
            <h1 className="mt-2 text-xl font-semibold">This app sent an invalid request</h1>
            <p className="mt-3 text-sm text-slate-600">{info.data.error}</p>
            <a href={info.data.redirect} className="mt-4 inline-block text-sm text-brand-600 hover:underline">
              Return to {info.data.client.name}
            </a>
          </>
        )}
        {info.data && !info.data.error && (
          <>
            <h1 className="mt-2 text-xl font-semibold">Connect {info.data.client.name} to {appName}?</h1>
            <p className="mt-2 text-sm text-slate-600">
              Signed in as <span className="font-medium">{me.user.email}</span>.{' '}
              {info.data.client.kind === 'metadata' ? (
                <>
                  The app is published by <span className="font-medium">{info.data.client.host}</span>.
                </>
              ) : (
                <>The app registered itself, so ProWiki cannot confirm who made it. Only continue if you started this connection.</>
              )}
            </p>
            <ul className="mt-4 space-y-2 text-sm">
              <li className="flex gap-2">
                <span aria-hidden="true">✓</span>Search and read the pages, items, risks and controls you can see
              </li>
              {info.data.write && (
                <li className="flex gap-2">
                  <span aria-hidden="true">✓</span>Create and update items and add comments as you
                </li>
              )}
            </ul>
            <p className="mt-4 text-xs text-slate-500">
              After you allow access you return to <span className="font-mono">{info.data.redirectHost}</span>. The app gets no access to spaces that opted
              out of AI, and you can disconnect it at any time under API tokens.
            </p>
            <div className="mt-6 flex gap-3">
              <Button onClick={() => decide.mutate(true)} disabled={decide.isPending}>
                Allow
              </Button>
              <button
                type="button"
                onClick={() => decide.mutate(false)}
                disabled={decide.isPending}
                className="rounded-md border border-slate-300 px-4 py-1.5 text-sm hover:bg-slate-50"
              >
                Cancel
              </button>
            </div>
            <ErrorText error={decide.error} />
          </>
        )}
      </div>
    </div>
  )
}
