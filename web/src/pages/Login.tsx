import { useQuery } from '@tanstack/react-query'
import { type FormEvent, useState } from 'react'
import { type Providers, request } from '../lib/api'

const errorText: Record<string, string> = {
  expired: 'The sign-in took too long. Please try again.',
  disabled: 'Your account is disabled. Contact an administrator.',
  provider_unavailable: 'The identity provider could not be reached.',
  provider_error: 'The identity provider rejected the sign-in.',
  invalid_token: 'The sign-in response could not be verified.',
  exchange_failed: 'The sign-in could not be completed.',
  internal: 'Something went wrong. Please try again.',
}

export function Login({ error, redirect }: { error?: string; redirect?: string }) {
  const providers = useQuery({ queryKey: ['providers'], queryFn: () => request<Providers>('/auth/providers') })
  const [email, setEmail] = useState('')
  const target = encodeURIComponent(redirect ?? '/')

  async function devLogin(e: FormEvent) {
    e.preventDefault()
    // Goes through request() so the CSRF header is sent if a session exists.
    await request('/auth/dev-login', { method: 'POST', body: JSON.stringify({ email }) }).catch(() => undefined)
    window.location.href = redirect ?? '/'
  }

  return (
    <div className="flex min-h-full items-center justify-center p-6">
      <div className="w-full max-w-sm rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
        <div className="flex items-center gap-2 text-lg font-semibold">
          <img src="/favicon.svg" alt="" className="size-8" />
          ProWiki
        </div>
        <h1 className="mt-6 text-xl font-semibold tracking-tight">Sign in</h1>
        {error && (
          <p role="alert" className="mt-3 rounded-md bg-red-50 px-3 py-2 text-sm text-red-700">
            {errorText[error] ?? errorText.internal}
          </p>
        )}
        <div className="mt-6 space-y-2">
          {providers.data?.providers.map((p) => (
            <a
              key={p.id}
              href={`/auth/login/${p.id}?redirect=${target}`}
              className="flex w-full items-center justify-center rounded-md border border-slate-300 px-4 py-2 text-sm font-medium hover:bg-slate-50"
            >
              Continue with {p.name}
            </a>
          ))}
          {providers.data && providers.data.providers.length === 0 && !providers.data.devLogin && (
            <p className="text-sm text-slate-600">No identity provider is configured. Ask an administrator.</p>
          )}
        </div>
        {providers.data?.devLogin && (
          <form onSubmit={devLogin} className="mt-6 border-t border-slate-200 pt-6">
            <label className="block text-sm font-medium" htmlFor="dev-email">
              Development sign-in
            </label>
            <input
              id="dev-email"
              type="email"
              required
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="you@example.com"
              className="mt-2 w-full rounded-md border border-slate-300 px-3 py-2 text-sm outline-none focus:border-brand-500 focus:ring-2 focus:ring-brand-100"
            />
            <button
              type="submit"
              className="mt-3 w-full rounded-md bg-brand-600 px-4 py-2 text-sm font-medium text-white hover:bg-brand-700"
            >
              Sign in
            </button>
          </form>
        )}
      </div>
    </div>
  )
}
