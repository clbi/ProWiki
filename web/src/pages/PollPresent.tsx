import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronLeft, ChevronRight, Eye, EyeOff, Play, Square, X } from 'lucide-react'
import { useEffect } from 'react'
import { ApplyScore, QrCode, QuestionResults } from '../components/PollBits'
import { Button, ErrorText } from '../components/ui'
import { api } from '../lib/api'
import { formatCode, joinUrl, pollChanged, pollQuery, type PollView } from '../lib/polls'

/** The presenter's full-screen view: how to join, the current question, and its results once shown. */
export function PollPresent({ id }: { id: string }) {
  const poll = useQuery(pollQuery(id))
  if (poll.data?.canEdit) return <Stage poll={poll.data} />
  if (!poll.data && !poll.error) return null
  return <p className="p-8 text-slate-600">This poll does not exist, or you cannot present it.</p>
}

function Stage({ poll }: { poll: PollView }) {
  const qc = useQueryClient()
  const change = useMutation({
    mutationFn: (c: { method: string; path: string; body?: unknown }) =>
      api<PollView>(`/polls/${poll.id}${c.path}`, { method: c.method, body: c.body === undefined ? undefined : JSON.stringify(c.body) }),
    onSuccess: (p) => pollChanged(qc, p),
  })
  const index = Math.max(
    0,
    poll.questions.findIndex((q) => q.current),
  )
  const q = poll.questions[index]
  const go = (i: number) => {
    const next = poll.questions[i]
    if (next && !change.isPending) change.mutate({ method: 'POST', path: `/questions/${next.id}/show` })
  }
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLSelectElement || poll.state === 'draft') return
      if (e.key === 'ArrowRight' || e.key === 'PageDown') go(index + 1)
      if (e.key === 'ArrowLeft' || e.key === 'PageUp') go(index - 1)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })
  const setState = (state: 'open' | 'closed') => change.mutate({ method: 'PUT', path: '/state', body: { state } })
  const url = joinUrl(poll.code)
  const host = url.replace(/^https?:\/\//, '').replace(/\/[^/]*$/, '')
  const shown = !!q && (q.revealed || poll.state === 'closed')

  return (
    <div className="flex min-h-screen flex-col bg-slate-50 text-slate-900">
      <header className="flex flex-wrap items-center gap-x-6 gap-y-1 px-6 py-4 lg:px-10">
        <span className="font-display text-lg font-semibold">{poll.title}</span>
        {poll.state === 'open' && (
          <span className="text-lg text-slate-600">
            Go to <span className="font-semibold text-slate-900">{host}</span> and enter <span className="font-mono text-xl font-semibold text-slate-900">{formatCode(poll.code)}</span>
          </span>
        )}
        <Link to="/spaces/$key/polls/$pollId" params={{ key: poll.spaceKey, pollId: poll.id }} title="Leave the presentation" className="ml-auto rounded-md p-2 text-slate-500 hover:bg-slate-100">
          <X className="size-5" aria-hidden />
          <span className="sr-only">Leave the presentation</span>
        </Link>
      </header>
      <main className="flex flex-1 flex-col justify-center px-6 pb-6 lg:px-10">
        {poll.state === 'draft' || !q ? (
          <div className="flex flex-col items-center gap-6 text-center">
            <QrCode text={url} className="size-72" />
            <p className="text-2xl text-slate-600">
              Scan the code, or go to <span className="font-semibold text-slate-900">{host}</span> and enter
            </p>
            <p className="font-mono text-6xl font-semibold">{formatCode(poll.code)}</p>
          </div>
        ) : (
          <div className="mx-auto w-full max-w-6xl">
            <p className="text-sm text-slate-500">
              Question {index + 1} of {poll.questions.length}
              {q.type === 'risk' && ` · ${q.residual ? 'Residual risk, after treatment' : 'Inherent risk, before treatment'}`}
            </p>
            <h1 className="mt-1 text-4xl leading-tight font-semibold tracking-tight">{q.prompt}</h1>
            {q.description && <p className="mt-3 text-xl whitespace-pre-wrap text-slate-600">{q.description}</p>}
            <div className="mt-8 rounded-2xl border border-slate-200 bg-white p-6 shadow-sm lg:p-8">
              {shown ? (
                <>
                  <QuestionResults question={q} big />
                  <ApplyScore key={q.id} poll={poll} question={q} />
                </>
              ) : (
                <div className="flex flex-wrap items-center justify-center gap-10 py-4">
                  <QrCode text={url} className="size-52" />
                  <div className="text-center" role="status">
                    <p className="text-7xl font-semibold tabular-nums">{q.votes}</p>
                    <p className="mt-1 text-xl text-slate-600">{q.votes === 1 ? 'person has answered' : 'people have answered'}</p>
                  </div>
                  {q.options.length > 0 && (
                    <ul className="space-y-2 text-xl text-slate-700">
                      {q.options.map((o) => (
                        <li key={o.id}>{o.text}</li>
                      ))}
                    </ul>
                  )}
                </div>
              )}
            </div>
          </div>
        )}
      </main>
      <footer className="flex flex-wrap items-center justify-center gap-2 border-t border-slate-200 bg-white px-6 py-3">
        <ErrorText error={change.error} />
        {poll.state === 'draft' ? (
          <Button onClick={() => setState('open')} disabled={change.isPending || !q}>
            <Play className="size-4" aria-hidden /> Start
          </Button>
        ) : (
          <>
            <Button variant="secondary" onClick={() => go(index - 1)} disabled={index === 0 || change.isPending}>
              <ChevronLeft className="size-4" aria-hidden /> Previous
            </Button>
            {q && poll.state === 'open' && (
              <Button
                onClick={() => change.mutate({ method: 'PUT', path: `/questions/${q.id}/revealed`, body: { revealed: !q.revealed } })}
                disabled={change.isPending}
              >
                {q.revealed ? <EyeOff className="size-4" aria-hidden /> : <Eye className="size-4" aria-hidden />}
                {q.revealed ? 'Hide results and reopen voting' : 'Show results'}
              </Button>
            )}
            <Button variant="secondary" onClick={() => go(index + 1)} disabled={index >= poll.questions.length - 1 || change.isPending}>
              Next <ChevronRight className="size-4" aria-hidden />
            </Button>
            {poll.state === 'open' ? (
              <Button variant="danger" onClick={() => setState('closed')} disabled={change.isPending}>
                <Square className="size-4" aria-hidden /> Close poll
              </Button>
            ) : (
              <Button variant="secondary" onClick={() => setState('open')} disabled={change.isPending}>
                <Play className="size-4" aria-hidden /> Reopen
              </Button>
            )}
          </>
        )}
      </footer>
    </div>
  )
}
