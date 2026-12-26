import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { CircleCheck, Hourglass } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { AppLogo } from '../components/AppLogo'
import { AnswerForm, QuestionResults } from '../components/PollBits'
import { Button, ErrorText, Input } from '../components/ui'
import { api, ApiRequestError } from '../lib/api'
import { joinQuery, type PollAnswerInput, type PollQuestion, type PollView } from '../lib/polls'

function Shell({ children }: { children: ReactNode }) {
  return (
    <div className="min-h-screen bg-slate-50 px-4 py-6 text-slate-900">
      <div className="mx-auto max-w-xl">
        <Link to="/" className="inline-block">
          <AppLogo size="sm" className="text-sm text-brand-700" />
        </Link>
        <div className="mt-6">{children}</div>
      </div>
    </div>
  )
}

/** Where participants type the code of a poll. */
export function VoteEntry({ problem }: { problem?: string }) {
  const navigate = useNavigate()
  const [code, setCode] = useState('')
  const digits = code.replace(/\D/g, '')
  return (
    <Shell>
      <form
        className="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm"
        onSubmit={(e) => {
          e.preventDefault()
          void navigate({ to: '/vote/$code', params: { code: digits } })
        }}
      >
        <h1 className="text-xl font-semibold">Join a poll</h1>
        {problem && (
          <p role="alert" className="mt-2 text-sm text-red-600">
            {problem}
          </p>
        )}
        <Input
          autoFocus
          aria-label="Code"
          inputMode="numeric"
          autoComplete="off"
          placeholder="1234 5678"
          value={code}
          onChange={(e) => setCode(e.target.value)}
          className="mt-4 w-full rounded-xl! py-3! text-center font-mono text-2xl!"
        />
        <Button type="submit" disabled={digits.length !== 8} className="mt-3 w-full rounded-xl! py-3! text-base!">
          Join
        </Button>
      </form>
    </Shell>
  )
}

/** A participant answers a poll, usually on a phone. */
export function Vote({ code }: { code: string }) {
  const poll = useQuery(joinQuery(code))
  if (!poll.data) {
    if (!poll.error) return null
    const missing = poll.error instanceof ApiRequestError && poll.error.status === 404
    return <VoteEntry problem={missing ? 'No poll has this code, or it is only for people with access to its space.' : poll.error.message} />
  }
  const p = poll.data
  return (
    <Shell>
      <h1 className="font-display text-lg font-semibold text-slate-700">{p.title}</h1>
      {p.description && (p.state === 'draft' || p.pace === 'self') && <p className="mt-1 whitespace-pre-wrap text-slate-600">{p.description}</p>}
      <p className="mt-1 text-xs text-slate-500">{p.anonymous ? 'Anonymous: nobody sees who answered what.' : 'The people who run this poll can see your name with your answers.'}</p>
      {p.state === 'closed' && <p className="mt-4 rounded-xl bg-sky-100 px-4 py-3 text-sm text-sky-800">The poll is closed. Here are the results.</p>}
      <div className="mt-4 space-y-4">
        {p.questions.map((q) => (
          <QuestionPanel key={q.id} code={code} poll={p} question={q} />
        ))}
        {p.questions.length === 0 && p.state !== 'closed' && (
          <p role="status" className="flex items-center gap-3 rounded-2xl border border-slate-200 bg-white p-6 text-slate-600">
            <Hourglass className="size-5 shrink-0" aria-hidden /> {p.state === 'draft' ? 'The poll has not started. Keep this page open.' : 'Wait for the next question.'}
          </p>
        )}
      </div>
    </Shell>
  )
}

function QuestionPanel({ code, poll, question: q }: { code: string; poll: PollView; question: PollQuestion }) {
  const qc = useQueryClient()
  const [changing, setChanging] = useState(false)
  const vote = useMutation({
    mutationFn: (a: PollAnswerInput) => api<PollView>(`/poll-codes/${code}/votes/${q.id}`, { method: 'PUT', body: JSON.stringify(a) }),
    onSuccess: async (p) => {
      setChanging(false)
      await qc.cancelQueries({ queryKey: joinQuery(code).queryKey })
      qc.setQueryData(joinQuery(code).queryKey, p)
    },
  })
  return (
    <section className="rounded-2xl border border-slate-200 bg-white p-5 shadow-sm" aria-label={q.prompt}>
      <h2 className="text-xl font-semibold break-words">{q.prompt}</h2>
      {q.type === 'risk' && <p className="mt-0.5 text-sm text-slate-500">{q.residual ? 'How big is the risk after treatment?' : 'How big is the risk before treatment?'}</p>}
      {q.description && <p className="mt-1 whitespace-pre-wrap text-slate-600">{q.description}</p>}
      <div className="mt-4">
        {q.results ? (
          <QuestionResults question={q} />
        ) : q.voting && (!q.myAnswer || changing) ? (
          <AnswerForm question={q} busy={vote.isPending} onSubmit={(a) => vote.mutate(a)} />
        ) : q.myAnswer ? (
          <div role="status">
            <p className="flex items-center gap-2 font-medium text-green-700">
              <CircleCheck className="size-5" aria-hidden /> Your answer is saved
            </p>
            {poll.pace === 'live' && <p className="mt-1 text-sm text-slate-600">Keep this page open for the results and the next question.</p>}
            {q.voting && (
              <Button variant="secondary" className="mt-3" onClick={() => setChanging(true)}>
                Change answer
              </Button>
            )}
          </div>
        ) : (
          <p className="text-slate-600">Voting is closed.</p>
        )}
        <ErrorText error={vote.error} />
      </div>
    </section>
  )
}
