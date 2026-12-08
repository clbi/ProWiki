import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type FormEvent, type ReactNode, useState } from 'react'
import { AppLogo } from '../components/AppLogo'
import { Button, ErrorText, Input } from '../components/ui'
import { useBranding } from '../lib/branding'
import { request } from '../lib/api'
import { minPasswordLength, passwordProblem } from '../lib/passwords'
import { useMe } from '../lib/session'

/** Centered card used by the signed-out password pages. */
function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="flex min-h-full items-center justify-center p-6">
      <div className="w-full max-w-sm rounded-xl border border-slate-200 bg-white p-8 shadow-sm">
        <AppLogo size="lg" />
        <h1 className="mt-6 text-xl font-semibold tracking-tight">{title}</h1>
        {children}
      </div>
    </div>
  )
}

function NewPasswordFields({ password, confirm, set }: { password: string; confirm: string; set: (p: string, c: string) => void }) {
  return (
    <>
      <label className="block text-sm font-medium">
        New password
        <Input
          type="password"
          autoComplete="new-password"
          required
          value={password}
          onChange={(e) => set(e.target.value, confirm)}
          className="mt-1 w-full"
        />
      </label>
      <p className="text-xs text-slate-500">At least {minPasswordLength} characters. A few unrelated words make a strong password.</p>
      <label className="block text-sm font-medium">
        Repeat new password
        <Input
          type="password"
          autoComplete="new-password"
          required
          value={confirm}
          onChange={(e) => set(password, e.target.value)}
          className="mt-1 w-full"
        />
      </label>
    </>
  )
}

type TokenInfo = { email: string; displayName: string; purpose: 'invite' | 'reset' }

/** Opened from an invite or reset link: choose a password and sign in. */
export function SetPassword({ token }: { token: string }) {
  const { name: appName } = useBranding()
  const info = useQuery({
    queryKey: ['password-token', token],
    queryFn: () => request<TokenInfo>(`/auth/password/token?token=${encodeURIComponent(token)}`),
    retry: false,
  })
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [problem, setProblem] = useState('')
  const save = useMutation({
    mutationFn: () => request('/auth/password/set', { method: 'POST', body: JSON.stringify({ token, password }) }),
    onSuccess: () => {
      window.location.href = '/'
    },
  })

  if (info.isPending) return <Card title="Set your password">{null}</Card>
  if (info.error) {
    return (
      <Card title="Link not valid">
        <p className="mt-3 text-sm text-slate-600">This link has been used or has expired. Ask an administrator for a new one, or request a reset.</p>
        <a href="/login" className="mt-4 block text-sm text-brand-600 hover:underline">
          Go to sign in
        </a>
      </Card>
    )
  }

  function submit(e: FormEvent) {
    e.preventDefault()
    const p = passwordProblem(password, confirm, info.data?.email)
    setProblem(p)
    if (!p) save.mutate()
  }

  return (
    <Card title={info.data.purpose === 'invite' ? `Welcome to ${appName}` : 'Choose a new password'}>
      <p className="mt-2 text-sm text-slate-600">
        {info.data.purpose === 'invite' ? 'Choose a password for ' : 'Set a new password for '}
        <span className="font-medium text-slate-800">{info.data.email}</span>.
      </p>
      <form onSubmit={submit} className="mt-4 space-y-3">
        <input type="email" autoComplete="username" value={info.data.email} readOnly hidden />
        <NewPasswordFields
          password={password}
          confirm={confirm}
          set={(p, c) => {
            setPassword(p)
            setConfirm(c)
          }}
        />
        {problem && (
          <p role="alert" className="text-sm text-red-600">
            {problem}
          </p>
        )}
        <ErrorText error={save.error} />
        <Button type="submit" disabled={save.isPending} className="w-full">
          Save password and sign in
        </Button>
      </form>
    </Card>
  )
}

/** Asks for a reset link by email. */
export function ForgotPassword() {
  const [email, setEmail] = useState('')
  const send = useMutation({ mutationFn: () => request('/auth/password/forgot', { method: 'POST', body: JSON.stringify({ email }) }) })
  function submit(e: FormEvent) {
    e.preventDefault()
    send.mutate()
  }
  return (
    <Card title="Reset your password">
      {send.isSuccess ? (
        <p className="mt-3 text-sm text-slate-600" role="status">
          If an account with a password exists for {email}, we have sent it a link to choose a new password. The link expires in 1 hour.
        </p>
      ) : (
        <form onSubmit={submit} className="mt-4 space-y-3">
          <label className="block text-sm font-medium">
            Email
            <Input type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} className="mt-1 w-full" />
          </label>
          <ErrorText error={send.error} />
          <Button type="submit" disabled={send.isPending} className="w-full">
            Send reset link
          </Button>
        </form>
      )}
      <a href="/login" className="mt-4 block text-sm text-brand-600 hover:underline">
        Back to sign in
      </a>
    </Card>
  )
}

/** The signed-in user's account page: profile and password. */
export function AccountSettings() {
  const me = useMe()
  const qc = useQueryClient()
  const [current, setCurrent] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [problem, setProblem] = useState('')
  const change = useMutation({
    mutationFn: () => request('/auth/password/change', { method: 'POST', body: JSON.stringify({ current, password }) }),
    onSuccess: () => {
      setCurrent('')
      setPassword('')
      setConfirm('')
      qc.invalidateQueries({ queryKey: ['me'] })
    },
  })
  function submit(e: FormEvent) {
    e.preventDefault()
    const p = passwordProblem(password, confirm, me.user.email)
    setProblem(p)
    if (!p) change.mutate()
  }

  return (
    <div className="mx-auto max-w-2xl">
      <h1 className="text-2xl font-semibold tracking-tight">Account</h1>
      <dl className="mt-6 grid grid-cols-[8rem_1fr] gap-y-2 rounded-lg border border-slate-200 bg-white p-4 text-sm">
        <dt className="text-slate-500">Name</dt>
        <dd>{me.user.displayName}</dd>
        <dt className="text-slate-500">Email</dt>
        <dd>{me.user.email}</dd>
        <dt className="text-slate-500">Role</dt>
        <dd className="capitalize">{me.user.globalRole}</dd>
      </dl>
      {me.localAccounts && !me.hasPassword && (
        <p className="mt-6 text-sm text-slate-600">You sign in through your organization's identity provider, so there is no password to change here.</p>
      )}
      {me.localAccounts && me.hasPassword && (
        <form onSubmit={submit} className="mt-6 space-y-3 rounded-lg border border-slate-200 bg-white p-4 text-sm">
          <h2 className="text-base font-semibold">Change password</h2>
          <p className="text-slate-600">Changing your password signs you out everywhere else.</p>
          <input type="email" autoComplete="username" value={me.user.email} readOnly hidden />
          <label className="block text-sm font-medium">
            Current password
            <Input
              type="password"
              autoComplete="current-password"
              required
              value={current}
              onChange={(e) => setCurrent(e.target.value)}
              className="mt-1 w-full"
            />
          </label>
          <NewPasswordFields
            password={password}
            confirm={confirm}
            set={(p, c) => {
              setPassword(p)
              setConfirm(c)
            }}
          />
          {problem && (
            <p role="alert" className="text-sm text-red-600">
              {problem}
            </p>
          )}
          <ErrorText error={change.error} />
          {change.isSuccess && (
            <p role="status" className="text-sm text-green-700">
              Password saved.
            </p>
          )}
          <Button type="submit" disabled={change.isPending}>
            Save password
          </Button>
        </form>
      )}
    </div>
  )
}
